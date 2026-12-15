package httpapi

import "time"

// testHangTimeout bounds a wait whose only job is to turn a hang into a
// failure. Tests of this package run in parallel, and under the race detector
// on a shared runner a step takes many times its serial duration, so the bound
// is generous. A test whose subject is how soon something happens states its
// own bound and stays serial.
const testHangTimeout = 30 * time.Second
