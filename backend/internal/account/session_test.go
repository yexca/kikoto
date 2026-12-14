package account

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// A copied database or backup must not contain a usable bearer token.
func TestSessionStoresOnlyTokenDigest(t *testing.T) {
	store := openAccountTestStore(t)
	ctx := context.Background()
	session, err := store.Authenticate(ctx, "root", "synthetic-root-password", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	var storedID string
	if err := store.db.QueryRow("SELECT id FROM user_session WHERE user_id = ?", session.User.ID).Scan(&storedID); err != nil {
		t.Fatal(err)
	}
	if storedID == session.ID || storedID != sessionKey(session.ID) {
		t.Fatalf("stored session id = %q, want the digest of the issued token", storedID)
	}
	if _, err := store.UseSession(ctx, storedID, time.Now()); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stored digest as bearer error = %v, want sql.ErrNoRows", err)
	}
	if active, err := store.UseSession(ctx, session.ID, time.Now()); err != nil || active.User.ID != session.User.ID {
		t.Fatalf("issued token = %#v, %v, want the signed-in user", active, err)
	}

	if err := store.DeleteSession(ctx, session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UseSession(ctx, session.ID, time.Now()); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("session after sign-out error = %v, want sql.ErrNoRows", err)
	}
}

// A session in use never expires, one left unused for its idle lifetime does,
// and use writes the expiry at most once a day.
func TestSessionUseExtendsItsIdleLifetime(t *testing.T) {
	store := openAccountTestStore(t)
	ctx := context.Background()
	signedIn := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	session, err := store.Authenticate(ctx, "root", "synthetic-root-password", signedIn)
	if err != nil {
		t.Fatal(err)
	}
	storedExpiry := func() string {
		t.Helper()
		var expiresAt string
		if err := store.db.QueryRow("SELECT expires_at FROM user_session WHERE id = ?", sessionKey(session.ID)).Scan(&expiresAt); err != nil {
			t.Fatal(err)
		}
		return expiresAt
	}

	active, err := store.UseSession(ctx, session.ID, signedIn.Add(12*time.Hour))
	if err != nil || !active.RenewedUntil.IsZero() || storedExpiry() != "2026-01-31 12:00:00" {
		t.Fatalf("use within a day = %#v, %v, expiry %s; want no renewal", active, err, storedExpiry())
	}

	usedLater := signedIn.Add(25 * 24 * time.Hour)
	active, err = store.UseSession(ctx, session.ID, usedLater)
	if err != nil || !active.RenewedUntil.Equal(usedLater.Add(SessionIdleLifetime)) || storedExpiry() != "2026-02-25 12:00:00" {
		t.Fatalf("use after 25 days = %#v, %v, expiry %s; want 30 days from that use", active, err, storedExpiry())
	}
	if _, err := store.UseSession(ctx, session.ID, signedIn.Add(40*24*time.Hour)); err != nil {
		t.Fatalf("use past the first expiry error = %v, want the renewed session", err)
	}

	idle := signedIn.Add(40*24*time.Hour + SessionIdleLifetime + time.Second)
	if _, err := store.UseSession(ctx, session.ID, idle); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("use after a full idle lifetime error = %v, want sql.ErrNoRows", err)
	}
}

// Enabling a disabled account again must not revive a token issued before it
// was disabled.
func TestDisablingAnAccountRevokesItsSessions(t *testing.T) {
	store := openAccountTestStore(t)
	ctx := context.Background()
	user, err := store.CreateManagedUser(ctx, CreateUserInput{
		Username: "synthetic-user", DisplayName: "Example User", Role: "user",
		Password: "synthetic-user-password", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.Authenticate(ctx, "synthetic-user", "synthetic-user-password", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		if _, err := store.UpdateManagedUser(ctx, UpdateUserInput{
			ID: user.ID, DisplayName: user.DisplayName, Role: user.Role, Enabled: enabled,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.UseSession(ctx, session.ID, time.Now()); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("session after disable and enable error = %v, want sql.ErrNoRows", err)
	}
	var sessions int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM user_session WHERE user_id = ?", user.ID).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 {
		t.Fatalf("stored sessions = %d, want none", sessions)
	}
}
