package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/llm"
)

func TestLLMNativeProtocolsThroughConfiguredPrivateOrigin(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"openai", "anthropic", "ollama"} {
		t.Run(kind, func(t *testing.T) {
			var requests atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if kind == "anthropic" {
					if r.Header.Get("x-api-key") != "synthetic-token" || r.Header.Get("anthropic-version") == "" {
						t.Error("missing native Anthropic headers")
					}
				} else if r.Header.Get("Authorization") != "Bearer synthetic-token" {
					t.Error("missing bearer credential")
				}
				if r.Method == "GET" {
					switch kind {
					case "ollama":
						if r.URL.Path != "/api/tags" {
							t.Errorf("path=%s", r.URL.Path)
						}
						_, _ = io.WriteString(w, `{"models":[{"name":"example-model"}]}`)
					default:
						if r.URL.Path != "/v1/models" {
							t.Errorf("path=%s", r.URL.Path)
						}
						_, _ = io.WriteString(w, `{"data":[{"id":"example-model"}]}`)
					}
					return
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body["model"] != "example-model" || body["stream"] != false || body["tools"] != nil {
					t.Error("unexpected translation request")
				}
				switch kind {
				case "anthropic":
					if r.URL.Path != "/v1/messages" || body["system"] == nil {
						t.Error("wrong Anthropic protocol")
					}
					_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"{\"title\":\"Example translation\"}"}],"stop_reason":"end_turn"}`)
				case "ollama":
					format, _ := body["format"].(map[string]any)
					if r.URL.Path != "/api/chat" || format["type"] != "object" || body["options"] != nil || body["think"] != nil {
						t.Error("wrong Ollama protocol")
					}
					_, _ = io.WriteString(w, `{"message":{"content":"{\"title\":\"Example translation\"}"},"done":true}`)
				default:
					if r.URL.Path != "/v1/chat/completions" {
						t.Error("wrong OpenAI protocol")
					}
					_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"title\":\"Example translation\"}"},"finish_reason":"stop"}]}`)
				}
			}))
			defer upstream.Close()
			f := newManualOverrideFixture(t, config.Config{})
			scope := ""
			if kind == "ollama" {
				scope = "other_machine"
			}
			p, err := llm.Normalize(llm.Provider{PresetID: kind, OllamaScope: scope, BaseURL: upstream.URL, APIKey: "synthetic-token"})
			if err != nil {
				t.Fatal(err)
			}
			client, closeClient, err := f.server.llmClient(context.Background(), p, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer closeClient()
			models, err := client.Models(context.Background())
			if err != nil || len(models) != 1 {
				t.Fatalf("models=%v err=%v", models, err)
			}
			result, err := client.Translate(context.Background(), "example-model", "", "zh-cn", llm.Text{Title: "Example original"})
			if err != nil || result.Title != "Example translation" || requests.Load() != 2 {
				t.Fatalf("translation=%+v err=%v requests=%d", result, err, requests.Load())
			}
		})
	}
}
func TestLLMOllamaConstrainsEntryCountsAndSendsTuning(t *testing.T) {
	t.Parallel()
	var body struct {
		Format struct {
			Required   []string `json:"required"`
			Properties map[string]struct {
				MinItems int `json:"minItems"`
				MaxItems int `json:"maxItems"`
			} `json:"properties"`
			AdditionalProperties *bool `json:"additionalProperties"`
		} `json:"format"`
		Options map[string]any `json:"options"`
		Think   *bool          `json:"think"`
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, `{"message":{"content":"{\"tags\":[\"one\",\"two\"],\"lyrics\":[\"a\",\"b\",\"c\"]}"},"done":true}`)
	}))
	defer upstream.Close()
	f := newManualOverrideFixture(t, config.Config{})
	p, err := llm.Normalize(llm.Provider{PresetID: "ollama", OllamaScope: "other_machine", BaseURL: upstream.URL, OllamaContextLength: 8192, OllamaDisableThinking: true})
	if err != nil {
		t.Fatal(err)
	}
	client, closeClient, err := f.server.llmClient(context.Background(), p, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	if _, err := client.Translate(context.Background(), "example-model", "", "zh-cn", llm.Text{Tags: []string{"x", "y"}, Lyrics: []string{"l1", "l2", "l3"}}); err != nil {
		t.Fatal(err)
	}
	tags, lyrics := body.Format.Properties["tags"], body.Format.Properties["lyrics"]
	if tags.MinItems != 2 || tags.MaxItems != 2 || lyrics.MinItems != 3 || lyrics.MaxItems != 3 {
		t.Fatalf("entry counts not fixed: tags=%+v lyrics=%+v", tags, lyrics)
	}
	if len(body.Format.Properties) != 2 || len(body.Format.Required) != 2 || body.Format.AdditionalProperties == nil || *body.Format.AdditionalProperties {
		t.Fatalf("schema keys not fixed: %+v", body.Format)
	}
	if body.Options["num_ctx"] != float64(8192) || body.Think == nil || *body.Think {
		t.Fatalf("tuning not sent: options=%v think=%v", body.Options, body.Think)
	}
}

