package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
)

// A media ticket lets a native shell's media element load a media stream
// straight from the server: the WebView cannot attach the bearer session to
// those requests, and the session itself never goes into a URL. The ticket is
// derived from one session, reads only the routes of mediaTicketRoute, expires,
// and stops working with its session.
//
//	ticket  = "1." + b64url(payload) + "." + b64url(mac)
//	payload = SessionKey(token) as 32 raw bytes || expiry as uint64 Unix seconds
//	mac     = HMAC-SHA256(key, mediaTicketDomain || payload)
//
// The payload names the stored session digest, which is not a bearer token,
// and no user, path, or permission: every request loads the session's user
// again. Tickets are never logged.
const (
	mediaTicketVersion  = "1"
	mediaTicketQuery    = "ticket"
	mediaTicketLifetime = 12 * time.Hour
	mediaTicketDomain   = "kikoto-media-ticket\x00"
	mediaTicketKeyBytes = sha256.Size
	mediaTicketPayload  = mediaTicketKeyBytes + 8
)

// mediaTicketRoute lists the media streams a ticket reads: direct file
// streams, HLS playlists and their sections, and remote-source media streams.
// The frontend and the Android shell keep the same list, and
// contract/native-routes.json holds all three to it.
var mediaTicketRoute = regexp.MustCompile(`^/api/(?:(?:media|records/assets)/[1-9][0-9]*/(?:stream|hls/(?:index\.m3u8|init\.m4s|segment-[0-9]{6}\.(?:ts|m4s)))|remote-sources/[1-9][0-9]*/works/[^/]+/media)$`)

// mediaTicketSigner holds the ticket key. The key lives only in this process,
// like the remote image token key: a copied database and backup cannot forge a
// ticket, and a restart ends every ticket, which clients replace.
type mediaTicketSigner struct {
	once sync.Once
	key  []byte
	err  error
}

func (signer *mediaTicketSigner) secret() ([]byte, error) {
	signer.once.Do(func() {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			signer.err = err
			return
		}
		signer.key = key
	})
	return signer.key, signer.err
}

func (signer *mediaTicketSigner) mac(payload []byte) ([]byte, error) {
	key, err := signer.secret()
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(mediaTicketDomain))
	mac.Write(payload)
	return mac.Sum(nil), nil
}

// issue returns a ticket for the session stored under sessionKey.
func (signer *mediaTicketSigner) issue(sessionKey string, expiresAt time.Time) (string, error) {
	digest, err := hex.DecodeString(sessionKey)
	if err != nil || len(digest) != mediaTicketKeyBytes {
		return "", errInvalidMediaTicketSession
	}
	payload := make([]byte, 0, mediaTicketPayload)
	payload = append(payload, digest...)
	payload = binary.BigEndian.AppendUint64(payload, uint64(expiresAt.Unix()))
	mac, err := signer.mac(payload)
	if err != nil {
		return "", err
	}
	return mediaTicketVersion + "." + base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(mac), nil
}

// sessionKey returns the session key of a valid, unexpired ticket.
func (signer *mediaTicketSigner) sessionKey(ticket string, now time.Time) (string, bool) {
	version, rest, ok := strings.Cut(ticket, ".")
	if !ok || version != mediaTicketVersion {
		return "", false
	}
	encodedPayload, encodedMAC, ok := strings.Cut(rest, ".")
	if !ok {
		return "", false
	}
	payload, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil || len(payload) != mediaTicketPayload {
		return "", false
	}
	presented, err := base64.RawURLEncoding.DecodeString(encodedMAC)
	if err != nil {
		return "", false
	}
	expected, err := signer.mac(payload)
	if err != nil || !hmac.Equal(presented, expected) {
		return "", false
	}
	if expiry := int64(binary.BigEndian.Uint64(payload[mediaTicketKeyBytes:])); now.Unix() >= expiry {
		return "", false
	}
	return hex.EncodeToString(payload[:mediaTicketKeyBytes]), true
}

var errInvalidMediaTicketSession = errors.New("media ticket session is invalid")

type mediaTicketContextKey struct{}

// withMediaTicket marks a request authenticated by ticket, keeping the ticket
// for the HLS playlist to hand to its sections.
func withMediaTicket(ctx context.Context, ticket string) context.Context {
	return context.WithValue(ctx, mediaTicketContextKey{}, ticket)
}

// requestMediaTicket returns the ticket that authenticated the request, or "".
func requestMediaTicket(ctx context.Context) string {
	ticket, _ := ctx.Value(mediaTicketContextKey{}).(string)
	return ticket
}

// presentedMediaTicket returns the ticket of a read on a ticket route that
// carries exactly one, non-empty ticket.
func presentedMediaTicket(r *http.Request) string {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return ""
	}
	if !mediaTicketRoute.MatchString(r.URL.Path) {
		return ""
	}
	values := r.URL.Query()[mediaTicketQuery]
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

// issueMediaTicket answers POST /api/auth/media-ticket for a native shell's
// bearer session. A browser's cookie session does not need one: its media
// elements carry the cookie.
func (s *Server) issueMediaTicket(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	sessionID := bearerSessionID(r)
	if s.cfg.IsDemo() || s.cfg.IsDevelopment() || sessionID == "" || !isMobileAuthRequest(r) {
		writeAPIError(w, http.StatusNotFound, "not_found", "media tickets are issued to native app sessions only", false)
		return
	}
	if _, ok := userFromContext(r.Context()); !ok {
		writeAPIError(w, http.StatusUnauthorized, "authentication_required", "login required", false)
		return
	}
	now := time.Now()
	expiresAt := now.Add(mediaTicketLifetime).Truncate(time.Second)
	ticket, err := s.mediaTickets.issue(account.SessionKey(sessionID), expiresAt)
	if err != nil {
		writeError(w, err)
		return
	}
	// expiresIn lets a client time the ticket on its own clock, which need not
	// agree with the server's.
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket":    ticket,
		"expiresAt": expiresAt.UTC().Format(time.RFC3339),
		"expiresIn": int64(expiresAt.Sub(now) / time.Second),
	})
}
