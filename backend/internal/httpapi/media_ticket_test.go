package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
)

type mediaTicketTestServer struct {
	server  *Server
	handler http.Handler
	session account.Session
}

// newMediaTicketTestServer serves one local audio file at location 1 and a
// remote stream at location 2, with a signed-in account-managed user.
func newMediaTicketTestServer(t *testing.T) mediaTicketTestServer {
	t.Helper()
	dataRoot := t.TempDir()
	mediaPath := filepath.Join(dataRoot, "RJ00000000", "track.mp3")
	if err := os.MkdirAll(filepath.Dir(mediaPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mediaPath, []byte("synthetic audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	db := openMigratedTestDB(t)
	execFetchTestStatements(t, db,
		`INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_local', 'Example Local', 'local_folder'), (2, 'example_remote', 'Example Remote', 'kikoeru_compatible')`,
		`INSERT INTO work (id, primary_code, title) VALUES (1, 'RJ00000000', 'Synthetic Work')`,
		`INSERT INTO work_source_presence (work_id, file_source_id, presence_type, availability) VALUES (1, 1, 'local', 'available'), (1, 2, 'source', 'available')`,
		`INSERT INTO media_item (id, work_id, kind, title, duration_seconds) VALUES (1, 1, 'audio', 'Track', 30)`,
		`INSERT INTO media_file_location (id, media_item_id, file_source_id, location_type, path, availability, duration_seconds) VALUES
			(1, 1, 1, 'local', 'RJ00000000/track.mp3', 'available', 30),
			(2, 1, 2, 'remote_stream', 'track.mp3', 'available', 30)`,
	)
	server := NewServer(db, config.Config{Mode: config.ModeProduction, RootUsername: "root", DataRoot: dataRoot, CacheRoot: t.TempDir()})
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })
	if err := server.LoadAccessPolicy(context.Background()); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	server.cachePlaybackProbe(mediaPath, info, playbackProbe{
		Format:  playbackProbeFormat{FormatName: "mp3", Duration: "30"},
		Streams: []playbackProbeStream{{CodecType: "audio", CodecName: "mp3", Channels: 2}},
	})
	createTestAdministrator(t, server, "root", "synthetic-root-password")
	createAccountManagedTestUser(t, server, "listener", "synthetic-listener-password")
	session, err := server.accountStore.Authenticate(context.Background(), "listener", "synthetic-listener-password", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return mediaTicketTestServer{server: server, handler: server.Routes(), session: session}
}

func (s mediaTicketTestServer) serve(method string, target string, prepare func(*http.Request)) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	if prepare != nil {
		prepare(request)
	}
	response := httptest.NewRecorder()
	s.handler.ServeHTTP(response, request)
	return response
}

func (s mediaTicketTestServer) nativeBearer(request *http.Request) {
	request.Header.Set("Authorization", "Bearer "+s.session.ID)
	request.Header.Set(mobileAuthHeader, "1")
}

func (s mediaTicketTestServer) issueTicket(t *testing.T) string {
	t.Helper()
	response := s.serve(http.MethodPost, "/api/auth/media-ticket", s.nativeBearer)
	if response.Code != http.StatusOK {
		t.Fatalf("issue media ticket = %d %s", response.Code, response.Body.String())
	}
	var payload struct {
		Ticket    string `json:"ticket"`
		ExpiresAt string `json:"expiresAt"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Ticket
}

// A native shell's bearer session gets a ticket; a browser cookie session,
// a request without the mobile header, and an anonymous visitor do not.
func TestMediaTicketIsIssuedToNativeBearerSessionsOnly(t *testing.T) {
	t.Parallel()
	s := newMediaTicketTestServer(t)

	before := time.Now()
	response := s.serve(http.MethodPost, "/api/auth/media-ticket", s.nativeBearer)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("native bearer = %d %v %s", response.Code, response.Header(), response.Body.String())
	}
	var payload struct {
		Ticket    string `json:"ticket"`
		ExpiresAt string `json:"expiresAt"`
		ExpiresIn int64  `json:"expiresIn"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	expiresAt, err := time.Parse(time.RFC3339, payload.ExpiresAt)
	if err != nil || expiresAt.Before(before.Add(mediaTicketLifetime-time.Minute)) || expiresAt.After(time.Now().Add(mediaTicketLifetime)) {
		t.Fatalf("expiresAt = %q, want about %s ahead", payload.ExpiresAt, mediaTicketLifetime)
	}
	// A client times the ticket from expiresIn, on its own clock.
	if lifetime := time.Duration(payload.ExpiresIn) * time.Second; lifetime <= mediaTicketLifetime-time.Minute || lifetime > mediaTicketLifetime {
		t.Fatalf("expiresIn = %d, want about %s", payload.ExpiresIn, mediaTicketLifetime)
	}
	if !strings.HasPrefix(payload.Ticket, "1.") || strings.Contains(payload.Ticket, s.session.ID) || strings.Contains(payload.Ticket, account.SessionKey(s.session.ID)) {
		t.Fatalf("ticket %q must be a version 1 ticket that carries neither the token nor its hex key", payload.Ticket)
	}

	for name, prepare := range map[string]func(*http.Request){
		"bearer without the mobile header": func(request *http.Request) {
			request.Header.Set("Authorization", "Bearer "+s.session.ID)
		},
		"cookie session": func(request *http.Request) {
			request.Header.Set(mobileAuthHeader, "1")
			request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: s.session.ID})
		},
	} {
		if response := s.serve(http.MethodPost, "/api/auth/media-ticket", prepare); response.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", name, response.Code)
		}
	}
	if response := s.serve(http.MethodPost, "/api/auth/media-ticket", nil); response.Code != http.StatusUnauthorized {
		t.Errorf("anonymous = %d, want 401", response.Code)
	}
	// A ticket cannot renew itself.
	if response := s.serve(http.MethodPost, "/api/auth/media-ticket?ticket="+payload.Ticket, func(request *http.Request) {
		request.Header.Set(mobileAuthHeader, "1")
	}); response.Code != http.StatusUnauthorized {
		t.Errorf("ticket as credential = %d, want 401", response.Code)
	}
}

