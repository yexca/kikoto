package outbound

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// publicControl is a routable address the public policy accepts. Every
// rejection below is read against it, so a policy that rejects everything
// fails. It is never dialed.
var publicControl = v4(93, 184, 216, 34)

// v4 and v6 build addresses from their numbers: tracked files carry no
// non-reserved address literal.
func v4(a, b, c, d byte) netip.Addr { return netip.AddrFrom4([4]byte{a, b, c, d}) }

func v6(groups ...uint16) netip.Addr {
	var bytes [16]byte
	for index, group := range groups {
		bytes[index*2], bytes[index*2+1] = byte(group>>8), byte(group)
	}
	return netip.AddrFrom16(bytes)
}

func TestPublicPolicyRejectsEveryNonPublicAddressClass(t *testing.T) {
	if err := validateAddress(publicControl, false); err != nil {
		t.Fatalf("public control address was rejected: %v", err)
	}
	for _, address := range []netip.Addr{
		v4(192, 168, 1, 1),
		v4(172, 16, 0, 1),
		v4(172, 31, 255, 254),
		v4(10, 255, 255, 255),
		v4(127, 0, 0, 2),
		v4(0, 0, 0, 0),
		v4(0, 1, 2, 3),
		v4(169, 254, 169, 254),
		v4(192, 0, 0, 1),
		v4(192, 88, 99, 1),
		v4(224, 0, 0, 1),
		v4(239, 255, 255, 250),
		v4(240, 0, 0, 1),
		v4(255, 255, 255, 255),
		v6(0, 0, 0, 0, 0, 0, 0, 0),
		v6(0, 0, 0, 0, 0, 0, 0, 1),
		v6(0xff02, 0, 0, 0, 0, 0, 0, 1),
		v6(0xff00, 0, 0, 0, 0, 0, 0, 1),
		v6(0xfe80, 0, 0, 0, 0, 0, 0, 1),
		v6(0xfd00, 0, 0, 0, 0, 0, 0, 1),
		// IPv4-mapped, 6to4 and NAT64 forms of private and loopback IPv4.
		v6(0, 0, 0, 0, 0, 0xffff, 0xc0a8, 0x0101),
		v6(0, 0, 0, 0, 0, 0xffff, 0xa9fe, 0xa9fe),
		v6(0x2002, 0xc0a8, 0x0101, 0, 0, 0, 0, 1),
		v6(0x2002, 0x7f00, 0x0001, 0, 0, 0, 0, 1),
		v6(0x64, 0xff9b, 0, 0, 0, 0, 0xc0a8, 0x0101),
		v6(0x64, 0xff9b, 0, 0, 0, 0, 0x7f00, 0x0001),
		v6(0x100, 0, 0, 0, 0, 0, 0, 1),
	} {
		t.Run(address.String(), func(t *testing.T) {
			if err := validateAddress(address, false); !errors.Is(err, ErrPolicyViolation) {
				t.Fatalf("public policy accepted %s or failed for another reason: %v", address, err)
			}
		})
	}
}

