package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

type Store struct {
	db       *sqlutil.DB
	renewals sessionRenewals
}

const DemoUsername = "__demo__"

var ErrDemoAccountConflict = errors.New("reserved demo account username is already in use")

func NewStore(db *sqlutil.DB) *Store {
	return &Store{db: db}
}

type User struct {
	ID          int64    `json:"id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"displayName"`
	UILocale    string   `json:"uiLocale"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
	DevMode     bool     `json:"devMode"`
	DemoMode    bool     `json:"demoMode"`
	// PasswordManagedBy is "environment" for the environment-managed root
	// account and "account" otherwise.
	PasswordManagedBy string `json:"passwordManagedBy"`
}

const (
	UILocaleAuto     = "auto"
	UILocaleEnglish  = "en"
	UILocaleHans     = "zh-Hans"
	UILocaleHant     = "zh-Hant"
	UILocaleJapanese = "ja"
	UILocaleKorean   = "ko"
)

func NormalizeUILocale(value string) (string, bool) {
	switch strings.TrimSpace(value) {
	case UILocaleAuto:
		return UILocaleAuto, true
	case UILocaleEnglish:
		return UILocaleEnglish, true
	case UILocaleHans:
		return UILocaleHans, true
	case UILocaleHant:
		return UILocaleHant, true
	case UILocaleJapanese:
		return UILocaleJapanese, true
	case UILocaleKorean:
		return UILocaleKorean, true
	default:
		return "", false
	}
}

type Session struct {
	// ID is the bearer token returned to the client. Only its sessionKey is
	// stored, so a copy of the database cannot sign in.
	ID        string
	ExpiresAt time.Time
	User      User
}

func (s *Store) BootstrapDemo(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var userID int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM user_account WHERE username = ?", DemoUsername).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		result, insertErr := tx.ExecContext(ctx, `
			INSERT INTO user_account (username, display_name, role, enabled)
			VALUES (?, 'Demo', 'user', 1)
		`, DemoUsername)
		if insertErr != nil {
			return insertErr
		}
		userID, err = result.LastInsertId()
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		var credentialCount int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_password_credential WHERE user_id = ?", userID).Scan(&credentialCount); err != nil {
			return err
		}
		if credentialCount != 0 {
			return ErrDemoAccountConflict
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE user_account
			SET display_name = 'Demo', role = 'user', enabled = 1, updated_at = CURRENT_TIMESTAMP
			WHERE id = ?
		`, userID); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, "DELETE FROM user_session WHERE user_id = ?", userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO favorite_list (user_id, name, sort_order, kind) VALUES (?, '', -1, 'marked')", userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) LoadByUsername(ctx context.Context, username string) (User, error) {
	return s.load(ctx, "username = ?", username)
}

func (s *Store) LoadByID(ctx context.Context, id int64) (User, error) {
	return s.load(ctx, "id = ?", id)
}

func (s *Store) load(ctx context.Context, predicate string, value any) (User, error) {
	var user User
	err := s.db.QueryRowContext(ctx, `SELECT id, username, display_name, ui_locale, role FROM user_account WHERE `+predicate+` AND enabled = 1`, value).
		Scan(&user.ID, &user.Username, &user.DisplayName, &user.UILocale, &user.Role)
	if err != nil {
		return User{}, err
	}
	user.Permissions = PermissionsForRole(user.Role)
	return user, nil
}

const (
	// SessionIdleLifetime is how long a session lasts without use. Each use
	// extends it, so a session in use does not expire.
	SessionIdleLifetime = 30 * 24 * time.Hour
	// sessionRenewInterval is how far the expiry may trail a full lifetime
	// before a use extends it, so a session's expiry is written at most once
	// in this interval.
	sessionRenewInterval = 24 * time.Hour
	// sessionRenewRetry is how long after one renewal attempt the same session
	// starts no other, so a burst of requests makes one attempt and a skipped
	// renewal is tried again by a later use.
	sessionRenewRetry = time.Minute
	// sessionRenewTimeout bounds a renewal statement that got the writer.
	sessionRenewTimeout = 250 * time.Millisecond
	sessionTimeLayout   = "2006-01-02 15:04:05"
)

// sessionRenewals remembers, per session key, until when no renewal attempt
// starts. It lives in the process: a restart only allows one more attempt.
type sessionRenewals struct {
	mu        sync.Mutex
	notBefore map[string]time.Time
}

