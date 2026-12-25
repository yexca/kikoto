package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

const sessionCookieName = "kikoto_session"
const mobileAuthHeader = "X-Kikoto-Mobile"

type contextKey string

const currentUserKey contextKey = "currentUser"

type currentUser = account.User

func (s *Server) BootstrapDemo(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return s.accountStore.BootstrapDemo(ctx)
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Logout only needs the presented credentials. Even an unavailable
		// session lookup must reach client cleanup and explicit revoke failure.
		if r.Method == http.MethodPost && r.URL.Path == "/api/auth/logout" {
			next.ServeHTTP(w, r.WithContext(withMetadataLanguageMemo(r.Context())))
			return
		}
		resolved, err := s.currentUserFromRequest(r.Context(), r)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				next.ServeHTTP(w, r.WithContext(withMetadataLanguageMemo(r.Context())))
				return
			}
			writeError(w, err)
			return
		}
		// A browser drops the cookie at its own expiry, so a renewed cookie
		// session is sent again with the new one. A bearer client keeps its token.
		if !resolved.cookieRenewedUntil.IsZero() {
			s.writeSessionCookie(r, w, resolved.cookie, resolved.cookieRenewedUntil)
		}
		ctx := context.WithValue(r.Context(), currentUserKey, resolved.user)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			ctx = workflow.WithRequester(ctx, resolved.user.ID)
		}
		if resolved.ticket != "" {
			ctx = withMediaTicket(ctx, resolved.ticket)
		}
		if s.cfg.IsDemo() {
			w.Header().Add("Vary", demoMetadataLanguagesHeader)
			ctx = withDemoMetadataLanguages(ctx, r)
		}
		next.ServeHTTP(w, r.WithContext(withMetadataLanguageMemo(ctx)))
	})
}

// resolvedRequest is the user a request authenticates as. ticket is the media
// ticket that authenticated it, if any; cookieRenewedUntil is the new expiry
// of the session cookie it presented when this request extended that session.
type resolvedRequest struct {
	user               currentUser
	ticket             string
	cookie             string
	cookieRenewedUntil time.Time
}

// currentUserFromRequest resolves the request's user. Every session use
// extends the session (account.SessionIdleLifetime). A ticket counts only on a
// request with neither a bearer token nor a session cookie.
func (s *Server) currentUserFromRequest(ctx context.Context, r *http.Request) (resolvedRequest, error) {
	if s.cfg.IsDemo() {
		user, err := s.accountStore.LoadByUsername(ctx, account.DemoUsername)
		if err != nil {
			return resolvedRequest{}, err
		}
		user.Permissions = account.DemoPermissions()
		user.DemoMode = true
		return resolvedRequest{user: s.withPasswordManagement(user)}, nil
	}
	if s.cfg.IsDevelopment() {
		user, err := s.accountStore.LoadByUsername(ctx, s.cfg.DevelopmentUsername())
		if err != nil {
			return resolvedRequest{}, err
		}
		user.DevMode = true
		return resolvedRequest{user: s.withPasswordManagement(user)}, nil
	}
	if sessionID := bearerSessionID(r); sessionID != "" {
		session, err := s.accountStore.UseSession(ctx, sessionID, time.Now())
		return resolvedRequest{user: s.withPasswordManagement(session.User)}, err
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		session, err := s.accountStore.UseSession(ctx, cookie.Value, time.Now())
		return resolvedRequest{
			user:               s.withPasswordManagement(session.User),
			cookie:             cookie.Value,
			cookieRenewedUntil: session.RenewedUntil,
		}, err
	}
	if ticket := presentedMediaTicket(r); ticket != "" {
		now := time.Now()
		if key, ok := s.mediaTickets.sessionKey(ticket, now); ok {
			session, err := s.accountStore.UseSessionKey(ctx, key, now)
			return resolvedRequest{user: s.withPasswordManagement(session.User), ticket: ticket}, err
		}
	}
	return resolvedRequest{}, sql.ErrNoRows
}

func (s *Server) withPasswordManagement(user currentUser) currentUser {
	user.PasswordManagedBy = s.credentialManager(user.Username)
	return user
}

func (s *Server) credentialManager(username string) string {
	if s.isEnvironmentManagedUsername(username) {
		return "environment"
	}
	return "account"
}

// isEnvironmentManagedUsername reports whether username is the root account of
// environment mode, configured through KIKOTO_ROOT_USERNAME and
// KIKOTO_ROOT_PASSWORD. Setup mode has no environment-managed account.
func (s *Server) isEnvironmentManagedUsername(username string) bool {
	managed := s.cfg.EnvironmentManagedUsername()
	return managed != "" && username == managed
}

func bearerSessionID(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return ""
	}
	scheme, value, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(value)
}

func currentSessionID(r *http.Request) string {
	if sessionID := bearerSessionID(r); sessionID != "" {
		return sessionID
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

func isMobileAuthRequest(r *http.Request) bool {
	return r.Header.Get(mobileAuthHeader) == "1"
}

func userFromContext(ctx context.Context) (currentUser, bool) {
	user, ok := ctx.Value(currentUserKey).(currentUser)
	return user, ok
}

func optionalUserID(ctx context.Context) int64 {
	user, ok := userFromContext(ctx)
	if !ok {
		return 0
	}
	return user.ID
}

func (s *Server) requirePermission(w http.ResponseWriter, r *http.Request, permission string) (currentUser, bool) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "authentication_required", "login required", false)
		return currentUser{}, false
	}
	if s.cfg.IsDemo() && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions) {
		return user, true
	}
	for _, item := range user.Permissions {
		if item == permission || item == "system:admin" {
			return user, true
		}
	}
	writeAPIError(w, http.StatusForbidden, "permission_denied", "permission denied", false)
	return currentUser{}, false
}

