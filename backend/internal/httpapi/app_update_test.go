package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/outbound"
)

type updateRoundTripper func(*http.Request) (*http.Response, error)

func (fn updateRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestHighestStableReleaseIgnoresPreReleasesAndNonVersionTags(t *testing.T) {
	t.Parallel()
	got := highestStableRelease([]githubRelease{{TagName: "v0.4.1"}, {TagName: "v0.5.0-rc.1"}, {TagName: "main"}, {TagName: "v0.10.0"}})
	if got != "v0.10.0" {
		t.Fatalf("highestStableRelease() = %q, want v0.10.0", got)
	}
}

func TestHighestStableReleaseIgnoresUnpublishedReleases(t *testing.T) {
	t.Parallel()
	got := highestStableRelease([]githubRelease{{TagName: "v0.4.1"}, {TagName: "v0.6.0", Draft: true}, {TagName: "v0.5.0", Prerelease: true}})
	if got != "v0.4.1" {
		t.Fatalf("highestStableRelease() = %q, want v0.4.1", got)
	}
}

func TestAppUpdateEndpointsBuildReleaseURL(t *testing.T) {
	t.Parallel()
	endpoints := appUpdateEndpoints{releasesURL: "https://example.test/releases"}
	if got := endpoints.releaseURL("v0.5.0"); got != "https://example.test/releases/tag/v0.5.0" {
		t.Fatalf("releaseURL() = %q", got)
	}
	if got := endpoints.releaseURL(" "); got != "" {
		t.Fatalf("empty releaseURL() = %q", got)
	}
}

func TestAppUpdateCachesSuccessfulGitHubResult(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	server := NewServer(nil, config.Config{})
	server.updateHTTPClient = &http.Client{Transport: updateRoundTripper(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		if request.URL.String() != server.appUpdateEndpoints.releasesAPIURL {
			t.Fatalf("URL = %q, want %q", request.URL.String(), server.appUpdateEndpoints.releasesAPIURL)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`[{"tag_name":"v99.0.0"}]`))}, nil
	})}
	for range 2 {
		response := httptest.NewRecorder()
		server.getAppUpdate(response, httptest.NewRequest(http.MethodGet, "/api/app-update", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("GitHub calls = %d, want 1", calls.Load())
	}
}

func TestAppUpdateSanitizesUpstreamFailure(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{})
	server.updateHTTPClient = &http.Client{Transport: updateRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("private upstream detail"))}, nil
	})}
	response := httptest.NewRecorder()
	server.getAppUpdate(response, httptest.NewRequest(http.MethodGet, "/api/app-update", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if strings.Contains(response.Body.String(), "private upstream detail") {
		t.Fatalf("response leaks upstream detail: %s", response.Body.String())
	}
}

func appUpdateBodyOfSize(size int) string {
	const prefix = `[{"tag_name":"v99.0.0","body":"`
	const suffix = `"}]`
	return prefix + strings.Repeat("x", size-len(prefix)-len(suffix)) + suffix
}

func TestAppUpdateClientRefusesRedirectsAndBoundsResponses(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"at_limit_accepted", "over_limit_rejected", "redirect_same_origin", "redirect_other_origin"} {
		t.Run(scenario, func(t *testing.T) {
			var otherHits, sameOriginRedirectHits atomic.Int32
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				otherHits.Add(1)
				_, _ = io.WriteString(w, `[{"tag_name":"v99.0.0"}]`)
			}))
			defer other.Close()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/elsewhere" {
					sameOriginRedirectHits.Add(1)
					_, _ = io.WriteString(w, `[{"tag_name":"v99.0.0"}]`)
					return
				}
				switch scenario {
				case "at_limit_accepted":
					_, _ = io.WriteString(w, appUpdateBodyOfSize(appUpdateMaxBody))
				case "over_limit_rejected":
					_, _ = io.WriteString(w, appUpdateBodyOfSize(appUpdateMaxBody+1))
				case "redirect_same_origin":
					http.Redirect(w, r, "/elsewhere", http.StatusFound)
				case "redirect_other_origin":
					http.Redirect(w, r, other.URL+"/releases", http.StatusFound)
				}
			}))
			defer upstream.Close()
			server := NewServer(openMigratedTestDB(t), config.Config{})
			server.appUpdateEndpoints.releasesAPIURL = upstream.URL + "/releases"
			server.appUpdateEndpoints.policyFor = func(proxy *url.URL) (*outbound.Policy, error) {
				return outbound.NewPolicy([]outbound.Destination{{URL: server.appUpdateEndpoints.releasesAPIURL, AllowPrivate: true}}, outbound.Options{Proxy: proxy})
			}
			result, err := server.fetchAppUpdate(context.Background())
			switch scenario {
			case "at_limit_accepted":
				if err != nil || result.LatestVersion != "v99.0.0" {
					t.Fatalf("at-limit release answer = %+v, err = %v", result, err)
				}
			case "over_limit_rejected":
				if err == nil || !strings.Contains(err.Error(), "exceeds limit") {
					t.Fatalf("over-limit error = %v, want exceeds limit", err)
				}
			case "redirect_same_origin", "redirect_other_origin":
				if err == nil || !strings.Contains(err.Error(), "status 302") {
					t.Fatalf("redirect error = %v, want status 302 refusal", err)
				}
			}
			if otherHits.Load() != 0 || sameOriginRedirectHits.Load() != 0 {
				t.Fatalf("redirect was followed: other=%d same_origin=%d", otherHits.Load(), sameOriginRedirectHits.Load())
			}
		})
	}
}
