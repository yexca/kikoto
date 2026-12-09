package filesource

import (
	"net/url"
	"testing"
)

// A root path pasted from a browser's address bar is percent-encoded; the
// OpenList API lists plain folder names, so the stored root is decoded.
func TestNormalizeRootPathDecodesAddressBarPaths(t *testing.T) {
	for _, test := range []struct{ name, value, want string }{
		{"encoded", "/Media/" + url.PathEscape("サンプル。"), "/Media/サンプル。"},
		{"encoded space", "Media%20Library/ASMR/", "/Media Library/ASMR"},
		{"plain", "Media/ASMR/", "/Media/ASMR"},
		{"bare percent", "/Media/100%", "/Media/100%"},
		{"not a byte escape", "/Media/50%OFF", "/Media/50%OFF"},
		{"invalid utf-8", "/Media/%FF", "/Media/%FF"},
		{"empty", "", "/"},
	} {
		if got := NormalizeRootPath(test.value); got != test.want {
			t.Errorf("%s: NormalizeRootPath(%q) = %q, want %q", test.name, test.value, got, test.want)
		}
	}
}
