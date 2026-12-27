package portal

import (
	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPortalThrottle(t *testing.T) {
	for _, tc := range []struct {
		method, path, hint, want string
		calls                    int32
	}{
		{"GET", "/client/home", "", "60", 1},
		{"GET", "/api/threads/example", "17", "17", 1},
		{"GET", "/api/threads/example", "bad", "60", 1},
		{"GET", "/client/home", "1", "1", 2},
		{"POST", "/api/threads/example/messages", "1", "1", 1},
	} {
		t.Run(tc.method+tc.path+tc.hint, func(t *testing.T) {
			var n atomic.Int32
			core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				if r.URL.Path != "/api/v1/modules/client-portal/context-tokens/verify" {
					t.Errorf("unexpected call %s", r.URL.Path)
				}
				w.Header().Set("Retry-After", tc.hint)
				http.Error(w, "private detail", 429)
			}))
			defer core.Close()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set(coreapi.ContextHeader, "fixture")
			out := httptest.NewRecorder()
			New(Config{Core: core.URL}).Handler().ServeHTTP(out, req)
			body := out.Body.String()
			if out.Code != 429 || out.Header().Get("Retry-After") != tc.want || n.Load() != tc.calls || strings.Contains(body, "private detail") || !strings.Contains(body, "temporarily busy") {
				t.Fatalf("status %d, headers %v, calls %d, body %.200s", out.Code, out.Header(), n.Load(), body)
			}
			if strings.HasPrefix(tc.path, "/api/") && !strings.Contains(body, "rate_limited") {
				t.Error(body)
			}
		})
	}
}
