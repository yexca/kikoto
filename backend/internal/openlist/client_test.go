package openlist

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeServer serves a synthetic OpenList tree. Directories map a path to
// their entries.
type fakeServer struct {
	dirs       map[string][]Entry
	username   string
	password   string
	logins     atomic.Int32
	validToken atomic.Value
	lists      atomic.Int32
	failPath   string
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
		fake.lists.Add(1)
		if fake.username != "" && r.Header.Get("Authorization") != fake.validToken.Load().(string) {
			writeEnvelope(w, 401, "token is expired", nil)
			return
		}
		var body listRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Path == fake.failPath {
			writeEnvelope(w, 500, "failed get storage", nil)
			return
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

func TestCrawlFindsOutermostWorkFoldersWithinDepthBelowRoot(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/Media":                              {dir("ASMR"), dir("Movies")},
		"/Media/ASMR":                         {dir("RJ00000001 First"), dir("Circle A"), dir("#recycle"), file("RJ00000009.txt", 1, "")},
		"/Media/ASMR/Circle A":                {dir("[RJ00000002] Second"), dir("Deeper")},
		"/Media/ASMR/Circle A/Deeper":         {dir("Deepest")},
		"/Media/ASMR/Circle A/Deeper/Deepest": {dir("RJ00000003")},
		"/Media/ASMR/#recycle":                {dir("RJ00000004")},
		"/Media/ASMR/RJ00000001 First":        {dir("RJ00000005 bonus")},
	}}
	client := newTestClient(t, fake, Credentials{}, nil)

	index, err := Crawl(context.Background(), client, "/Media/ASMR/", 3)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, folder := range index.Folders {
		got = append(got, folder.Code+"="+folder.Path)
	}
	want := []string{"RJ00000001=/Media/ASMR/RJ00000001 First", "RJ00000002=/Media/ASMR/Circle A/[RJ00000002] Second"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("folders = %v, want %v", got, want)
	}
	if _, ok := index.Lookup("rj00000002"); !ok {
		t.Fatal("lookup of an indexed code failed")
	}
	if _, ok := index.Lookup("RJ00000003"); ok {
		t.Fatal("a folder below the scan depth was indexed")
	}
}

func TestCrawlFailsWhenAnyDirectoryCannotBeListed(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{
		"/":  {dir("A"), dir("B")},
		"/A": {dir("RJ00000001")},
		"/B": {dir("RJ00000002")},
	}, failPath: "/B"}
	client := newTestClient(t, fake, Credentials{}, nil)

	if _, err := Crawl(context.Background(), client, "/", 3); err == nil {
		t.Fatal("a partial listing produced an index")
	}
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

func TestNotFoundIsRecognized(t *testing.T) {
	fake := &fakeServer{dirs: map[string][]Entry{}}
	client := newTestClient(t, fake, Credentials{}, nil)

	_, err := client.List(context.Background(), "/missing")
	if !IsNotFound(err) {
		t.Fatalf("err = %v, want not found", err)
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

func TestIndexCacheSharesOneCrawlAndRebuildsForAnotherKey(t *testing.T) {
	cache := NewIndexCache(time.Hour)
	var builds atomic.Int32
	build := func(context.Context) (Index, error) {
		builds.Add(1)
		return Index{Folders: []WorkFolder{{Code: "RJ00000001"}}}, nil
	}
	for range 3 {
		if _, err := cache.Get(context.Background(), 1, "a", build); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := cache.Get(context.Background(), 1, "b", build); err != nil {
		t.Fatal(err)
	}
	if builds.Load() != 2 {
		t.Fatalf("builds = %d, want 2", builds.Load())
	}
}

func TestIndexCacheAnswersAFailedCrawlUntilItsBackoffPasses(t *testing.T) {
	cache := NewIndexCache(time.Hour)
	var builds atomic.Int32
	failing := func(context.Context) (Index, error) {
		builds.Add(1)
		return Index{}, errors.New("offline")
	}
	for range 2 {
		if _, err := cache.Get(context.Background(), 1, "a", failing); err == nil {
			t.Fatal("a failed crawl returned an index")
		}
	}
	if builds.Load() != 1 {
		t.Fatalf("builds = %d, want the failure answered without another crawl", builds.Load())
	}
	cache.FailureBackoff = 0
	ok := func(context.Context) (Index, error) { return Index{Root: "/"}, nil }
	if _, err := cache.Get(context.Background(), 1, "a", ok); err != nil {
		t.Fatalf("the source was not listed again after the backoff: %v", err)
	}
}

func TestIndexCacheAnswersAStaleIndexWhileItRefreshes(t *testing.T) {
	cache := NewIndexCache(time.Hour)
	first := func(context.Context) (Index, error) { return Index{Root: "/first"}, nil }
	if _, err := cache.Get(context.Background(), 1, "a", first); err != nil {
		t.Fatal(err)
	}
	cache.TTL = 0
	release := make(chan struct{})
	refreshed := func(context.Context) (Index, error) {
		<-release
		return Index{Root: "/second"}, nil
	}
	index, err := cache.Get(context.Background(), 1, "a", refreshed)
	if err != nil || index.Root != "/first" {
		t.Fatalf("index = %+v, err = %v, want the stale index at once", index, err)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		cache.TTL = time.Hour
		index, err = cache.Get(context.Background(), 1, "a", refreshed)
		if err == nil && index.Root == "/second" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("index = %+v, err = %v, want the refreshed index", index, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
