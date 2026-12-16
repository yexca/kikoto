package metasync

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/outbound"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

type substituteDNSResolver struct{}

func (substituteDNSResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.IPv4(198, 18, 0, 10)}}, nil
}

func TestDLsiteFetchRetriesProxyTimeoutAfterLocalDNSRejection(t *testing.T) {
	endpoints := dlsite.DefaultEndpoints()
	code := testfixture.WorkCode(testfixture.PrefixRJ, 0)
	workURL, err := url.Parse(endpoints.WorkURL(code))
	if err != nil {
		t.Fatal(err)
	}
	origin, err := outbound.CanonicalOrigin(workURL)
	if err != nil {
		t.Fatal(err)
	}
	newPolicy := func(proxyAddress string, dial outbound.DialContextFunc) *outbound.Policy {
		t.Helper()
		proxy, err := outbound.ParseProxyURL(proxyAddress)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := outbound.NewPolicy([]outbound.Destination{{URL: origin}}, outbound.Options{
			Proxy: proxy, ProxyResolvesHostnames: true, Resolver: substituteDNSResolver{}, DialContext: dial,
		})
		if err != nil {
			t.Fatal(err)
		}
		return policy
	}
	localDNS := newPolicy("socks5://127.0.0.1:1", func(context.Context, string, string) (net.Conn, error) {
		t.Error("local DNS rejection should stop before dialing")
		return nil, errors.New("unexpected dial")
	})
	var attempts atomic.Int32
	timeout := &net.DNSError{Err: "synthetic proxy dial timeout", IsTimeout: true}
	delegatedDNS := newPolicy("http://127.0.0.1:1", func(context.Context, string, string) (net.Conn, error) {
		attempts.Add(1)
		return nil, timeout
	})
	client := delegatedDNS.Client(outbound.NewFailoverTransport(localDNS.Transport(), delegatedDNS.Transport()), 3*time.Second)
	defer client.CloseIdleConnections()
	syncer := NewDLsiteSyncer(nil, endpoints.NewClient(client))

	_, err = syncer.FetchProduct(context.Background(), code)
	if got := attempts.Load(); got != 3 {
		t.Errorf("proxy dial attempts = %d, want 3 (error %v)", got, err)
	}
	if !errors.Is(err, timeout) || !dlsite.IsTimeout(err) || dlsite.IsUnreachable(err) || errors.Is(err, outbound.ErrPolicyViolation) {
		t.Fatalf("got %v, want the proxy timeout classification", err)
	}
	if !strings.Contains(err.Error(), "fake-IP") {
		t.Fatalf("error lost the local DNS diagnostic: %v", err)
	}
}
