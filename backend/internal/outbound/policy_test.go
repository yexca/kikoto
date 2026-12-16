package outbound

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/testfixture"
)

type resolverFunc func(ctx context.Context, host string) ([]net.IPAddr, error)

func (resolve resolverFunc) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return resolve(ctx, host)
}

func TestParseHTTPURLRejectsUnsafeValues(t *testing.T) {
	tests := []string{
		"",
		"/relative/path",
		"file:///tmp/example",
		"ftp://example.invalid/file",
		"https://synthetic-user:synthetic-password@example.invalid/file",
		"https://example.invalid/file#fragment",
		"https://example.invalid:70000/file",
	}
	for _, value := range tests {
		t.Run(value, func(t *testing.T) {
			if _, err := ParseHTTPURL(value); err == nil {
				t.Fatalf("ParseHTTPURL(%q) unexpectedly succeeded", value)
			}
		})
	}
}

func TestPolicyUsesCanonicalExactOrigins(t *testing.T) {
	policy, err := NewPolicy([]Destination{{URL: "HTTPS://source.test"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	allowed, _ := url.Parse("https://SOURCE.test:443/path")
	if err := policy.ValidateURL(allowed); err != nil {
		t.Fatalf("canonical default-port origin was rejected: %v", err)
	}
	if origin, err := CanonicalOrigin(allowed); err != nil || origin != "https://source.test:443" {
		t.Fatalf("canonical origin = %q, error = %v", origin, err)
	}
	for _, value := range []string{
		"http://source.test:443/path",
		"https://source.test:444/path",
		"https://other.test/path",
	} {
		candidate, _ := url.Parse(value)
		if err := policy.ValidateURL(candidate); err == nil {
			t.Fatalf("non-matching origin %q was accepted", value)
		} else if !errors.Is(err, ErrPolicyViolation) {
			t.Fatalf("origin error = %v, want policy violation", err)
		}
	}
}

func TestPolicyAllowsPublicOriginsInCompatibilityMode(t *testing.T) {
	policy, err := NewPolicy([]Destination{{URL: "https://api.source.test", AllowPrivate: true}}, Options{
		AllowPublicOrigins: true,
		Resolver: resolverFunc(func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	mediaURL, _ := url.Parse("https://media.storage.test/files/RJ00000000/track.mp3?token=synthetic")
	if err := policy.ValidateURL(mediaURL); err != nil {
		t.Fatalf("public compatibility origin was rejected before address validation: %v", err)
	}
	if _, err := policy.dial(context.Background(), "tcp", "media.storage.test:443"); err == nil || !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("compatibility destination resolving privately returned %v, want policy violation", err)
	}
}

func TestPolicyMatchesExactAndWildcardPublicHosts(t *testing.T) {
	policy, err := NewPolicy([]Destination{{URL: "https://api.source.test", AllowPrivate: true}}, Options{
		AllowedHostPatterns: []string{"CDN.STORAGE.TEST.", "*.media.storage.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{
		"https://cdn.storage.test/file",
		"http://a.media.storage.test:8080/file",
		"https://nested.a.media.storage.test/file",
	} {
		candidate, _ := url.Parse(value)
		if err := policy.ValidateURL(candidate); err != nil {
			t.Fatalf("allowed host %q was rejected: %v", value, err)
		}
	}
	for _, value := range []string{
		"https://media.storage.test/file",
		"https://notmedia.storage.test/file",
	} {
		candidate, _ := url.Parse(value)
		err := policy.ValidateURL(candidate)
		var originErr OriginNotAllowedError
		if !errors.As(err, &originErr) {
			t.Fatalf("blocked host %q error = %v, want OriginNotAllowedError", value, err)
		}
		if strings.Contains(originErr.Error(), "/file") {
			t.Fatalf("origin error exposed a URL path: %q", originErr.Error())
		}
	}
}

func TestNormalizeHostPatternRejectsURLsAndInvalidWildcards(t *testing.T) {
	for _, value := range []string{
		"https://cdn.example.invalid",
		"cdn.example.invalid:443",
		"cdn.example.invalid/path",
		"media.*.example.invalid",
		"*",
		"*.127.0.0.1",
	} {
		if _, err := NormalizeHostPattern(value); err == nil {
			t.Fatalf("NormalizeHostPattern(%q) unexpectedly succeeded", value)
		}
	}
	if value, err := NormalizeHostPattern(" *.Media.Example.Invalid. "); err != nil || value != "*.media.example.invalid" {
		t.Fatalf("normalized wildcard = %q, error = %v", value, err)
	}
}

func TestPublicPolicyRejectsPrivateAndReservedAddresses(t *testing.T) {
	addresses := []string{
		"127.0.0.1",
		"10.0.0.1",
		"169.254.1.1",
		"100.64.0.1",
		testfixture.DocumentationIPv4().String(),
		"198.18.0.1",
		"203.0.113.1",
		"::1",
		"fc00::1",
		"fe80::1",
		"2001:db8::1",
		"::ffff:127.0.0.1",
		"64:ff9b::7f00:1",
		"64:ff9b::a00:1",
		"64:ff9b::a9fe:a9fe",
		"64:ff9b:1::5db8:d822",
		"::7f00:1",
		"::ffff:0:7f00:1",
	}
	for _, value := range addresses {
		t.Run(value, func(t *testing.T) {
			if err := validateAddress(netip.MustParseAddr(value), false); err == nil {
				t.Fatalf("public policy unexpectedly accepted %s", value)
			}
		})
	}
}

func TestNAT64AddressIsJudgedByEmbeddedIPv4(t *testing.T) {
	if err := validateAddress(netip.MustParseAddr("64:ff9b::5db8:d822"), false); err != nil {
		t.Fatalf("public IPv4 behind DNS64 was rejected: %v", err)
	}
	if err := validateAddress(netip.MustParseAddr("64:ff9b::a00:1"), true); err != nil {
		t.Fatalf("configured private origin behind DNS64 was rejected: %v", err)
	}
	if err := validateAddress(netip.MustParseAddr("64:ff9b::f000:1"), true); err == nil {
		t.Fatal("unusable IPv4 behind DNS64 was accepted for a private origin")
	}
}

func TestPolicyRejectsCompleteDNSAnswerWhenAnyAddressIsUnusable(t *testing.T) {
	allowedAddress := testfixture.DocumentationIPv4()
	// The configured-origin exception permits the documentation address, so
	// this verifies that a later rejected answer prevents dialing the first one.
	if err := validateAddress(netip.MustParseAddr(allowedAddress.String()), true); err != nil {
		t.Fatalf("first DNS answer must be allowed for the configured origin: %v", err)
	}
	var dialed atomic.Bool
	policy, err := NewPolicy([]Destination{{URL: "https://source.test", AllowPrivate: true}}, Options{
		Resolver: resolverFunc(func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{
				{IP: allowedAddress},
				{IP: net.IPv4zero},
			}, nil
		}),
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			dialed.Store(true)
			return nil, errors.New("unexpected dial")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.dial(context.Background(), "tcp", "source.test:443"); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("mixed usable/unusable DNS answer returned %v, want a policy violation", err)
	}
	if dialed.Load() {
		t.Fatal("dialer was called before the complete DNS answer was validated")
	}
}

func TestConfiguredPrivateOriginIsAllowed(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer remote.Close()

	policy, err := NewPolicy([]Destination{{URL: remote.URL, AllowPrivate: true}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	response, err := policy.Client(nil, time.Second).Get(remote.URL)
	if err != nil {
		t.Fatalf("configured private origin: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
}

func TestTransportRejectsMismatchedHostOverride(t *testing.T) {
	var reached atomic.Bool
	remote := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached.Store(true)
	}))
	defer remote.Close()
	policy, err := NewPolicy([]Destination{{URL: remote.URL, AllowPrivate: true}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodGet, remote.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "other.test"
	if _, err := policy.Client(nil, time.Second).Do(request); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("Host override error = %v, want policy violation", err)
	}
	if reached.Load() {
		t.Fatal("request with a mismatched Host reached the configured endpoint")
	}
}

func TestRedirectRejectsOriginOutsideAllowlist(t *testing.T) {
	var escaped atomic.Bool
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		escaped.Store(true)
	}))
	defer destination.Close()
	middle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, destination.URL+"/escaped", http.StatusFound)
	}))
	defer middle.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, middle.URL+"/middle", http.StatusFound)
	}))
	defer origin.Close()

	policy, err := NewPolicy([]Destination{
		{URL: origin.URL, AllowPrivate: true},
		{URL: middle.URL, AllowPrivate: true},
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Client(nil, time.Second).Get(origin.URL); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("redirect outside the allowlist returned %v, want a policy violation", err)
	}
	if escaped.Load() {
		t.Fatal("request reached the redirect destination")
	}
}

