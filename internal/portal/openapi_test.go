package portal_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/portal"
)

// apiRoute finds every route the package registers under /api/, wherever it is
// registered, so a new endpoint can't be left out of openapi.json.
var apiRoute = regexp.MustCompile(`"(GET|POST|PUT|PATCH|DELETE) (/api/[^" ]*)"`)

func registeredAPIRoutes(t *testing.T) map[string]bool {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range apiRoute.FindAllStringSubmatch(string(b), -1) {
			if m[2] == "/api/openapi.json" {
				continue
			}
			out[strings.ToLower(m[1])+" "+m[2]] = true
		}
	}
	if len(out) == 0 {
		t.Fatal("found no /api/ routes; the route pattern no longer matches server.go")
	}
	return out
}

// TestOpenAPIListsEveryRoute fails when a registered /api/ route is missing from the
// served openapi.json, when openapi.json lists a route that isn't registered, or when
// an operation lacks an operationId or summary.
func TestOpenAPIListsEveryRoute(t *testing.T) {
	h := portal.New(portal.Config{}).Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/openapi.json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/openapi.json = %d", w.Code)
	}
	var doc struct {
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths map[string]map[string]struct {
			OperationID string           `json:"operationId"`
			Summary     string           `json:"summary"`
			Parameters  []map[string]any `json:"parameters"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Servers) != 1 || doc.Servers[0].URL != "/m/"+portal.ID {
		t.Errorf("servers = %+v, want one at /m/%s", doc.Servers, portal.ID)
	}
	listed := map[string]bool{}
	ids := map[string]string{}
	for path, ops := range doc.Paths {
		for method, op := range ops {
			key := method + " " + path
			listed[key] = true
			if op.OperationID == "" {
				t.Errorf("%s has no operationId", key)
			}
			if strings.TrimSpace(op.Summary) == "" {
				t.Errorf("%s has no summary", key)
			}
			if other, dup := ids[op.OperationID]; dup {
				t.Errorf("operationId %q is on both %s and %s", op.OperationID, other, key)
			}
			ids[op.OperationID] = key
			for _, seg := range strings.Split(path, "/") {
				if !strings.HasPrefix(seg, "{") {
					continue
				}
				found := false
				for _, p := range op.Parameters {
					if p["in"] == "path" && p["name"] == strings.Trim(seg, "{}") {
						found = true
					}
				}
				if !found {
					t.Errorf("%s doesn't declare path parameter %s", key, seg)
				}
			}
		}
	}
	for route := range registeredAPIRoutes(t) {
		if !listed[route] {
			t.Errorf("registered route %s is missing from openapi.json", route)
		}
	}
	registered := registeredAPIRoutes(t)
	for route := range listed {
		if !registered[route] {
			t.Errorf("openapi.json lists %s, which isn't registered", route)
		}
	}
}