// A ticket reads the allowlisted media streams with GET or HEAD while it is
// valid, and nothing else.
func TestMediaTicketReadsOnlyMediaStreams(t *testing.T) {
	t.Parallel()
	s := newMediaTicketTestServer(t)
	ticket := s.issueTicket(t)

	response := s.serve(http.MethodGet, "/api/media/1/stream?capabilities=audio-mp3&ticket="+ticket, nil)
	if response.Code != http.StatusOK || response.Body.String() != "synthetic audio" {
		t.Fatalf("ticketed stream = %d %s", response.Code, response.Body.String())
	}
	if response := s.serve(http.MethodHead, "/api/media/1/stream?capabilities=audio-mp3&ticket="+ticket, nil); response.Code != http.StatusOK {
		t.Fatalf("ticketed HEAD = %d", response.Code)
	}

	version, rest, _ := strings.Cut(ticket, ".")
	payload, mac, _ := strings.Cut(rest, ".")
	tamperedMAC := []byte(mac)
	tamperedMAC[0] ^= 1
	if tamperedMAC[0] == '.' {
		tamperedMAC[0] = 'A'
	}
	expired, err := s.server.mediaTickets.issue(account.SessionKey(s.session.ID), time.Now().Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	other := &Server{}
	foreign, err := other.mediaTickets.issue(account.SessionKey(s.session.ID), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"tampered mac":         "/api/media/1/stream?capabilities=audio-mp3&ticket=" + version + "." + payload + "." + string(tamperedMAC),
		"wrong version":        "/api/media/1/stream?capabilities=audio-mp3&ticket=2." + rest,
		"expired":              "/api/media/1/stream?capabilities=audio-mp3&ticket=" + expired,
		"another process key":  "/api/media/1/stream?capabilities=audio-mp3&ticket=" + foreign,
		"two tickets":          "/api/media/1/stream?capabilities=audio-mp3&ticket=" + ticket + "&ticket=" + ticket,
		"download route":       "/api/media/1/download?ticket=" + ticket,
		"playback info route":  "/api/media/1/playback?ticket=" + ticket,
		"json route":           "/api/works?ticket=" + ticket,
		"session route":        "/api/auth/me/preferences?ticket=" + ticket,
		"record listing route": "/api/records/tree?ticket=" + ticket,
	} {
		if response := s.serve(http.MethodGet, target, nil); response.Code != http.StatusUnauthorized {
			t.Errorf("%s = %d, want 401", name, response.Code)
		}
	}
	// A write never authenticates with a ticket: the request stays
	// anonymous and is refused before routing.
	if response := s.serve(http.MethodPost, "/api/media/1/stream?capabilities=audio-mp3&ticket="+ticket, nil); response.Code != http.StatusUnauthorized {
		t.Errorf("POST = %d, want 401", response.Code)
	}
}

func TestMediaTicketRouteAllowlist(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"/api/media/7/stream":                                  true,
		"/api/records/assets/7/stream":                         true,
		"/api/media/7/hls/index.m3u8":                          true,
		"/api/records/assets/7/hls/init.m4s":                   true,
		"/api/media/7/hls/segment-000042.ts":                   true,
		"/api/records/assets/7/hls/segment-000042.m4s":         true,
		"/api/remote-sources/7/works/RJ00000000/media":         true,
		"/api/media/0/stream":                                  false,
		"/api/media/7/download":                                false,
		"/api/media/7/asset":                                   false,
		"/api/media/7/subtitles/0.vtt":                         false,
		"/api/media/7/hls/segment-42.ts":                       false,
		"/api/records/assets/7/thumbnail":                      false,
		"/api/remote-sources/7/works/RJ00000000/text":          false,
		"/api/remote-sources/7/works/RJ00000000/media/extra":   false,
		"/api/remote-sources/7/images/example":                 false,
		"/kikoto/api/media/7/stream":                           false,
		"/api/media/7/stream/":                                 false,
		"/api/media/7/hls/index.m3u8/../../../works/7/details": false,
	} {
		if got := mediaTicketRoute.MatchString(path); got != want {
			t.Errorf("mediaTicketRoute(%q) = %v, want %v", path, got, want)
		}
	}
}