// begin reports whether a renewal attempt for key may start at now, and if so
// holds off every other attempt for key until sessionRenewRetry has passed.
func (r *sessionRenewals) begin(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for held, until := range r.notBefore {
		if !now.Before(until) {
			delete(r.notBefore, held)
		}
	}
	if _, held := r.notBefore[key]; held {
		return false
	}
	if r.notBefore == nil {
		r.notBefore = make(map[string]time.Time)
	}
	r.notBefore[key] = now.Add(sessionRenewRetry)
	return true
}

// ActiveSession is the account of a valid session. RenewedUntil is the
// session's new expiry when this use extended it, and zero otherwise.
type ActiveSession struct {
	User         User
	RenewedUntil time.Time
}

// UseSession resolves the bearer token sessionID as one use of its session.
func (s *Store) UseSession(ctx context.Context, sessionID string, now time.Time) (ActiveSession, error) {
	return s.UseSessionKey(ctx, sessionKey(sessionID), now)
}

// UseSessionKey resolves the session stored under key, the digest of its
// bearer token, as one use. A media ticket names its session this way. An
// expired session is deleted and reported as sql.ErrNoRows; a valid one is
// extended to a full SessionIdleLifetime from now once its expiry is more than
// sessionRenewInterval short of that. The extension never makes the use wait:
// see renewSession.
func (s *Store) UseSessionKey(ctx context.Context, key string, now time.Time) (ActiveSession, error) {
	var userID int64
	var expiresAt string
	if err := s.db.QueryRowContext(ctx, "SELECT user_id, expires_at FROM user_session WHERE id = ?", key).Scan(&userID, &expiresAt); err != nil {
		return ActiveSession{}, err
	}
	parsed, err := time.Parse(sessionTimeLayout, expiresAt)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339, expiresAt)
	}
	if err == nil && now.After(parsed) {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM user_session WHERE id = ?", key); err != nil && !errors.Is(err, context.Canceled) {
			slog.Warn("expired session cleanup failed", "user_id", userID, "error", err)
		}
		return ActiveSession{}, sql.ErrNoRows
	}
	user, loadErr := s.LoadByID(ctx, userID)
	if loadErr != nil {
		return ActiveSession{}, loadErr
	}
	session := ActiveSession{User: user}
	if err == nil && parsed.Before(now.Add(SessionIdleLifetime-sessionRenewInterval)) && s.renewals.begin(key, now) {
		session.RenewedUntil = s.renewSession(ctx, key, userID, now)
	}
	return session, nil
}

// renewSession extends the session under key to a full lifetime from now and
// returns the new expiry, or zero when nothing changed. It is best effort and
// rides on a request, so it never waits for the writer: while another write
// holds or waits for it, the renewal is skipped, and a later use tries again.
// Its statement has its own short deadline, so the request's context stays
// usable. The condition never shortens an expiry and cannot revive a deleted
// session.
func (s *Store) renewSession(ctx context.Context, key string, userID int64, now time.Time) time.Time {
	renewed := now.Add(SessionIdleLifetime).UTC()
	value := renewed.Format(sessionTimeLayout)
	renewCtx, cancel := context.WithTimeout(ctx, sessionRenewTimeout)
	defer cancel()
	result, err := s.db.TryExecContext(renewCtx, "UPDATE user_session SET expires_at = ? WHERE id = ? AND expires_at < ?", value, key, value)
	if err == nil {
		var changed int64
		if changed, err = result.RowsAffected(); err == nil && changed > 0 {
			return renewed
		}
	}
	switch {
	case err == nil:
	case errors.Is(err, sqlutil.ErrWriterBusy), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		slog.Debug("session renewal skipped", "user_id", userID, "error", err)
	default:
		slog.Warn("session renewal failed", "user_id", userID, "error", err)
	}
	return time.Time{}
}

