package storage

import (
	"context"
	"errors"
	"testing"
)

func TestWithBusyRetryRepeatsOnlyARefusedOperation(t *testing.T) {
	t.Parallel()
	failed := errors.New("write failed")
	for _, test := range []struct {
		name     string
		results  []error
		want     error
		attempts int
	}{
		{"busy, then done", []error{codedError(5), codedError(5), nil}, nil, 3},
		{"another error", []error{failed, nil}, failed, 1},
	} {
		attempts := 0
		err := WithBusyRetry(context.Background(), func() error {
			attempts++
			return test.results[attempts-1]
		})
		if !errors.Is(err, test.want) || attempts != test.attempts {
			t.Errorf("%s: error = %v after %d attempts, want %v after %d", test.name, err, attempts, test.want, test.attempts)
		}
	}
}