// Each request loads the ticket's session and user again, so signing out and
// disabling the account end the ticket at once.
func TestMediaTicketEndsWithItsSessionAndAccount(t *testing.T) {
	t.Parallel()
	s := newMediaTicketTestServer(t)
	ticket := s.issueTicket(t)
	if _, err := s.server.db.Exec(`UPDATE user_account SET enabled = 0 WHERE username = 'listener'`); err != nil {
		t.Fatal(err)
	}
	if response := s.serve(http.MethodGet, "/api/media/1/stream?capabilities=audio-mp3&ticket="+ticket, nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("ticket of a disabled account = %d, want 401", response.Code)
	}
	if _, err := s.server.db.Exec(`UPDATE user_account SET enabled = 1 WHERE username = 'listener'`); err != nil {
		t.Fatal(err)
	}
	if response := s.serve(http.MethodGet, "/api/media/1/stream?capabilities=audio-mp3&ticket="+ticket, nil); response.Code != http.StatusOK {
		t.Fatalf("ticket of the enabled account = %d, want 200", response.Code)
	}

	if response := s.serve(http.MethodPost, "/api/auth/logout", s.nativeBearer); response.Code != http.StatusOK {
		t.Fatalf("logout = %d %s", response.Code, response.Body.String())
	}
	if response := s.serve(http.MethodGet, "/api/media/1/stream?capabilities=audio-mp3&ticket="+ticket, nil); response.Code != http.StatusUnauthorized {
		t.Fatalf("ticket after sign-out = %d, want 401", response.Code)
	}
}

// With anonymous access on and remote browsing off, a ticket user reaches
// what a bearer user reaches, and a request whose ticket fails stays a
// local-only visitor.
func TestMediaTicketKeepsTheAnonymousLocalOnlyPolicy(t *testing.T) {
	t.Parallel()
	s := newMediaTicketTestServer(t)
	if _, err := s.server.db.Exec(`INSERT INTO app_setting (key, value_json) VALUES ('anonymous_access_enabled', 'true')`); err != nil {
		t.Fatal(err)
	}
	if err := s.server.LoadAccessPolicy(context.Background()); err != nil {
		t.Fatal(err)
	}
	ticket := s.issueTicket(t)
	_, rest, _ := strings.Cut(ticket, ".")

	refused := s.serve(http.MethodGet, "/api/media/2/stream?ticket=2."+rest, nil)
	if refused.Code != http.StatusUnauthorized || !strings.Contains(refused.Body.String(), "remote sources") {
		t.Fatalf("invalid ticket on a remote stream = %d %s, want the local-only refusal", refused.Code, refused.Body.String())
	}
	if response := s.serve(http.MethodGet, "/api/media/1/stream?capabilities=audio-mp3&ticket=2."+rest, nil); response.Code != http.StatusOK {
		t.Fatalf("invalid ticket on a local stream = %d, want the anonymous local read", response.Code)
	}
	bearer := s.serve(http.MethodGet, "/api/media/2/stream", s.nativeBearer)
	ticketed := s.serve(http.MethodGet, "/api/media/2/stream?ticket="+ticket, nil)
	if ticketed.Code == http.StatusUnauthorized || ticketed.Code != bearer.Code {
		t.Fatalf("ticketed remote stream = %d, bearer = %d; want the same signed-in answer", ticketed.Code, bearer.Code)
	}
}

// A playlist read with a ticket lists its segments with the same ticket, so
// a player that sends no headers can load them; a bearer playlist does not.
func TestMediaTicketHLSPlaylistCarriesTheTicket(t *testing.T) {
	t.Parallel()
	s := newMediaTicketTestServer(t)
	ticket := s.issueTicket(t)

	playlist := s.serve(http.MethodGet, "/api/media/1/hls/index.m3u8?ticket="+ticket, nil)
	if playlist.Code != http.StatusOK {
		t.Fatalf("ticketed playlist = %d %s", playlist.Code, playlist.Body.String())
	}
	body := playlist.Body.String()
	segments := 0
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "segment-") {
			segments++
			if !strings.Contains(line, "&ticket="+ticket) && !strings.Contains(line, "?ticket="+ticket) {
				t.Fatalf("segment %q does not carry the ticket", line)
			}
		}
	}
	if segments == 0 {
		t.Fatalf("playlist lists no segments:\n%s", body)
	}

	bearer := s.serve(http.MethodGet, "/api/media/1/hls/index.m3u8", s.nativeBearer)
	if bearer.Code != http.StatusOK || strings.Contains(bearer.Body.String(), "ticket=") {
		t.Fatalf("bearer playlist = %d:\n%s", bearer.Code, bearer.Body.String())
	}
}