// requirePermissions checks every permission in order and writes the first
// refusal, so an action that does several things needs each capability.
func (s *Server) requirePermissions(w http.ResponseWriter, r *http.Request, permissions ...string) (currentUser, bool) {
	var user currentUser
	for _, permission := range permissions {
		var ok bool
		if user, ok = s.requirePermission(w, r, permission); !ok {
			return currentUser{}, false
		}
	}
	return user, true
}

func hashPassword(password string) (string, error) {
	return account.HashPassword(password)
}

func verifyPassword(password string, encoded string) bool {
	return account.VerifyPassword(password, encoded)
}

func parseLoginRequest(r *http.Request) (string, string, error) {
	var payload struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		return "", "", err
	}
	username := strings.TrimSpace(payload.Username)
	if username == "" || payload.Password == "" {
		return "", "", errors.New("username and password are required")
	}
	return username, payload.Password, nil
}

func (s *Server) updateCurrentUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "authentication_required", "login required", false)
		return
	}
	var payload struct {
		DisplayName     *string `json:"displayName"`
		UILocale        *string `json:"uiLocale"`
		CurrentPassword string  `json:"currentPassword"`
		NewPassword     string  `json:"newPassword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	displayName := actor.DisplayName
	if payload.DisplayName != nil {
		displayName = strings.TrimSpace(*payload.DisplayName)
		if displayName == "" {
			displayName = actor.Username
		}
	}
	if payload.NewPassword == "" && payload.CurrentPassword != "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "new password is required", false)
		return
	}
	if payload.NewPassword != "" {
		if actor.PasswordManagedBy == "environment" {
			writeAPIError(w, http.StatusForbidden, "permission_denied", "root password is managed by KIKOTO_ROOT_PASSWORD", false)
			return
		}
		if payload.CurrentPassword == "" {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "current password is required", false)
			return
		}
		if err := account.ValidateNewPassword(payload.NewPassword); err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
			return
		}
	}
	updated, err := s.accountStore.UpdateOwnAccount(r.Context(), account.UpdateOwnAccountInput{
		ID: actor.ID, DisplayName: displayName, UILocale: payload.UILocale, CurrentPassword: payload.CurrentPassword,
		NewPassword: payload.NewPassword, CurrentSessionID: currentSessionID(r),
	})
	if errors.Is(err, account.ErrInvalidUILocale) {
		writeAPIError(w, http.StatusBadRequest, "invalid_ui_locale", "invalid interface language", false)
		return
	}
	if errors.Is(err, account.ErrInvalidCurrentPassword) || errors.Is(err, account.ErrPasswordUnchanged) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	updated.DevMode = actor.DevMode
	updated.DemoMode = actor.DemoMode
	updated = s.withPasswordManagement(updated)
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": updated})
}

func (s *Server) getCurrentUser(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		response := map[string]any{"authenticated": false}
		if s.initialSetupRequired(r.Context()) {
			response["setupRequired"] = true
		}
		writeJSON(w, http.StatusOK, response)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": user})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	username, password, err := parseLoginRequest(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}

	attempt, retryAfter, allowed := s.loginThrottle.Begin(loginThrottleKeys(s.loginClientKey(r), username))
	if !allowed {
		writeLoginRateLimited(w, retryAfter)
		return
	}
	accountKey := loginAccountKey(username)
	// Attempts on one username take turns, each waiting out the delay its
	// failures earned, so the delay limits how fast a username can be
	// guessed from any number of clients. Nothing locks the username.
	release, err := s.loginDelay.Acquire(r.Context(), accountKey)
	if err != nil {
		attempt.Cancel()
		return
	}
	defer release()
	if delay := s.loginDelay.Delay(accountKey); delay > 0 {
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-r.Context().Done():
			timer.Stop()
			attempt.Cancel()
			return
		}
	}
	session, err := s.accountStore.Authenticate(r.Context(), username, password, time.Now())
	if errors.Is(err, sql.ErrNoRows) {
		attempt.Fail()
		s.loginDelay.Fail(accountKey)
		writeAPIError(w, http.StatusUnauthorized, "authentication_required", "invalid username or password", false)
		return
	}
	if err != nil {
		attempt.Cancel()
		if errors.Is(err, account.ErrPasswordVerificationBusy) {
			writeLoginBusy(w)
			return
		}
		writeError(w, err)
		return
	}
	attempt.Succeed()
	s.loginDelay.Succeed(accountKey)

	s.writeSessionCookie(r, w, session.ID, session.ExpiresAt)
	payload := map[string]any{"authenticated": true, "user": s.withPasswordManagement(session.User)}
	if isMobileAuthRequest(r) {
		payload["sessionToken"] = session.ID
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	sessionIDs := []string{bearerSessionID(r)}
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		sessionIDs = append(sessionIDs, cookie.Value)
	}
	err := s.accountStore.DeleteSessions(r.Context(), sessionIDs...)
	s.setSessionCookie(r, w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	if err != nil {
		logRequestFailure(w, slog.LevelError, "logout session revocation failed", http.StatusServiceUnavailable, err)
		writeAPIError(w, http.StatusServiceUnavailable, "session_revocation_failed", "local sign-out completed, but session revocation failed", true)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// writeSessionCookie sends the session cookie for token, expiring with its session.
func (s *Server) writeSessionCookie(r *http.Request, w http.ResponseWriter, token string, expiresAt time.Time) {
	s.setSessionCookie(r, w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) setSessionCookie(r *http.Request, w http.ResponseWriter, cookie *http.Cookie) {
	cookie.Secure = s.cfg.SessionCookieSecure || r.TLS != nil
	http.SetCookie(w, cookie)
}
