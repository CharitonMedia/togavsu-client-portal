package portal

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// layoutCore is a fake core for the layout agent endpoints: it verifies context tokens
// for the viewers it was given and records each layout call it gets.
type layoutCore struct {
	t      *testing.T
	token  string            // the module's API token
	roles  map[string]string // context token to role
	status int               // the layout answer's status
	answer string            // the layout answer's body

	mu    sync.Mutex
	calls []layoutCall
}

type layoutCall struct {
	Method, Path, Body, Context, Idempotency string
}

func (c *layoutCore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+c.token {
		http.Error(w, "no", http.StatusUnauthorized)
		return
	}
	ctx := r.Header.Get(contextHeader)
	if r.URL.Path == "/api/v1/modules/"+ID+"/context-tokens/verify" {
		role, ok := c.roles[ctx]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"viewer_user_id": "user-" + role, "roles": []string{role}, "module": ID})
		return
	}
	body, _ := io.ReadAll(r.Body)
	c.mu.Lock()
	c.calls = append(c.calls, layoutCall{Method: r.Method, Path: r.URL.Path, Body: string(body), Context: ctx, Idempotency: r.Header.Get("Idempotency-Key")})
	c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(c.status)
	_, _ = io.WriteString(w, c.answer)
}

func (c *layoutCore) last() layoutCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.calls) == 0 {
		c.t.Fatal("the core got no layout call")
	}
	return c.calls[len(c.calls)-1]
}

func (c *layoutCore) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

const contextHeader = "X-Togavsu-Context-Token"

type layoutRig struct {
	core        *layoutCore
	h           http.Handler
	staff, cli  string
	coreAddress string
}

func newLayoutRig(t *testing.T) *layoutRig {
	t.Helper()
	staff, cli := runtimeToken(t), runtimeToken(t)
	core := &layoutCore{t: t, token: runtimeToken(t), roles: map[string]string{staff: "staff", cli: "client"},
		status: http.StatusOK, answer: `{"page":"m.client-portal.inbox","panels":[]}`}
	srv := httptest.NewServer(core)
	t.Cleanup(srv.Close)
	return &layoutRig{core: core, h: New(Config{Core: srv.URL, Token: core.token}).Handler(), staff: staff, cli: cli, coreAddress: srv.URL}
}

