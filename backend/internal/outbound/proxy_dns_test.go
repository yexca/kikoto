package outbound

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func countingFailingResolver(lookups *atomic.Int32) Resolver {
	return resolverFunc(func(context.Context, string) ([]net.IPAddr, error) {
		lookups.Add(1)
		return nil, errors.New("local DNS is unavailable")
	})
}

func TestProxyResolvesFixedPublicHostnames(t *testing.T) {
	t.Run("http CONNECT", func(t *testing.T) {
		var target atomic.Value
		proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			target.Store(request.Method + " " + request.Host)
			http.Error(w, "test proxy", http.StatusBadGateway)
		}))
		defer proxyServer.Close()
		proxyURL, err := ParseProxyURL(proxyServer.URL)
		if err != nil {
			t.Fatal(err)
		}
		var lookups atomic.Int32
		policy, err := NewPolicy([]Destination{{URL: "https://source.test"}}, Options{
			Proxy: proxyURL, ProxyResolvesHostnames: true, Resolver: countingFailingResolver(&lookups),
		})
		if err != nil {
			t.Fatal(err)
		}
		client := policy.Client(nil, 3*time.Second)
		defer client.CloseIdleConnections()
		_, _ = client.Get("https://source.test/file")
		if got := target.Load(); got != "CONNECT source.test:443" || lookups.Load() != 0 {
			t.Fatalf("proxy received %v after %d local lookups, want the hostname and none", got, lookups.Load())
		}
	})

	t.Run("socks5h", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = listener.Close() }()
		received := make(chan string, 1)
		go func() {
			connection, err := listener.Accept()
			if err != nil {
				received <- err.Error()
				return
			}
			defer func() { _ = connection.Close() }()
			_ = connection.SetDeadline(time.Now().Add(3 * time.Second))
			target, err := readSOCKSHostnameRequest(connection)
			if err != nil {
				received <- err.Error()
				return
			}
			received <- target
			// General failure: the test only inspects the requested target.
			_, _ = connection.Write([]byte{5, 1, 0, 1, 0, 0, 0, 0, 0, 0})
		}()
		proxyURL, err := ParseProxyURL("socks5h://" + listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		var lookups atomic.Int32
		policy, err := NewPolicy([]Destination{{URL: "http://source.test"}}, Options{
			Proxy: proxyURL, ProxyResolvesHostnames: true, Resolver: countingFailingResolver(&lookups),
		})
		if err != nil {
			t.Fatal(err)
		}
		client := policy.Client(nil, 3*time.Second)
		defer client.CloseIdleConnections()
		_, _ = client.Get("http://source.test/file")
		if got := <-received; got != "source.test:80" || lookups.Load() != 0 {
			t.Fatalf("SOCKS proxy received %q after %d local lookups, want the hostname and none", got, lookups.Load())
		}
	})
}