// Authenticate returns sql.ErrNoRows for any rejected credential. An unknown,
// disabled, or passwordless username still performs one Argon2id derivation so
// response timing does not reveal which usernames exist. It returns
// ErrPasswordVerificationBusy when no derivation slot frees up in time.
func (s *Store) Authenticate(ctx context.Context, username string, password string, now time.Time) (Session, error) {
	var userID int64
	var passwordHash string
	err := s.db.QueryRowContext(ctx, `
		SELECT account.id, credential.password_hash
		FROM user_account AS account
		INNER JOIN user_password_credential AS credential ON credential.user_id = account.id
		WHERE account.username = ? AND account.enabled = 1
	`, username).Scan(&userID, &passwordHash)
	knownUser := err == nil
	if errors.Is(err, sql.ErrNoRows) {
		passwordHash, err = dummyPasswordHash()
	}
	if err != nil {
		return Session{}, err
	}
	waitCtx, cancel := context.WithTimeout(ctx, argon2idSlotWait)
	matched, err := verifyPasswordContext(waitCtx, password, passwordHash)
	cancel()
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return Session{}, ErrPasswordVerificationBusy
		}
		return Session{}, err
	}
	if !knownUser || !matched {
		return Session{}, sql.ErrNoRows
	}
	if passwordNeedsRehash(passwordHash) {
		s.upgradePasswordHash(ctx, userID, password, passwordHash)
	}
	return s.CreateSession(ctx, userID, now)
}

// CreateSession signs in an enabled account whose credential the caller has
// already established.
func (s *Store) CreateSession(ctx context.Context, userID int64, now time.Time) (Session, error) {
	user, err := s.LoadByID(ctx, userID)
	if err != nil {
		return Session{}, err
	}
	sessionID, err := newSessionID()
	if err != nil {
		return Session{}, err
	}
	expiresAt := now.Add(SessionIdleLifetime).UTC()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO user_session (id, user_id, expires_at) VALUES (?, ?, ?)", sessionKey(sessionID), userID, expiresAt.Format(sessionTimeLayout)); err != nil {
		return Session{}, err
	}
	return Session{ID: sessionID, ExpiresAt: expiresAt, User: user}, nil
}

// upgradePasswordHash rehashes a verified legacy hash with the current
// parameters. It is best effort: on failure the legacy hash stays valid and the
// upgrade is retried at the next sign-in. The compare-and-swap keeps a
// concurrent password change from being overwritten.
func (s *Store) upgradePasswordHash(ctx context.Context, userID int64, password string, legacyHash string) {
	waitCtx, cancel := context.WithTimeout(ctx, argon2idSlotWait)
	upgraded, err := hashPasswordContext(waitCtx, password)
	cancel()
	if err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE user_password_credential SET password_hash = ? WHERE user_id = ? AND password_hash = ?`, upgraded, userID, legacyHash)
	}
	if err != nil {
		slog.Warn("password hash upgrade failed", "user_id", userID, "error", err)
	}
}

func (s *Store) DeleteSession(ctx context.Context, sessionID string) error {
	return s.DeleteSessions(ctx, sessionID)
}

// DeleteSessions revokes every credential presented at logout atomically. A
// mixed bearer/cookie request must not report success after a partial revoke.
func (s *Store) DeleteSessions(ctx context.Context, sessionIDs ...string) error {
	keys := make(map[string]bool)
	for _, id := range sessionIDs {
		if id = strings.TrimSpace(id); id != "" {
			keys[sessionKey(id)] = true
		}
	}
	if len(keys) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for key := range keys {
		if _, err := tx.ExecContext(ctx, "DELETE FROM user_session WHERE id = ?", key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PermissionsForRole returns a role's fixed permission set. A contributor adds
// tracking remote works into the shared Library, fetching or caching remote
// files on the server, and following those runs in Workflows to the personal
// permissions every account has.
func PermissionsForRole(role string) []string {
	base := []string{"library:read", "playback:use", "favorites:write", "tags:write"}
	switch role {
	case "super_admin":
		return append(base, "library:write", "sources:write", "workflows:run", "metadata:sync", "downloads:manage", "remote:track", "remote:fetch", "users:manage", "system:admin")
	case "admin":
		return append(base, "library:write", "sources:write", "workflows:run", "metadata:sync", "downloads:manage", "remote:track", "remote:fetch", "users:manage")
	case "contributor":
		return append(base, "workflows:run", "remote:track", "remote:fetch")
	default:
		return base
	}
}

func DemoPermissions() []string {
	return []string{"library:read", "playback:use"}
}

func newSessionID() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

// SessionKey returns the user_session.id stored for a bearer token.
func SessionKey(token string) string {
	return sessionKey(token)
}

// sessionKey is the user_session.id stored for a bearer token. The token
// carries 256 random bits, so an unsalted SHA-256 is enough to keep a leaked
// database or backup from being replayed as a session.
func sessionKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
