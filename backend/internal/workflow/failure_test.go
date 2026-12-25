package workflow

import "testing"

// A run of many items has a reason only when every failure is known to share
// it.
func TestFailureTallyNamesOnlyASharedReason(t *testing.T) {
	tally := func(codes ...FailureCode) FailureTally {
		var result FailureTally
		for _, code := range codes {
			result.Add(code)
		}
		return result
	}
	merged := tally(FailureDiskFull)
	merged.Merge(FailureTally{})
	merged.Merge(tally(FailureSourceError))
	stopped := tally(FailureSourceNotFound, "")
	stopped.Stop(FailureSourceRateLimited)
	for name, test := range map[string]struct {
		tally    FailureTally
		failures int
		want     FailureCode
	}{
		"one reason":                      {tally(FailureSourceError, FailureSourceError), 2, FailureSourceError},
		"two reasons":                     {tally(FailureSourceError, FailureDiskFull), 2, ""},
		"two reasons merged":              {merged, 2, ""},
		"an unknown reason":               {tally(FailureSourceError, ""), 2, ""},
		"failures before a resumed run":   {tally(FailureSourceError), 2, ""},
		"no failure":                      {tally(), 0, ""},
		"the error that stopped the rest": {stopped, 3, FailureSourceRateLimited},
	} {
		if got := test.tally.Code(test.failures); got != test.want {
			t.Errorf("%s = %q, want %q", name, got, test.want)
		}
	}
}
