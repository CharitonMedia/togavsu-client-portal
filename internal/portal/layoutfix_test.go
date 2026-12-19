package portal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// A core that takes the layout read and never answers doesn't hold the screen: after
// layoutWait it draws in the manifest's order with no setup bar.
func TestLayoutStalledCore(t *testing.T) {
	release := make(chan struct{})
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(core.Close)
	t.Cleanup(func() { close(release) })
	s := New(Config{Core: core.URL, Token: runtimeToken(t)})
	d := staffData{Title: "Messages", V: &viewer{Token: runtimeToken(t)}, Body: map[string]any{"List": listData{}, "Matters": nil, "Filter": ThreadFilter{}}}
	start := time.Now()
	lv := s.layoutView(httptest.NewRequest(http.MethodGet, "/staff/inbox", nil), "inbox", "/staff/inbox", nil, d.V)
	if took := time.Since(start); took > s.layoutWait()+2*time.Second {
		t.Fatalf("the layout read took %s", took)
	}
	sc, err := s.arrange(lv, d)
	if err != nil {
		t.Fatal(err)
	}
	if sc.Arranged || sc.Bar != "" || len(sc.Main) != len(layoutPages["inbox"].Panels) {
		t.Fatalf("stalled core: %+v", sc)
	}
	for i, p := range layoutPages["inbox"].Panels {
		if sc.Main[i].ID != p.ID {
			t.Fatalf("panel %d: %s, want %s", i, sc.Main[i].ID, p.ID)
		}
	}
}

// editingView is page in Customize as the manifest declares it, as the core would
// answer it.
func editingView(page string) screenLayout {
	lv := standardView(page)
	lv.Editing, lv.Action, lv.Back, lv.Context = true, layoutAction, "/m/"+ID+"/staff/"+page, "ctx"
	return screenLayout{LayoutView: lv, Arranged: true}
}

// A panel with nothing to draw this time (a conversation's reply and status forms
// with no conversation loaded) is left out, and the Customize buttons of the panels
// beside it don't step past it.
func TestLayoutLeavesOutEmptyPanels(t *testing.T) {
	s := New(Config{})
	d := staffData{Title: "Messages", V: &viewer{Token: runtimeToken(t)}, Body: map[string]any{"Messages": nil}}
	sc, err := s.arrange(editingView("thread"), d)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Main) != 1 || sc.Main[0].ID != "messages" {
		t.Fatalf("drawn: %+v", sc.Main)
	}
	if b := string(sc.Main[0].Buttons); strings.Contains(b, `value="down"`) || strings.Contains(b, `value="up"`) || !strings.Contains(b, `value="hide"`) {
		t.Fatalf("buttons step past an empty panel: %s", b)
	}
}

// With every main panel moved to the side, the side panels still sit in the side
// column, and the page doesn't say that every panel is hidden.
func TestLayoutSideOnly(t *testing.T) {
	s := New(Config{})
	lv := editingView("matter")
	for i := range lv.Arrangement.Panels {
		lv.Arrangement.Panels[i].Side, lv.Arrangement.Panels[i].Column = true, "side"
	}
	d := staffData{Title: "Messages", V: &viewer{Token: runtimeToken(t)},
		Body: map[string]any{"List": listData{}, "Matter": Matter{Status: "closed"}}}
	sc, err := s.arrange(lv, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Main) != 0 || len(sc.Side) != len(layoutPages["matter"].Panels) {
		t.Fatalf("columns: %d main, %d side", len(sc.Main), len(sc.Side))
	}
	d.Screen = sc
	w := httptest.NewRecorder()
	s.staffRender(w, http.StatusOK, "staff-screen", d)
	body := w.Body.String()
	if strings.Contains(body, "Every panel on this page is hidden") || !strings.Contains(body, `class="matter-main"`) ||
		!strings.Contains(body, `<aside class="matter-side"`) {
		t.Fatalf("side-only page: %s", body)
	}
}

// postLayoutForm posts a layout form as the browser does, with an optional header
// token.
func (g *layoutRig) postLayoutForm(path string, vals url.Values, header string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(vals.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if header != "" {
		req.Header.Set(contextHeader, header)
	}
	w := httptest.NewRecorder()
	g.h.ServeHTTP(w, req)
	return w
}

func layoutFormValues(tok string) url.Values {
	v := url.Values{"page": {"inbox"}, "panel": {"filters"}, "op": {"hide"}, "edit": {"1"},
		"back": {"/m/" + ID + "/staff/inbox?context=old"}}
	if tok != "" {
		v.Set("context", tok)
	}
	return v
}

// The layout form makes the change with the token the guard checked: a form whose
// context differs from the header's is refused, and a form sent with the header only
// uses the header's token.
func TestLayoutFormOneToken(t *testing.T) {
	g := newLayoutRig(t)
	other := runtimeToken(t)
	g.core.roles[other] = "staff"
	if w := g.postLayoutForm("/layout/panel", layoutFormValues(other), g.staff); w.Code != http.StatusForbidden {
		t.Fatalf("mixed tokens: %d %s", w.Code, w.Body)
	}
	if n := g.core.count(); n != 0 {
		t.Fatalf("the core got %d layout calls for a refused form", n)
	}
	w := g.postLayoutForm("/layout/panel", layoutFormValues(""), g.staff)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("header only: %d %s", w.Code, w.Body)
	}
	if got := g.core.last(); got.Context != g.staff || !strings.HasSuffix(got.Path, "/layout-pages/inbox/panels/filters/hide") {
		t.Fatalf("header only reached the core as %+v", got)
	}
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "context="+g.staff) {
		t.Fatalf("back address: %s", loc)
	}
}