func TestAllowedCrossOriginRedirectStripsCredentials(t *testing.T) {
	received := make(chan http.Header, 1)
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		received <- request.Header.Clone()
		_, _ = io.WriteString(w, "ok")
	}))
	defer destination.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, destination.URL+"/next", http.StatusFound)
	}))
	defer origin.Close()

	policy, err := NewPolicy([]Destination{
		{URL: origin.URL, AllowPrivate: true},
		{URL: destination.URL, AllowPrivate: true},
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodGet, origin.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer synthetic-token")
	request.Header.Set("Cookie", "session=synthetic")
	request.Header.Set("Proxy-Authorization", "Basic synthetic")
	response, err := policy.Client(nil, time.Second).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()

	headers := <-received
	for _, name := range []string{"Authorization", "Cookie", "Proxy-Authorization"} {
		if value := headers.Get(name); value != "" {
			t.Fatalf("%s leaked across origins: %q", name, value)
		}
	}
}

func TestRedirectRevalidatesEmbeddedCredentials(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		location := &url.URL{
			Scheme: "http",
			Host:   request.Host,
			Path:   "/next",
			User:   url.UserPassword("synthetic-user", "synthetic-password"),
		}
		http.Redirect(w, request, location.String(), http.StatusFound)
	}))
	defer origin.Close()

	policy, err := NewPolicy([]Destination{{URL: origin.URL, AllowPrivate: true}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Client(nil, time.Second).Get(origin.URL); err == nil || !strings.Contains(err.Error(), "credentials") {
		t.Fatalf("redirect error = %v, want embedded-credentials rejection", err)
	}
}

func TestTransportPinsDialToValidatedDNSAnswer(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if !strings.HasPrefix(request.Host, "source.test:") {
			t.Errorf("Host = %q, want source.test with the configured port", request.Host)
		}
		_, _ = io.WriteString(w, "pinned")
	}))
	defer remote.Close()
	parsed, err := url.Parse(remote.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}

	var lookups atomic.Int32
	policy, err := NewPolicy([]Destination{{URL: "http://source.test:" + port, AllowPrivate: true}}, Options{
		Resolver: resolverFunc(func(_ context.Context, host string) ([]net.IPAddr, error) {
			if host != "source.test" {
				return nil, fmt.Errorf("resolved unexpected host %q", host)
			}
			if lookups.Add(1) == 1 {
				return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
			}
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.2")}}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	target := "http://source.test:" + port + "/media"
	response, err := policy.Client(nil, time.Second).Get(target)
	if err != nil {
		t.Fatalf("pinned request: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "pinned" {
		t.Fatalf("body = %q", body)
	}
	if got := lookups.Load(); got != 1 {
		t.Fatalf("DNS lookups = %d, want exactly one", got)
	}
}

func TestTransportBoundsResponseBodyReadIdleTime(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-request.Context().Done()
	}))
	defer remote.Close()

	policy, err := NewPolicy([]Destination{{URL: remote.URL, AllowPrivate: true}}, Options{
		ResponseReadTimeout: 25 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := policy.Client(nil, time.Second).Get(remote.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	started := time.Now()
	_, err = response.Body.Read(make([]byte, 1))
	if !errors.Is(err, ErrResponseReadTimeout) {
		t.Fatalf("read error = %v, want response read timeout", err)
	}
	if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
		t.Fatalf("read idle timeout took %s", elapsed)
	}
}

func TestParseProxyURLAcceptsOnlyExplicitProxyEndpoints(t *testing.T) {
	for value, want := range map[string]string{
		"http://192.0.2.10:8080":          "http://192.0.2.10:8080",
		"HTTPS://Proxy.Example.test:443/": "https://proxy.example.test:443",
		"socks5://127.0.0.1:1080":         "socks5://127.0.0.1:1080",
		"socks5h://[::1]:1080":            "socks5h://[::1]:1080",
	} {
		parsed, err := ParseProxyURL(value)
		if err != nil {
			t.Fatalf("ParseProxyURL(%q) error = %v", value, err)
		}
		if parsed.String() != want {
			t.Fatalf("ParseProxyURL(%q) = %q, want %q", value, parsed.String(), want)
		}
	}
	for _, value := range []string{
		"",
		"192.0.2.10:8080",
		"ftp://192.0.2.10:21",
		"http://192.0.2.10",
		"http://synthetic-user:synthetic-password@192.0.2.10:8080",
		"http://192.0.2.10:8080/path",
		"http://192.0.2.10:8080?query=1",
		"http://192.0.2.10:8080#fragment",
		"http://192.0.2.10:70000",
	} {
		if _, err := ParseProxyURL(value); err == nil {
			t.Fatalf("ParseProxyURL(%q) unexpectedly succeeded", value)
		} else if !errors.Is(err, ErrPolicyViolation) {
			t.Fatalf("ParseProxyURL(%q) error = %v, want policy violation", value, err)
		}
	}
}

func TestProxyTransportRoutesThroughConfiguredPrivateProxy(t *testing.T) {
	var proxiedHost atomic.Value
	proxy := newRespondingProxy(t, net.JoinHostPort(testfixture.DocumentationIPv4().String(), "80"), nil, http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		proxiedHost.Store(request.Host)
		_, _ = io.WriteString(w, "proxied")
	}))
	defer proxy.Close()
	proxyURL, err := ParseProxyURL(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewPolicy([]Destination{{URL: "http://metadata.test", AllowPrivate: true}}, Options{
		Proxy: proxyURL,
		Resolver: resolverFunc(func(_ context.Context, host string) ([]net.IPAddr, error) {
			if host != "metadata.test" {
				return nil, fmt.Errorf("unexpected destination %q", host)
			}
			return []net.IPAddr{{IP: testfixture.DocumentationIPv4()}}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := policy.Client(nil, 5*time.Second).Get("http://metadata.test/work")
	if err != nil {
		t.Fatalf("proxied request failed: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if string(body) != "proxied" || proxiedHost.Load() != "metadata.test" {
		t.Fatalf("proxy saw host %v and returned %q", proxiedHost.Load(), body)
	}
	if _, err := policy.Client(nil, 5*time.Second).Get("http://other.test/work"); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("destination outside the allowlist error = %v, want policy violation", err)
	}
}

func TestProxyTransportRevalidatesRedirects(t *testing.T) {
	proxy := newRespondingProxy(t, net.JoinHostPort(testfixture.DocumentationIPv4().String(), "80"), nil, http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, "http://other.test/work", http.StatusFound)
	}))
	defer proxy.Close()
	proxyURL, err := ParseProxyURL(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewPolicy([]Destination{{URL: "http://metadata.test", AllowPrivate: true}}, Options{Proxy: proxyURL, Resolver: documentationTestResolver()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Client(nil, 5*time.Second).Get("http://metadata.test/work"); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("redirect through proxy error = %v, want policy violation", err)
	}
}

func TestProxyPolicyRejectsDirectDials(t *testing.T) {
	proxyURL, err := ParseProxyURL("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewPolicy([]Destination{{URL: "http://metadata.test", AllowPrivate: true}}, Options{Proxy: proxyURL, Resolver: documentationTestResolver()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.dial(context.Background(), "tcp", "metadata.test:80"); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("direct dial with a proxy configured error = %v, want policy violation", err)
	}
}

func TestProxyTransportAuthenticatesToProxy(t *testing.T) {
	var authorization atomic.Value
	proxy := newRespondingProxy(t, net.JoinHostPort(testfixture.DocumentationIPv4().String(), "80"), func(request *http.Request) {
		authorization.Store(request.Header.Get("Proxy-Authorization"))
	}, http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Proxy-Authorization") != "" {
			t.Error("proxy credentials reached the destination")
		}
		_, _ = io.WriteString(w, "proxied")
	}))
	defer proxy.Close()
	proxyURL, err := ParseProxyURL(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxyURL.User = url.UserPassword("synthetic-user", "synthetic-password")
	policy, err := NewPolicy([]Destination{{URL: "http://metadata.test", AllowPrivate: true}}, Options{Proxy: proxyURL, Resolver: documentationTestResolver()})
	if err != nil {
		t.Fatal(err)
	}
	response, err := policy.Client(nil, 5*time.Second).Get("http://metadata.test/work")
	if err != nil {
		t.Fatalf("authenticated proxied request failed: %v", err)
	}
	_ = response.Body.Close()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("synthetic-user:synthetic-password"))
	if authorization.Load() != want {
		t.Fatalf("proxy saw Proxy-Authorization %v", authorization.Load())
	}

	invalid := &url.URL{Scheme: "http", Host: "192.0.2.10:8080", Path: "/path", User: url.User("synthetic-user")}
	if _, err := NewPolicy([]Destination{{URL: "http://metadata.test"}}, Options{Proxy: invalid}); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("credentialed proxy with a path error = %v, want policy violation", err)
	}
}
