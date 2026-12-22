package openlist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// fakeServer serves a synthetic OpenList tree. Directories map a path to
// their entries.
type fakeServer struct {
	mu         sync.Mutex
	dirs       map[string][]Entry
	username   string
	password   string
	logins     atomic.Int32
	validToken atomic.Value
	lists      atomic.Int32
	failPath   string
	// refuseRefresh answers a refresh as a server does for an account that
	// may not write to the folder.
	refuseRefresh bool
	refreshes     atomic.Int32
	// beforePage, if set, runs before a page is served, with mu held and the
	// count of list requests so far, so it may change dirs.
	beforePage func(request int32)
}

// set replaces a directory's entries, or removes it for nil.
func (fake *fakeServer) set(dir string, entries []Entry) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if entries == nil {
		delete(fake.dirs, dir)
		return
	}
	fake.dirs[dir] = entries
}

func (fake *fakeServer) handler(t *testing.T) http.Handler {
	t.Helper()
	fake.validToken.Store("token-1")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var body loginRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		fake.logins.Add(1)
		if body.Username != fake.username || body.Password != fake.password {
			writeEnvelope(w, 400, "password is incorrect", nil)
			return
		}
		writeEnvelope(w, 200, "success", map[string]string{"token": fake.validToken.Load().(string)})
	})
	mux.HandleFunc("POST /api/fs/list", func(w http.ResponseWriter, r *http.Request) {
		request := fake.lists.Add(1)
		if fake.username != "" && r.Header.Get("Authorization") != fake.validToken.Load().(string) {
			writeEnvelope(w, 401, "token is expired", nil)
			return
		}
		var body listRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if body.Refresh {
			fake.refreshes.Add(1)
			if fake.refuseRefresh {
				writeEnvelope(w, 403, "Refresh without permission", nil)
				return
			}
		}
		if body.Path == fake.failPath {
			writeEnvelope(w, 500, "failed get storage", nil)
			return
		}
		if fake.beforePage != nil {
			fake.beforePage(request)
		}
		entries, ok := fake.dirs[body.Path]
		if !ok {
			writeEnvelope(w, 500, "failed get objs: object not found", nil)
			return
		}
		start := (body.Page - 1) * body.PerPage
		end := min(start+body.PerPage, len(entries))
		if start > len(entries) {
			start = len(entries)
		}
		writeEnvelope(w, 200, "success", map[string]any{"content": entries[start:end], "total": len(entries)})
	})
	return mux
}

func writeEnvelope(w http.ResponseWriter, code int, message string, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message, "data": data})
}

func dir(name string) Entry { return Entry{Name: name, IsDir: true} }

func file(name string, size int64, sign string) Entry {
	return Entry{Name: name, Size: size, Sign: sign}
}

