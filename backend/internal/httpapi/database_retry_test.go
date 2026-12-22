package httpapi

import (
	"context"
	"errors"
	"testing"
)

// sqliteCodeError stands in for a driver error, which carries its SQLite
// result code.
type sqliteCodeError struct {
	code    int
	message string
}

func (err sqliteCodeError) Error() string { return err.message }

func (err sqliteCodeError) Code() int { return err.code }

func TestWithDatabaseBusyRetryRetriesBusyErrors(t *testing.T) {
	t.Parallel()
	attempts := 0
	err := withDatabaseBusyRetry(context.Background(), func() error {
		attempts++
		if attempts < 3 {
			return sqliteCodeError{code: 5, message: "database is busy"}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestWithDatabaseBusyRetryDoesNotRetryOtherErrors(t *testing.T) {
	t.Parallel()
	attempts := 0
	want := errors.New("write failed")
	err := withDatabaseBusyRetry(context.Background(), func() error {
		attempts++
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}
