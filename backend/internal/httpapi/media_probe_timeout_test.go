package httpapi

// The playback decisions that media tests check depend on FFprobe finishing
// within realtimeProbeTimeout; a probe that misses it makes a handler fall back
// to a direct file, a transcode, or a 503 response. Parallel tests, and the race
// slices of other packages, share the CPUs, so a probe of a small fixture can
// take longer than the production bound. No test checks that bound, so the
// tests give every probe testHangTimeout instead. It is set before any test
// runs and never changes afterwards.
func init() {
	realtimeProbeTimeout = testHangTimeout
}