func TestFailoverRecoversProxyDuringCooldownAfterLocalDNSRejection(t *testing.T) {
	const origin = "http://source.test"
	proxyServer := newRespondingProxy(t, "source.test:80", nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxyServer.Close()

	var localLookups, fallbackLookups atomic.Int32
	reservedResolver := func(lookups *atomic.Int32) Resolver {
		return resolverFunc(func(context.Context, string) ([]net.IPAddr, error) {
			lookups.Add(1)
			return []net.IPAddr{{IP: net.IPv4(198, 18, 0, 10)}}, nil
		})
	}
	newRoute := func(value string, resolver Resolver, dial DialContextFunc) *Policy {
		t.Helper()
		proxyURL, err := ParseProxyURL(value)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := NewPolicy([]Destination{{URL: origin}}, Options{
			Proxy: proxyURL, ProxyResolvesHostnames: true, Resolver: resolver, DialContext: dial,
		})
		if err != nil {
			t.Fatal(err)
		}
		return policy
	}
	var available atomic.Bool
	unavailable := errors.New("test proxy unavailable")
	primary := newRoute(proxyServer.URL, reservedResolver(&localLookups), func(ctx context.Context, network, address string) (net.Conn, error) {
		if !available.Load() {
			return nil, unavailable
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	})
	local := newRoute("socks5://127.0.0.1:1", reservedResolver(&localLookups), func(context.Context, string, string) (net.Conn, error) {
		t.Error("a rejected DNS answer must never be dialed")
		return nil, errors.New("unexpected dial")
	})
	fallback, err := NewPolicy([]Destination{{URL: origin}}, Options{
		ProxyResolvesHostnames: true, Resolver: reservedResolver(&fallbackLookups),
	})
	if err != nil {
		t.Fatal(err)
	}
	transport := NewFailoverTransportWithFallback(fallback.Transport(), primary.Transport(), local.Transport()).(*FailoverTransport)
	now := time.Unix(1_700_000_000, 0)
	transport.now = func() time.Time { return now }
	client := primary.Client(transport, 3*time.Second)
	defer client.CloseIdleConnections()

	if _, err := client.Get(origin); !errors.Is(err, unavailable) || errors.Is(err, ErrPolicyViolation) || !strings.Contains(err.Error(), "fake-IP") {
		t.Fatalf("both proxies unavailable: got %v, want the proxy failure with the DNS diagnostic", err)
	}
	available.Store(true)
	now = now.Add(time.Second)
	for range 2 {
		response, err := client.Get(origin)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			t.Fatalf("recovered proxy response = %d", response.StatusCode)
		}
	}
	if localLookups.Load() != 2 || fallbackLookups.Load() != 0 {
		t.Fatalf("DNS lookups = %d local, %d direct; want only the initial and cooldown SOCKS5 attempts",
			localLookups.Load(), fallbackLookups.Load())
	}
}

// readSOCKSHostnameRequest accepts an unauthenticated SOCKS5 greeting and
// returns the CONNECT target, which must be a domain name.
func readSOCKSHostnameRequest(connection net.Conn) (string, error) {
	var greeting [2]byte
	if _, err := io.ReadFull(connection, greeting[:]); err != nil {
		return "", err
	}
	if _, err := io.ReadFull(connection, make([]byte, int(greeting[1]))); err != nil {
		return "", err
	}
	if _, err := connection.Write([]byte{5, 0}); err != nil {
		return "", err
	}
	var header [5]byte
	if _, err := io.ReadFull(connection, header[:]); err != nil {
		return "", err
	}
	if header[0] != 5 || header[1] != 1 || header[3] != 3 {
		return "", errors.New("SOCKS request does not carry a domain name")
	}
	name := make([]byte, int(header[4])+2)
	if _, err := io.ReadFull(connection, name); err != nil {
		return "", err
	}
	port := binary.BigEndian.Uint16(name[len(name)-2:])
	return net.JoinHostPort(string(name[:len(name)-2]), strconv.Itoa(int(port))), nil
}

func TestProxyHostnameResolutionKeepsLocalChecksOutsideItsScope(t *testing.T) {
	literal := testfixture.DocumentationIPv4().String()
	tests := []struct {
		name       string
		proxy      string
		bypass     []string
		requestURL string
		wantLookup bool
	}{
		{name: "plain SOCKS5", proxy: "socks5://127.0.0.1:1", requestURL: "http://source.test/file", wantLookup: true},
		{name: "bypassed hostname", proxy: "http://127.0.0.1:1", bypass: []string{"source.test"}, requestURL: "http://source.test/file", wantLookup: true},
		{name: "IP literal", proxy: "http://127.0.0.1:1", requestURL: "http://" + literal + "/file"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			proxyURL, err := ParseProxyURL(test.proxy)
			if err != nil {
				t.Fatal(err)
			}
			var lookups atomic.Int32
			var dialed atomic.Bool
			destination := strings.TrimSuffix(test.requestURL, "/file")
			policy, err := NewPolicy([]Destination{{URL: destination}}, Options{
				Proxy: proxyURL, ProxyResolvesHostnames: true,
				Resolver: resolverFunc(func(context.Context, string) ([]net.IPAddr, error) {
					lookups.Add(1)
					return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
				}),
				DialContext: func(context.Context, string, string) (net.Conn, error) {
					dialed.Store(true)
					return nil, errors.New("unexpected dial")
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			bypass, err := NewProxyBypass(test.bypass)
			if err != nil {
				t.Fatal(err)
			}
			client := policy.WithProxyBypass(bypass).Client(nil, time.Second)
			defer client.CloseIdleConnections()
			_, err = client.Get(test.requestURL)
			if !errors.Is(err, ErrPolicyViolation) || dialed.Load() || (lookups.Load() > 0) != test.wantLookup {
				t.Fatalf("error = %v, dialed = %t, local lookups = %d; want a local rejection before connecting", err, dialed.Load(), lookups.Load())
			}
		})
	}
}

func TestProxyHostnameResolutionRequiresFixedPublicOrigins(t *testing.T) {
	proxyURL, err := ParseProxyURL("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name        string
		destination Destination
		options     Options
	}{
		{name: "compatibility origins", destination: Destination{URL: "https://source.test"}, options: Options{AllowPublicOrigins: true}},
		{name: "host patterns", destination: Destination{URL: "https://source.test"}, options: Options{AllowedHostPatterns: []string{"*.source.test"}}},
		{name: "private origin", destination: Destination{URL: "https://source.test", AllowPrivate: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.options.Proxy = proxyURL
			test.options.ProxyResolvesHostnames = true
			if _, err := NewPolicy([]Destination{test.destination}, test.options); !errors.Is(err, ErrPolicyViolation) {
				t.Fatalf("NewPolicy error = %v, want a policy violation", err)
			}
		})
	}
}

func TestRejectedSubstituteDNSAnswerNamesItsLikelyCause(t *testing.T) {
	type testCase struct {
		name      string
		addresses []net.IPAddr
		wantHint  bool
	}
	loopback := net.IPAddr{IP: net.ParseIP("127.0.0.1")}
	tests := []testCase{{name: "loopback only", addresses: []net.IPAddr{loopback}}}
	for _, prefix := range substituteDNSAnswerPrefixes {
		substitute := net.IPAddr{IP: net.IP(prefix.Addr().Next().AsSlice())}
		tests = append(tests,
			testCase{name: prefix.String() + " after loopback", addresses: []net.IPAddr{loopback, substitute}, wantHint: true},
			testCase{name: prefix.String() + " before loopback", addresses: []net.IPAddr{substitute, loopback}, wantHint: true},
		)
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			policy, err := NewPolicy([]Destination{{URL: "https://source.test"}}, Options{
				Resolver: resolverFunc(func(context.Context, string) ([]net.IPAddr, error) {
					return test.addresses, nil
				}),
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = policy.dial(context.Background(), "tcp", "source.test:443")
			if !errors.Is(err, ErrPolicyViolation) || strings.Contains(err.Error(), "fake-IP") != test.wantHint {
				t.Fatalf("error = %v, want a policy violation with hint %t", err, test.wantHint)
			}
		})
	}
}