func TestConfiguredPrivateOriginStillRefusesUnusableAddresses(t *testing.T) {
	for _, address := range []netip.Addr{
		v4(192, 168, 1, 1), v4(172, 16, 0, 1), v4(10, 0, 0, 1), v4(127, 0, 0, 1), v4(169, 254, 1, 1),
		v6(0xfd00, 0, 0, 0, 0, 0, 0, 1), v6(0, 0, 0, 0, 0, 0, 0, 1),
	} {
		if err := validateAddress(address, true); err != nil {
			t.Fatalf("configured private origin refused %s: %v", address, err)
		}
	}
	for _, address := range []netip.Addr{
		v4(0, 0, 0, 0), v4(224, 0, 0, 1), v4(239, 255, 255, 250), v4(240, 0, 0, 1), v4(255, 255, 255, 255),
		v6(0, 0, 0, 0, 0, 0, 0, 0), v6(0xff02, 0, 0, 0, 0, 0, 0, 1), v6(0x100, 0, 0, 0, 0, 0, 0, 1),
	} {
		if err := validateAddress(address, true); !errors.Is(err, ErrPolicyViolation) {
			t.Fatalf("configured private origin accepted unusable %s: %v", address, err)
		}
	}
}
func TestRedirectChainIsBoundedByTheHopLimit(t *testing.T) {
	var served atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served.Add(1)
		remaining, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/hop/"))
		if err != nil || remaining <= 0 {
			_, _ = io.WriteString(w, "done")
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/hop/%d", remaining-1), http.StatusFound)
	}))
	defer origin.Close()
	policy, err := NewPolicy([]Destination{{URL: origin.URL, AllowPrivate: true}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	client := policy.Client(nil, 5*time.Second)

	// maxRedirects-1 redirects make maxRedirects requests, the most a chain
	// may take and still arrive.
	response, err := client.Get(fmt.Sprintf("%s/hop/%d", origin.URL, maxRedirects-1))
	if err != nil {
		t.Fatalf("a chain at the hop limit was refused: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if string(body) != "done" || int(served.Load()) != maxRedirects {
		t.Fatalf("chain at the limit: body %q after %d requests, want done after %d", body, served.Load(), maxRedirects)
	}

	served.Store(0)
	if _, err := client.Get(fmt.Sprintf("%s/hop/%d", origin.URL, maxRedirects+5)); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("a chain past the hop limit returned %v, want a policy violation", err)
	}
	if int(served.Load()) != maxRedirects {
		t.Fatalf("the server saw %d requests, want exactly %d before the client stopped", served.Load(), maxRedirects)
	}
}

func TestCancellationAbortsADialInProgress(t *testing.T) {
	started := make(chan struct{})
	observed := make(chan struct{})
	policy, err := NewPolicy([]Destination{{URL: "http://source.test", AllowPrivate: true}}, Options{
		Resolver: resolverFunc(func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}),
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			close(started)
			<-ctx.Done()
			close(observed)
			return nil, ctx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://source.test/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Client(nil, 30*time.Second).Do(request); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled dial returned %v, want context.Canceled", err)
	}
	select {
	case <-observed:
	case <-time.After(2 * time.Second):
		t.Fatal("the dial never saw the cancellation")
	}
}

func TestCancellationAbortsABodyRead(t *testing.T) {
	headersSent := make(chan struct{})
	serverSawClose := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "partial")
		w.(http.Flusher).Flush()
		close(headersSent)
		<-r.Context().Done()
		close(serverSawClose)
	}))
	defer origin.Close()
	policy, err := NewPolicy([]Destination{{URL: origin.URL, AllowPrivate: true}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := policy.Client(nil, time.Minute).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	<-headersSent
	buffer := make([]byte, len("partial"))
	if _, err := io.ReadFull(response.Body, buffer); err != nil || string(buffer) != "partial" {
		t.Fatalf("first read = %q, %v", buffer, err)
	}
	cancel()
	if _, err := io.ReadAll(response.Body); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled body read returned %v, want context.Canceled", err)
	}
	select {
	case <-serverSawClose:
	case <-time.After(2 * time.Second):
		t.Fatal("the connection stayed open after the request was canceled")
	}
}

// A hostname that answered with a public address once must not keep that trust:
// every new connection resolves again and validates the whole new answer.
func TestEachDialRevalidatesAHostileLaterDNSAnswer(t *testing.T) {
	var lookups atomic.Int32
	var mutex sync.Mutex
	var dialed []string
	policy, err := NewPolicy([]Destination{{URL: "https://rebind.test"}}, Options{
		Resolver: resolverFunc(func(context.Context, string) ([]net.IPAddr, error) {
			if lookups.Add(1) == 1 {
				return []net.IPAddr{{IP: net.IP(publicControl.AsSlice())}}, nil
			}
			return []net.IPAddr{{IP: net.IP(v4(169, 254, 169, 254).AsSlice())}, {IP: net.ParseIP("127.0.0.1")}}, nil
		}),
		DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
			mutex.Lock()
			defer mutex.Unlock()
			dialed = append(dialed, address)
			return nil, errors.New("synthetic dial refused")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.dial(context.Background(), "tcp", "rebind.test:443"); err == nil || errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("first dial = %v, want the synthetic dial failure after validation passed", err)
	}
	if _, err := policy.dial(context.Background(), "tcp", "rebind.test:443"); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("dial after the answer turned hostile = %v, want a policy violation", err)
	}
	if _, err := policy.Client(nil, time.Second).Get("https://rebind.test/"); !errors.Is(err, ErrPolicyViolation) {
		t.Fatalf("request after the answer turned hostile = %v, want a policy violation", err)
	}
	mutex.Lock()
	defer mutex.Unlock()
	if len(dialed) != 1 || dialed[0] != net.JoinHostPort(publicControl.String(), "443") {
		t.Fatalf("dialed %v, want only the first validated public address", dialed)
	}
	if lookups.Load() < 3 {
		t.Fatalf("resolver ran %d times, want a fresh lookup for every dial", lookups.Load())
	}
}