func newTestClient(t *testing.T, fake *fakeServer, creds Credentials, tokens *TokenStore) *Client {
	t.Helper()
	server := httptest.NewServer(fake.handler(t))
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL+"/", server.Client(), creds, tokens, "source:1")
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestListReadsEveryPage(t *testing.T) {
	entries := []Entry{}
	for index := 0; index < listPageSize*2+3; index++ {
		entries = append(entries, file("track.mp3", int64(index), ""))
	}
	fake := &fakeServer{dirs: map[string][]Entry{"/": entries}}
	client := newTestClient(t, fake, Credentials{}, nil)

	got, err := client.List(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(entries) || fake.lists.Load() != 3 {
		t.Fatalf("listed %d entries in %d requests", len(got), fake.lists.Load())
	}
}

func TestListIsNotTrustedWhenTheFolderChangesBetweenPages(t *testing.T) {
	entries := []Entry{}
	for index := 0; index < listPageSize*2+1; index++ {
		entries = append(entries, dir(fmt.Sprintf("RJ%08d", index+1)))
	}
	survivor := entries[listPageSize].Name
	fake := &fakeServer{dirs: map[string][]Entry{"/": entries}}
	// An entry of the first page is deleted before the second page is read,
	// as a storage the server does not cache allows: every later entry moves
	// one page position up, and the first one of the second page would be
	// skipped.
	fake.beforePage = func(request int32) {
		if request == 2 {
			fake.dirs["/"] = slices.Delete(slices.Clone(fake.dirs["/"]), 4, 5)
		}
	}
	client := newTestClient(t, fake, Credentials{}, nil)
	got, err := client.List(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(entries)-1 || !slices.ContainsFunc(got, func(entry Entry) bool { return entry.Name == survivor }) {
		t.Fatalf("listed %d entries, survivor kept %v; want the folder read again whole",
			len(got), slices.ContainsFunc(got, func(entry Entry) bool { return entry.Name == survivor }))
	}

	// A folder that keeps changing is not listed at all.
	fake.beforePage = func(request int32) {
		fake.dirs["/"] = append(slices.Clone(fake.dirs["/"]), dir(fmt.Sprintf("RJ1%07d", request)))
	}
	if _, err := client.List(context.Background(), "/"); !errors.Is(err, ErrListingChanged) {
		t.Fatalf("a folder changing on every page: err = %v, want ErrListingChanged", err)
	}
}

func TestClientSignsInAgainOnceWhenTheTokenExpires(t *testing.T) {
	fake := &fakeServer{username: "reader", password: "synthetic-password", dirs: map[string][]Entry{"/": {}}}
	tokens := NewTokenStore()
	client := newTestClient(t, fake, Credentials{Username: "reader", Password: "synthetic-password"}, tokens)

	if err := client.Health(context.Background(), "/"); err != nil {
		t.Fatal(err)
	}
	fake.validToken.Store("token-2")
	if err := client.Health(context.Background(), "/"); err != nil {
		t.Fatal(err)
	}
	if fake.logins.Load() != 2 {
		t.Fatalf("logins = %d, want 2", fake.logins.Load())
	}
}

func TestClientReportsRejectedCredentials(t *testing.T) {
	fake := &fakeServer{username: "reader", password: "synthetic-password", dirs: map[string][]Entry{"/": {}}}
	client := newTestClient(t, fake, Credentials{Username: "reader", Password: "synthetic-wrong"}, nil)

	err := client.Health(context.Background(), "/")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || fake.logins.Load() != 1 {
		t.Fatalf("err = %v after %d logins", err, fake.logins.Load())
	}
	if strings.Contains(err.Error(), "incorrect") {
		t.Fatal("the server's message leaked into the error text")
	}
}

func TestAPICallsDoNotFollowRedirects(t *testing.T) {
	var followed atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, server.Client(), Credentials{Username: "reader", Password: "synthetic-password"}, nil, "source:1")
	if err != nil {
		t.Fatal(err)
	}

	if err := client.Health(context.Background(), "/"); !errors.Is(err, ErrRedirect) {
		t.Fatalf("err = %v, want ErrRedirect", err)
	}
	if followed.Load() {
		t.Fatal("the login was sent to the redirect target")
	}
}

// A server behind a bot filter answers Go's default User-Agent with HTTP 403
// before OpenList sees the request, so sign-in and listing name the client.
func TestAPICallsNameTheClientPastABotFilter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if agent := r.UserAgent(); !strings.HasPrefix(agent, "Kikoto/") || strings.Contains(agent, "Go-http-client") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/api/auth/login":
			_, _ = io.WriteString(w, `{"code":200,"data":{"token":"synthetic-token"}}`)
		case "/api/fs/list":
			_, _ = io.WriteString(w, `{"code":200,"data":{"content":[{"name":"RJ00000001","is_dir":true}],"total":1}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewClient(server.URL, server.Client(), Credentials{Username: "reader", Password: "synthetic-password"}, nil, "source:1")
	if err != nil {
		t.Fatal(err)
	}

	entries, err := client.List(context.Background(), "/")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "RJ00000001" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestNotFoundIsRecognized(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{}}
	client := newTestClient(t, fake, Credentials{}, nil)

	_, err := client.List(context.Background(), "/missing")
	if !IsNotFound(err) {
		t.Fatalf("err = %v, want not found", err)
	}
	// A WebDAV-backed storage reports the remote server's status instead.
	for message, want := range map[string]bool{
		"failed get objs: failed to list objs: PROPFIND /Example/RJ00000001 Work/: 404": true,
		"failed get objs: failed to list objs: PROPFIND /Example/404 Remix/: 500":       false,
		"failed get storage": false,
	} {
		if got := IsNotFound(&APIError{Code: http.StatusInternalServerError, Message: message}); got != want {
			t.Errorf("%q: IsNotFound = %v, want %v", message, got, want)
		}
	}
}

func TestOnlyAFailureThatMayPassIsTransient(t *testing.T) {
	signIn := func(err error) error { return &SignInError{Err: err} }
	for _, test := range []struct {
		name string
		err  error
		want bool
	}{
		{"HTTP 503", StatusError{Code: http.StatusServiceUnavailable}, true},
		{"HTTP 429", StatusError{Code: http.StatusTooManyRequests}, true},
		{"HTTP 403", StatusError{Code: http.StatusForbidden}, false},
		{"code 429", &APIError{Code: http.StatusTooManyRequests}, true},
		{"code 500 for a missing path", &APIError{Code: http.StatusInternalServerError, Message: "failed get objs: object not found"}, false},
		{"code 500 for a storage", &APIError{Code: http.StatusInternalServerError, Message: "failed get storage"}, false},
		{"origin asked to retry later", fmt.Errorf("list: %w", ErrRateLimited), true},
		{"sign-in while the server fails", signIn(StatusError{Code: http.StatusBadGateway}), true},
		{"sign-in blocked after wrong passwords", signIn(&APIError{Code: http.StatusTooManyRequests}), false},
		{"missing path whose parent then fails", errors.Join(&APIError{Code: http.StatusInternalServerError}, StatusError{Code: http.StatusBadGateway}), true},
	} {
		if got := IsTransient(test.err); got != test.want {
			t.Errorf("%s: IsTransient = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestDownloadURLEscapesEachSegmentBelowTheBasePath(t *testing.T) {
	client, err := NewClient("https://files.example.test/openlist/", http.DefaultClient, Credentials{}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	got := client.DownloadURL("/ASMR/RJ00000001 #1/トラック 01.mp3", "sig=1")
	want := "https://files.example.test/openlist/d/ASMR/RJ00000001%20%231/%E3%83%88%E3%83%A9%E3%83%83%E3%82%AF%2001.mp3?sign=sig%3D1"
	if got != want {
		t.Fatalf("url = %s, want %s", got, want)
	}
}

func TestTreeListsFoldersBeforeFiles(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/RJ00000001":       {file("b.mp3", 2, "s2"), dir("Extra"), file("a.mp3", 1, "s1")},
		"/RJ00000001/Extra": {file("c.txt", 3, "")},
	}}
	client := newTestClient(t, fake, Credentials{}, nil)

	nodes, err := Tree(context.Background(), client, "/RJ00000001")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 3 || nodes[0].Name != "Extra" || nodes[1].Name != "a.mp3" || nodes[0].Children[0].Path != "/RJ00000001/Extra/c.txt" {
		t.Fatalf("tree = %+v", nodes)
	}
}
