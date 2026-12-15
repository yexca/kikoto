package dlsite

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/outbound"
)

func TestDefaultEndpointsBuildPublicLinks(t *testing.T) {
	endpoints := DefaultEndpoints()
	tests := []struct {
		name string
		url  string
		path string
	}{
		{name: "RJ work", url: endpoints.WorkURL(" rj00000000 "), path: "/maniax/work/=/product_id/RJ00000000.html"},
		{name: "VJ work", url: endpoints.WorkURL("VJ00000001"), path: "/pro/work/=/product_id/VJ00000001.html"},
		{name: "product site", url: endpoints.ProductURL(Product{WorkNo: "RJ00000002", SiteID: "pro"}), path: "/pro/work/=/product_id/RJ00000002.html"},
		{name: "maker", url: endpoints.MakerURL("VG00000003"), path: "/pro/circle/profile/=/maker_id/VG00000003.html"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := url.Parse(test.url)
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Hostname() != "www.dlsite.com" || parsed.Path != test.path {
				t.Fatalf("URL = %q, want host/path %q%s", test.url, "www.dlsite.com", test.path)
			}
		})
	}
}

func TestEndpointsResolveRootRelativeLinksAgainstWebOrigin(t *testing.T) {
	parsed, err := url.Parse(DefaultEndpoints().ResolveURL("/maniax/fsr/=/title_id/SRI0000000000"))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Hostname() != "www.dlsite.com" || parsed.Path != "/maniax/fsr/=/title_id/SRI0000000000" {
		t.Fatalf("resolved URL = %q", parsed.String())
	}
}

func TestProxiedPolicyLetsTheProxyResolveDLsiteHosts(t *testing.T) {
	var targets []string
	var mu sync.Mutex
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		mu.Lock()
		targets = append(targets, request.Method+" "+request.Host)
		mu.Unlock()
		http.Error(w, "test proxy", http.StatusBadGateway)
	}))
	defer proxyServer.Close()
	proxyURL, err := outbound.ParseProxyURL(proxyServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	endpoints := DefaultEndpoints()
	policy, err := endpoints.Policy(proxyURL)
	if err != nil {
		t.Fatal(err)
	}
	client := policy.Client(nil, 3*time.Second)
	defer client.CloseIdleConnections()
	for _, origin := range []string{endpoints.webBaseURL, endpoints.imageBaseURL} {
		_, _ = client.Get(origin + "/")
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"CONNECT www.dlsite.com:443", "CONNECT img.dlsite.jp:443"}
	if !slices.Equal(targets, want) {
		t.Fatalf("proxy received %q, want hostname CONNECT targets %q", targets, want)
	}
}