func (g *layoutRig) call(method, path, tok, body string, hdr ...string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if tok != "" {
		req.Header.Set(contextHeader, tok)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	g.h.ServeHTTP(w, req)
	return w
}

// Each layout agent endpoint passes the call to the core's module layout API for the
// viewer, with the body as sent ({} when none), and answers the core's JSON as is.
func TestLayoutAPIRoutes(t *testing.T) {
	g := newLayoutRig(t)
	base := "/api/v1/modules/" + ID + "/layout-pages/thread"
	setup := runtimeToken(t)
	cases := []struct {
		method, path, body, corePath, coreBody string
	}{
		{"GET", "/api/layouts/thread", "", base, ""},
		{"POST", "/api/layouts/thread/panels/messages/hide", "", base + "/panels/messages/hide", "{}"},
		{"POST", "/api/layouts/thread/panels/reply/up", `{"past":"messages"}`, base + "/panels/reply/up", `{"past":"messages"}`},
		{"POST", "/api/layouts/thread/setups", `{"name":"Mine","default":true}`, base + "/setups", `{"default":true,"name":"Mine"}`},
		{"POST", "/api/layouts/thread/setups/" + setup + "/apply", "", base + "/setups/" + setup + "/apply", "{}"},
		{"POST", "/api/layouts/thread/setups/" + setup + "/default", "", base + "/setups/" + setup + "/default", "{}"},
		{"POST", "/api/layouts/thread/setups/" + setup + "/rename", `{"name":"Short"}`, base + "/setups/" + setup + "/rename", `{"name":"Short"}`},
		{"POST", "/api/layouts/thread/setups/" + setup + "/overwrite", "", base + "/setups/" + setup + "/overwrite", "{}"},
		{"DELETE", "/api/layouts/thread/setups/" + setup, "", base + "/setups/" + setup, ""},
		{"POST", "/api/layouts/thread/reset", `{"setup_id":"` + setup + `"}`, base + "/reset", `{"setup_id":"` + setup + `"}`},
		// "standard", as the API documents it, reaches the core as its standard setup id.
		{"POST", "/api/layouts/thread/reset", `{"setup_id":"standard"}`, base + "/reset", `{"setup_id":"` + string(modulekit.LayoutStandard) + `"}`},
		{"POST", "/api/layouts/thread/setups/standard/apply", "", base + "/setups/" + string(modulekit.LayoutStandard) + "/apply", "{}"},
		{"POST", "/api/layouts/thread/role-layout", `{"role":"staff"}`, base + "/role-layout", `{"role":"staff"}`},
	}
	for _, c := range cases {
		w := g.call(c.method, c.path, g.staff, c.body)
		if w.Code != http.StatusOK || w.Body.String() != g.core.answer {
			t.Fatalf("%s %s = %d %s", c.method, c.path, w.Code, w.Body)
		}
		got := g.core.last()
		if got.Method != c.method || got.Path != c.corePath || got.Body != c.coreBody || got.Context != g.staff {
			t.Fatalf("%s %s reached the core as %+v, want %s %s %s", c.method, c.path, got, c.method, c.corePath, c.coreBody)
		}
	}
	if g.core.count() != len(cases) {
		t.Fatalf("core calls: %d, want %d", g.core.count(), len(cases))
	}

	// An acknowledgement (a token without layouts:read) comes back as is.
	g.core.answer = `{"acknowledged":true}`
	if w := g.call("POST", "/api/layouts/inbox/panels/filters/hide", g.staff, ""); w.Code != http.StatusOK || w.Body.String() != g.core.answer {
		t.Fatalf("acknowledged: %d %s", w.Code, w.Body)
	}
	// An Idempotency-Key goes along, so a retried change runs once.
	key := runtimeToken(t)
	g.call("POST", "/api/layouts/inbox/reset", g.staff, "", "Idempotency-Key", key)
	if got := g.core.last(); got.Idempotency != key {
		t.Fatalf("idempotency key: %q", got.Idempotency)
	}
}

// Only the pages the manifest declares are accepted, only firm users reach the
// endpoints, and a body that isn't a JSON object is refused before the core is called.
func TestLayoutAPIRefusals(t *testing.T) {
	g := newLayoutRig(t)
	for _, path := range []string{"/api/layouts/billing", "/api/layouts/m.client-portal.inbox/panels/x/hide"} {
		method := "GET"
		if strings.Contains(path, "/panels/") {
			method = "POST"
		}
		if w := g.call(method, path, g.staff, ""); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `"not_found"`) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if w := g.call("GET", "/api/layouts/inbox", g.cli, ""); w.Code != http.StatusNotFound {
		t.Fatalf("a client reached the layout endpoints: %d", w.Code)
	}
	if w := g.call("GET", "/api/layouts/inbox", runtimeToken(t), ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("an unknown context token: %d", w.Code)
	}
	if w := g.call("POST", "/api/layouts/inbox/setups", g.staff, `["not","an object"]`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"validation_failed"`) {
		t.Fatalf("bad body: %d %s", w.Code, w.Body)
	}
	if n := g.core.count(); n != 0 {
		t.Fatalf("the core got %d layout calls for refused requests", n)
	}
}

// The core's refusal codes map to the module's error shape and a fitting status.
func TestLayoutAPIErrors(t *testing.T) {
	g := newLayoutRig(t)
	cases := []struct {
		status    int
		code      string
		wantCode  string
		wantState int
	}{
		{http.StatusUnprocessableEntity, "validation", "validation_failed", http.StatusBadRequest},
		{http.StatusForbidden, "forbidden", "forbidden", http.StatusForbidden},
		{http.StatusNotFound, "not_found", "not_found", http.StatusNotFound},
		{http.StatusConflict, "layout_limit", "layout_limit", http.StatusConflict},
		{http.StatusConflict, "conflict", "conflict", http.StatusConflict},
		{http.StatusConflict, "idempotency_conflict", "idempotency_conflict", http.StatusConflict},
		{http.StatusForbidden, "scope_denied", "scope_denied", http.StatusForbidden},
		{http.StatusUnauthorized, "unauthenticated", "unauthenticated", http.StatusUnauthorized},
		{http.StatusInternalServerError, "internal", "core_unavailable", http.StatusBadGateway},
	}
	for _, c := range cases {
		g.core.status = c.status
		g.core.answer = `{"code":"` + c.code + `","message":"Core says no."}`
		w := g.call("POST", "/api/layouts/matter/setups", g.staff, `{"name":"Mine"}`)
		var out apiError
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v %s", c.code, err, w.Body)
		}
		if w.Code != c.wantState || out.Code != c.wantCode || out.Status != c.wantState {
			t.Fatalf("%s: %d %+v, want %d %s", c.code, w.Code, out, c.wantState, c.wantCode)
		}
		if c.wantState == http.StatusConflict && out.Message != "Core says no." {
			t.Fatalf("the core's line was dropped: %+v", out)
		}
	}
}

// With no core address or token, the endpoints answer the module's "not available"
// error and never panic.
func TestLayoutAPINotAvailable(t *testing.T) {
	for _, c := range []Config{{}, {Core: "http://127.0.0.1:1"}, {Token: runtimeToken(t)}} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/layouts/inbox", nil)
		req.Header.Set(contextHeader, runtimeToken(t))
		New(c).Handler().ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"core_unavailable"`) {
			t.Fatalf("%+v: %d %s", c, w.Code, w.Body)
		}
	}
}