// llmEnvelopeOfSize is a valid OpenAI-style translation answer padded to exactly
// size bytes, so the response limit is the only reason to refuse it.
func llmEnvelopeOfSize(size int) string {
	const prefix = `{"choices":[{"message":{"content":"{\"title\":\"Example translation\"}"},"finish_reason":"stop"}],"pad":"`
	const suffix = `"}`
	return prefix + strings.Repeat("x", size-len(prefix)-len(suffix)) + suffix
}

func TestLLMTransportRefusesRedirectsAndBoundsResponses(t *testing.T) {
	t.Parallel()
	isTimeout := func(err error) bool {
		var network net.Error
		return errors.As(err, &network) && network.Timeout() && errors.Is(err, llm.ErrResultUnknown)
	}
	redirected := func(err error) bool {
		var rejected llm.UpstreamError
		return errors.As(err, &rejected) && rejected.Status == http.StatusTemporaryRedirect
	}
	tooLarge := func(err error) bool {
		return errors.Is(err, llm.ErrInvalidResult) && strings.Contains(err.Error(), "too large")
	}
	scenarios := []struct {
		name string
		// timeout bounds the request; only the timeout scenario may hit it.
		timeout time.Duration
		// requests is how many requests the configured origin must see.
		requests int32
		// accept is true for the control that proves the transport still answers.
		accept bool
		check  func(error) bool
	}{
		{name: "at_limit_accepted", timeout: 5 * time.Second, requests: 1, accept: true},
		{name: "redirect_same_origin", timeout: 5 * time.Second, requests: 1, check: redirected},
		{name: "redirect_other_origin", timeout: 5 * time.Second, requests: 1, check: redirected},
		{name: "declared_limit", timeout: 5 * time.Second, requests: 1, check: tooLarge},
		{name: "streamed_limit", timeout: 5 * time.Second, requests: 1, check: tooLarge},
		{name: "timeout", timeout: 50 * time.Millisecond, requests: 1, check: isTimeout},
		{name: "cancel", timeout: 5 * time.Second, requests: 0, check: func(err error) bool { return errors.Is(err, context.Canceled) }},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			var targets, origin, followed atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targets.Add(1) }))
			defer target.Close()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/elsewhere" {
					followed.Add(1)
					return
				}
				origin.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				switch scenario.name {
				case "at_limit_accepted":
					_, _ = io.WriteString(w, llmEnvelopeOfSize(llm.ResponseLimit))
				case "redirect_same_origin":
					http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
				case "redirect_other_origin":
					http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
				case "declared_limit":
					w.Header().Set("Content-Length", jsonNumber(llm.ResponseLimit+1))
					w.WriteHeader(http.StatusOK)
				case "streamed_limit":
					if flush, ok := w.(http.Flusher); ok {
						flush.Flush()
					}
					_, _ = io.WriteString(w, llmEnvelopeOfSize(llm.ResponseLimit+1))
				case "timeout":
					<-r.Context().Done()
				}
			}))
			defer upstream.Close()
			f := newManualOverrideFixture(t, config.Config{})
			p, err := llm.Normalize(llm.Provider{PresetID: "custom-openai", BaseURL: upstream.URL, APIKey: "synthetic-token"})
			if err != nil {
				t.Fatal(err)
			}
			client, closeClient, err := f.server.llmClient(context.Background(), p, scenario.timeout)
			if err != nil {
				t.Fatal(err)
			}
			defer closeClient()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if scenario.name == "cancel" {
				cancel()
			}
			result, err := client.Translate(ctx, "example-model", "", "zh-cn", llm.Text{Title: "Example"})
			switch {
			case scenario.accept:
				if err != nil || result.Title != "Example translation" {
					t.Fatalf("an answer of exactly the limit was refused: %+v, %v", result, err)
				}
			case err == nil:
				t.Fatalf("unsafe or unbounded response accepted: %+v", result)
			case !scenario.check(err):
				t.Fatalf("refused for the wrong reason: %v", err)
			}
			if got := origin.Load(); got != scenario.requests {
				t.Fatalf("configured origin saw %d requests, want %d", got, scenario.requests)
			}
			if targets.Load() != 0 || followed.Load() != 0 {
				t.Fatalf("a redirect was followed: other origin %d, same origin %d", targets.Load(), followed.Load())
			}
		})
	}
}
func TestLLMDemoAndLeastPrivilegeBoundary(t *testing.T) {
	t.Parallel()
	// Demo lists sample translation models (TestDemoShowsTranslationPlanAndSampleModels) and refuses the rest.
	f := newManualOverrideFixture(t, config.Config{Mode: "demo"})
	for _, handler := range []http.HandlerFunc{f.server.listLLMTranslations} {
		w := httptest.NewRecorder()
		handler(w, llmTestRequest(f, "GET", "{}"))
		if w.Code != 403 {
			t.Fatalf("Demo status=%d body=%s", w.Code, w.Body.String())
		}
	}
	f = newManualOverrideFixture(t, config.Config{})
	r := llmTestRequest(f, "GET", "")
	r = r.WithContext(context.Background())
	w := httptest.NewRecorder()
	f.server.listLLMTranslationModels(w, r)
	if w.Code != 401 {
		t.Fatal("anonymous translation models exposed")
	}
}
