package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/buildinfo"
	"github.com/yexca/kikoto/backend/internal/outbound"
	"github.com/yexca/kikoto/backend/internal/proxyconfig"
)

const (
	appUpdateCacheTTL = 6 * time.Hour
	appUpdateMaxBody  = 1 << 20
)

var stableReleaseTag = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

type appUpdateResponse struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl"`
	CheckedAt       string `json:"checkedAt"`
}

type githubRelease struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func (s *Server) getAppUpdate(w http.ResponseWriter, r *http.Request) {
	s.updateCheckMu.Lock()
	defer s.updateCheckMu.Unlock()
	if cached := s.updateCheck; cached != nil && time.Since(cached.checkedAt) < appUpdateCacheTTL {
		writeJSON(w, http.StatusOK, cached.result)
		return
	}

	result, err := s.fetchAppUpdate(context.WithoutCancel(r.Context()))
	if err != nil {
		logRequestFailure(w, slog.LevelWarn, "update check failed", http.StatusServiceUnavailable, err)
		writeAPIError(w, http.StatusServiceUnavailable, "app_update_unavailable", "Update check unavailable", true)
		return
	}
	s.updateCheck = &updateCheckCache{checkedAt: time.Now(), result: result}
	writeJSON(w, http.StatusOK, result)
}

// newAppUpdateClient builds a client limited to the releases endpoint that
// never follows redirects and uses the other-traffic proxy route.
func (s *Server) newAppUpdateClient(ctx context.Context) (*http.Client, error) {
	policyFor := s.appUpdateEndpoints.policyFor
	if policyFor == nil {
		policyFor = func(proxy *url.URL) (*outbound.Policy, error) {
			return outbound.NewPolicy([]outbound.Destination{{URL: s.appUpdateEndpoints.releasesAPIURL}}, outbound.Options{Proxy: proxy})
		}
	}
	policy, err := policyFor(nil)
	if err != nil {
		return nil, err
	}
	route, err := s.resolveProxyRoute(ctx, proxyconfig.ScopeOther, 0)
	if err != nil {
		return nil, err
	}
	transport, err := proxiedTransport(route, policyFor)
	if err != nil {
		return nil, err
	}
	client := policy.Client(transport, 20*time.Second)
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return client, nil
}

func (s *Server) fetchAppUpdate(ctx context.Context) (appUpdateResponse, error) {
	current := buildinfo.Version
	client := s.updateHTTPClient
	if client == nil {
		var err error
		client, err = s.newAppUpdateClient(ctx)
		if err != nil {
			return appUpdateResponse{}, err
		}
		defer client.CloseIdleConnections()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.appUpdateEndpoints.releasesAPIURL, nil)
	if err != nil {
		return appUpdateResponse{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", buildinfo.UserAgent()+" update checker")
	response, err := client.Do(request)
	if err != nil {
		return appUpdateResponse{}, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return appUpdateResponse{}, fmt.Errorf("github returned status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, appUpdateMaxBody+1))
	if err != nil {
		return appUpdateResponse{}, err
	}
	if len(body) > appUpdateMaxBody {
		return appUpdateResponse{}, fmt.Errorf("github response exceeds limit")
	}
	var releases []githubRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return appUpdateResponse{}, err
	}
	latest := highestStableRelease(releases)
	result := appUpdateResponse{CurrentVersion: current, LatestVersion: latest, UpdateAvailable: compareAppVersions(current, latest) < 0, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	if latest != "" {
		result.ReleaseURL = s.appUpdateEndpoints.releaseURL(latest)
	}
	return result, nil
}

func highestStableRelease(releases []githubRelease) string {
	stable := make([]string, 0, len(releases))
	for _, release := range releases {
		tag := strings.TrimSpace(release.TagName)
		if !release.Draft && !release.Prerelease && stableReleaseTag.MatchString(tag) {
			stable = append(stable, tag)
		}
	}
	sort.SliceStable(stable, func(i, j int) bool { return compareAppVersions(stable[i], stable[j]) > 0 })
	if len(stable) == 0 {
		return ""
	}
	return stable[0]
}

func compareAppVersions(left, right string) int {
	parse := func(value string) [3]int {
		match := stableReleaseTag.FindStringSubmatch(strings.TrimSpace(value))
		var parts [3]int
		if len(match) != 4 {
			return parts
		}
		for i := 0; i < 3; i++ {
			parts[i], _ = strconv.Atoi(match[i+1])
		}
		return parts
	}
	a, b := parse(left), parse(right)
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}