// A layout form whose token expired isn't lost: the answer holds the same form, which
// the page script sends again with a fresh token; that second post makes the change and
// returns to the screen with the fresh token. A second refusal asks the person to sign
// in again.
func TestLayoutFormExpired(t *testing.T) {
	g := newLayoutRig(t)
	stale := runtimeToken(t)
	w := g.postLayoutForm("/layout/panel", layoutFormValues(stale), "")
	body := w.Body.String()
	if w.Code != http.StatusUnauthorized || !strings.Contains(body, `id="expired-resubmit"`) ||
		!strings.Contains(body, `action="/m/client-portal/layout/panel"`) || strings.Contains(body, stale) ||
		strings.Contains(body, "data-signin") {
		t.Fatalf("expired form: %d %s", w.Code, body)
	}
	for _, f := range []string{`name="op" value="hide"`, `name="panel" value="filters"`, `name="page" value="inbox"`, `name="_retried" value="1"`} {
		if !strings.Contains(body, f) {
			t.Fatalf("the expired form lost %s", f)
		}
	}
	if n := g.core.count(); n != 0 {
		t.Fatalf("the core got %d layout calls for an expired form", n)
	}
	again := layoutFormValues(g.staff)
	again.Set(retriedField, "1")
	w = g.postLayoutForm("/layout/panel", again, "")
	if w.Code != http.StatusSeeOther || g.core.count() != 1 {
		t.Fatalf("sent again: %d %s", w.Code, w.Body)
	}
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "context="+g.staff) || strings.Contains(loc, "context=old") {
		t.Fatalf("back address after the fresh token: %s", loc)
	}
	again.Set("context", stale)
	w = g.postLayoutForm("/layout/panel", again, "")
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "data-signin") || strings.Contains(w.Body.String(), "expired-resubmit") {
		t.Fatalf("second refusal: %d %s", w.Code, w.Body)
	}
}

// A core that fails while checking the context token is an outage, not a refused
// token: the endpoints answer core_unavailable, never 401.
func TestLayoutAPIVerifyOutage(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(core.Close)
	h := New(Config{Core: core.URL, Token: runtimeToken(t)}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/layouts/inbox", nil)
	req.Header.Set(contextHeader, runtimeToken(t))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var out apiError
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code == http.StatusUnauthorized || out.Code != "core_unavailable" {
		t.Fatalf("verify outage: %d %s", w.Code, w.Body)
	}
}

// The layout endpoints that change something list the Idempotency-Key header, and the
// standard setup id is documented.
func TestLayoutOpenAPIHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	New(Config{}).Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/openapi.json", nil))
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct{ Name, In string } `json:"parameters"`
			Summary    string                      `json:"summary"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	for path, ops := range doc.Paths {
		if !strings.HasPrefix(path, "/api/layouts/") {
			continue
		}
		for method, op := range ops {
			has := false
			for _, p := range op.Parameters {
				has = has || (p.In == "header" && p.Name == "Idempotency-Key")
			}
			if has != (method != "get") {
				t.Fatalf("%s %s: Idempotency-Key listed %v", method, path, has)
			}
		}
	}
	if s := doc.Paths["/api/layouts/{page}/setups/{setup_id}/apply"]["post"].Summary; !strings.Contains(s, string(modulekit.LayoutStandard)) {
		t.Fatalf("apply summary: %s", s)
	}
}

// The New message page links the core's stylesheet too: its form swaps in the arranged
// conversation with HTMX, which keeps the old head, so the layout styles must already
// be on the page for a two-column setup to draw in two columns.
func TestStaffPagesLinkCoreStyles(t *testing.T) {
	d := staffData{Title: "New message", V: &viewer{Token: runtimeToken(t)}, Body: map[string]any{"Matters": nil}}
	w := httptest.NewRecorder()
	render(w, http.StatusOK, "staff-new", d)
	b := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(b, `href="`+modulekit.CoreStylesheet+`"`) || !strings.Contains(b, `hx-target="body"`) {
		t.Fatalf("New message page: status %d, core stylesheet %v", w.Code, strings.Contains(b, modulekit.CoreStylesheet))
	}
	if strings.Index(b, modulekit.CoreStylesheet) > strings.Index(b, "portal.css") {
		t.Fatal("the core stylesheet must come ahead of the module's")
	}
	if usesCoreStyles(clientData{}) {
		t.Fatal("client pages don't link the core stylesheet")
	}
}

// A core that answers the layout read with no panels, or without a panel the manifest
// declares, is treated as unavailable: the screen draws every panel in the manifest's
// order with no setup bar, not an empty screen under working setup controls.
func TestLayoutIncompleteAnswer(t *testing.T) {
	inbox := layoutPages["inbox"]
	for name, panels := range map[string][]map[string]any{
		"empty":   {},
		"partial": {{"id": inbox.Panels[0].ID, "title": inbox.Panels[0].Title, "column": "main"}},
	} {
		t.Run(name, func(t *testing.T) {
			core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"page": modulekit.LayoutPageID(ID, "inbox"), "panels": panels})
			}))
			t.Cleanup(core.Close)
			s := New(Config{Core: core.URL, Token: runtimeToken(t)})
			d := staffData{Title: "Messages", V: &viewer{Token: runtimeToken(t)}, Body: map[string]any{"List": listData{}, "Matters": nil, "Filter": ThreadFilter{}}}
			sc, err := s.arrange(s.layoutView(httptest.NewRequest(http.MethodGet, "/staff/inbox", nil), "inbox", "/staff/inbox", nil, d.V), d)
			if err != nil {
				t.Fatal(err)
			}
			if sc.Arranged || sc.Bar != "" || len(sc.Main) != len(inbox.Panels) {
				t.Fatalf("arranged %v, bar %v, main panels %d, want %d", sc.Arranged, sc.Bar != "", len(sc.Main), len(inbox.Panels))
			}
		})
	}
}
