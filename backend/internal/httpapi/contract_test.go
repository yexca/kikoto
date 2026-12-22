package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
)

type apiContract struct {
	APILevel          int            `json:"apiLevel"`
	MinClientAPILevel int            `json:"minClientApiLevel"`
	Routes            map[string]int `json:"routes"`
	RemovedRoutes     map[string]int `json:"removedRoutes"`
}

type nativeRouteContract struct {
	Assets       routeSamples `json:"assets"`
	MediaTickets routeSamples `json:"mediaTickets"`
	Downloads    struct {
		File   []string `json:"file"`
		Lyrics []string `json:"lyrics"`
		Cover  []string `json:"cover"`
	} `json:"downloads"`
}

type routeSamples struct {
	Allowed []string `json:"allowed"`
	Refused []string `json:"refused"`
}

func readContract(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "contract", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func registeredRoutes() map[string]bool {
	var patterns routePatternRecorder
	(&Server{}).registerRoutes(&patterns)
	routes := make(map[string]bool, len(patterns))
	for _, pattern := range patterns {
		routes[pattern] = true
	}
	return routes
}

// A client released on its own keeps calling the routes of its API level, so
// adding or removing one has to be a recorded decision.
func TestAPIContractRecordsEveryRoute(t *testing.T) {
	t.Parallel()
	var contract apiContract
	readContract(t, "api.json", &contract)
	if contract.APILevel != apiLevel || contract.MinClientAPILevel != minClientAPILevel {
		t.Errorf("contract levels = %d (min client %d), server has %d (min client %d)",
			contract.APILevel, contract.MinClientAPILevel, apiLevel, minClientAPILevel)
	}
	if minClientAPILevel > apiLevel {
		t.Errorf("minClientAPILevel %d is above apiLevel %d", minClientAPILevel, apiLevel)
	}
	registered := registeredRoutes()
	for route := range registered {
		if _, ok := contract.Routes[route]; !ok {
			t.Errorf("route %q is missing from contract/api.json; add it under the API level that introduces it", route)
		}
	}
	for route, level := range contract.Routes {
		if !registered[route] {
			t.Errorf("route %q is no longer registered; move it to removedRoutes with the API level that drops it", route)
		}
		if level < 1 || level > apiLevel {
			t.Errorf("route %q has API level %d, want 1 to %d", route, level, apiLevel)
		}
	}
	for route, level := range contract.RemovedRoutes {
		if registered[route] {
			t.Errorf("removed route %q is registered", route)
		}
		if level > minClientAPILevel {
			t.Errorf("route %q was removed at API level %d, but clients of level %d are still accepted", route, level, minClientAPILevel)
		}
	}
}

// The routes native apps may request with the session credential are routes
// this server answers, and the ticket list matches the clients' list.
func TestNativeRouteContractMatchesTheServer(t *testing.T) {
	t.Parallel()
	var contract nativeRouteContract
	readContract(t, "native-routes.json", &contract)
	mux := http.NewServeMux()
	for pattern := range registeredRoutes() {
		mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
	}
	for _, paths := range [][]string{
		contract.Assets.Allowed, contract.MediaTickets.Allowed,
		contract.Downloads.File, contract.Downloads.Lyrics, contract.Downloads.Cover,
	} {
		if len(paths) == 0 {
			t.Fatal("the contract lists no paths")
		}
		for _, path := range paths {
			if _, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, path, nil)); pattern == "" {
				t.Errorf("no route answers GET %s", path)
			}
		}
	}
	for _, path := range contract.MediaTickets.Allowed {
		if !mediaTicketRoute.MatchString(path) {
			t.Errorf("mediaTicketRoute refuses %s", path)
		}
	}
	for _, path := range contract.MediaTickets.Refused {
		if mediaTicketRoute.MatchString(path) {
			t.Errorf("mediaTicketRoute accepts %s", path)
		}
	}
}

// Clients check the levels before signing in.
func TestHealthDeclaresTheAPILevels(t *testing.T) {
	t.Parallel()
	server := &Server{cfg: config.Config{}}
	response := httptest.NewRecorder()
	server.health(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" || body["version"] == "" ||
		body["apiLevel"] != float64(apiLevel) || body["minClientApiLevel"] != float64(minClientAPILevel) {
		t.Fatalf("health = %s", response.Body)
	}
}
