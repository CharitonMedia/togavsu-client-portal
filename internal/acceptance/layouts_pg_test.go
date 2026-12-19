package acceptance_test

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

var panelOrder = regexp.MustCompile(`data-panel="([a-z-]+)"`)

// panels lists the panels a screen draws, in order.
func panels(body string) []string {
	var out []string
	for _, m := range panelOrder.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return out
}

// The staff Messages screens are arranged per person on the real core (PRD 8.6): the
// core lists each page, a screen draws the standard order with the setup bar, a staff
// member's Customize click moves or hides a panel on that person's screen only, an
// agent reads the arrangement through the core's layout API, and Reset puts it back.
func TestStaffScreenLayouts(t *testing.T) {
	e := newEnv(t)
	list := e.c.As(sam).Must(http.StatusOK, "GET", "/api/v1/layout-pages", nil)
	for _, page := range []string{"inbox", "thread", "matter"} {
		if !strings.Contains(list.Body, `"`+modulekit.LayoutPageID(ID, page)+`"`) {
			t.Fatalf("layout-pages doesn't list %s: %s", page, list.Body)
		}
	}

	tok := e.tok(sam)
	r := e.get("/staff/inbox", tok)
	want(t, r, http.StatusOK)
	if got := panels(r.Body); !slices.Equal(got, []string{"filters", "actions", "threads"}) {
		t.Fatalf("standard order: %v", got)
	}
	has(t, r.Body, `id="page-setups"`, `id="edit-layout"`, `href="`+modulekit.CoreStylesheet+`"`, "<h1>Messages</h1>")
	edit := e.get("/staff/inbox?edit=1", tok)
	has(t, edit.Body, `action="/m/client-portal/layout/panel"`, `id="hidden-panels"`)

	back := "/m/client-portal/staff/inbox?context=" + runtimePassword(t)
	move := url.Values{"context": {tok}, "page": {"inbox"}, "back": {back}, "panel": {"threads"}, "op": {modulekit.PanelUp}, "past": {"actions"}, "edit": {"1"}}
	res := e.postForm("/layout/panel", tok, move)
	if loc := res.Header.Get("Location"); res.Code != http.StatusSeeOther || !strings.Contains(loc, "context="+url.QueryEscape(tok)) || !strings.Contains(loc, "edit=1") {
		t.Fatalf("move: %d %q", res.Code, loc)
	}
	if got := panels(e.get("/staff/inbox", tok).Body); !slices.Equal(got, []string{"filters", "threads", "actions"}) {
		t.Fatalf("after Move up: %v", got)
	}
	hide := url.Values{"context": {tok}, "page": {"inbox"}, "back": {back}, "panel": {"filters"}, "op": {modulekit.PanelHide}}
	want(t, e.postForm("/layout/panel", tok, hide), http.StatusSeeOther)
	if got := panels(e.get("/staff/inbox", tok).Body); !slices.Equal(got, []string{"threads", "actions"}) {
		t.Fatalf("after Hide: %v", got)
	}

	// The attorney's inbox is untouched: an arrangement is one person's.
	if got := panels(e.get("/staff/inbox", e.tok(avery)).Body); !slices.Equal(got, []string{"filters", "actions", "threads"}) {
		t.Fatalf("the attorney's order changed: %v", got)
	}
	// An agent reads the staff member's arrangement through the core.
	me := e.c.As(sam).Must(http.StatusOK, "GET", "/api/v1/me/layout?page="+url.QueryEscape(modulekit.LayoutPageID(ID, "inbox")), nil)
	if !strings.Contains(me.Body, `"threads"`) {
		t.Fatalf("me/layout: %s", me.Body)
	}
	reset := url.Values{"context": {tok}, "page": {"inbox"}, "back": {back}, "setup_id": {string(modulekit.LayoutStandard)}}
	want(t, e.postForm("/layout/reset", tok, reset), http.StatusSeeOther)
	if got := panels(e.get("/staff/inbox", tok).Body); !slices.Equal(got, []string{"filters", "actions", "threads"}) {
		t.Fatalf("after Reset: %v", got)
	}

	// The matter tab and a conversation draw their panels; a reply redraws the
	// conversation with layout forms that return to the conversation, not the post.
	mtok := e.tok(sam, e.m1)
	if got := panels(e.get("/staff/matter-messages", mtok).Body); !slices.Equal(got, []string{"threads", "new"}) {
		t.Fatalf("matter tab: %v", got)
	}
	th, _ := e.startThread(sam, e.m1, e.cCasey, "Layout check", "Hello from the firm.")
	r = e.get("/staff/thread/"+th.ID, tok)
	want(t, r, http.StatusOK)
	if got := panels(r.Body); !slices.Equal(got, []string{"messages", "reply", "status"}) {
		t.Fatalf("conversation: %v", got)
	}
	r = e.postForm("/staff/threads/"+th.ID+"/messages?context="+url.QueryEscape(tok), tok, url.Values{"body": {"A second note."}})
	want(t, r, http.StatusOK)
	has(t, r.Body, `name="back" value="/m/client-portal/staff/thread/`+th.ID+`?`)

	// Only firm users reach the layout forms, like every staff page.
	ctok := e.tok(casey)
	if r := e.postForm("/layout/panel", ctok, url.Values{"context": {ctok}, "page": {"inbox"}, "panel": {"filters"}, "op": {modulekit.PanelHide}}); r.Code != http.StatusNotFound {
		t.Fatalf("a client reached the layout forms: %d", r.Code)
	}
}

// layoutJSON is the part of the core's arrangement the suite reads.
type layoutJSON struct {
	Page   string `json:"page"`
	Panels []struct {
		ID     string `json:"id"`
		Hidden bool   `json:"hidden"`
	} `json:"panels"`
	Setups []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"setups"`
}

func (l layoutJSON) hidden(panel string) bool {
	for _, p := range l.Panels {
		if p.ID == panel {
			return p.Hidden
		}
	}
	return false
}

// Agents arrange the staff screens through the module's layout endpoints on the real
// core, and a conversation opened with its Messages panel hidden leaves the client's
// messages unread for the firm until the panel is shown.
func TestLayoutAgentEndpoints(t *testing.T) {
	e := newEnv(t)
	tok := e.tok(sam)
	var l layoutJSON
	r := e.get("/api/layouts/thread", tok)
	want(t, r, http.StatusOK)
	r.json(t, &l)
	if l.Page != modulekit.LayoutPageID(ID, "thread") || len(l.Panels) != len(layoutPagePanels("thread")) || l.hidden("messages") {
		t.Fatalf("thread layout: %s", r.Body)
	}
	want(t, e.get("/api/layouts/billing", tok), http.StatusNotFound)
	want(t, e.get("/api/layouts/inbox", e.tok(casey)), http.StatusNotFound)

	th, _ := e.startThread(sam, e.m1, e.cCasey, "Hidden panel", "Please send the deed.")
	want(t, e.replyAs(casey, th.ID, "Here it is."), http.StatusCreated)
	if n := e.badge(sam); n != 1 {
		t.Fatalf("unread before: %d", n)
	}
	r = e.postJSON("/api/layouts/thread/panels/messages/hide", tok, nil)
	want(t, r, http.StatusOK)
	r.json(t, &l)
	if !l.hidden("messages") {
		t.Fatalf("after hide: %s", r.Body)
	}
	page := e.get("/staff/thread/"+th.ID, tok)
	want(t, page, http.StatusOK)
	if got := panels(page.Body); !slices.Equal(got, []string{"reply", "status"}) {
		t.Fatalf("hidden Messages panel drawn: %v", got)
	}
	if n := e.badge(sam); n != 1 {
		t.Fatalf("opening with the Messages panel hidden marked the client's message read: %d unread", n)
	}
	want(t, e.postJSON("/api/layouts/thread/panels/messages/show", tok, nil), http.StatusOK)
	want(t, e.get("/staff/thread/"+th.ID, tok), http.StatusOK)
	if n := e.badge(sam); n != 0 {
		t.Fatalf("opening with the Messages panel shown left %d unread", n)
	}

	// Saved setups: save, rename, apply, overwrite, make default, delete, reset.
	r = e.postJSON("/api/layouts/inbox/setups", tok, map[string]any{"name": "Agent view"})
	want(t, r, http.StatusOK)
	r.json(t, &l)
	if len(l.Setups) != 1 || l.Setups[0].Name != "Agent view" {
		t.Fatalf("saved: %s", r.Body)
	}
	id := l.Setups[0].ID
	if r := e.postJSON("/api/layouts/inbox/setups", tok, map[string]any{"name": "Agent view"}); r.Code != http.StatusConflict || !strings.Contains(r.Body, `"conflict"`) {
		t.Fatalf("a second setup with the same name: %d %s", r.Code, r.Body)
	}
	r = e.postJSON("/api/layouts/inbox/setups/"+id+"/rename", tok, map[string]any{"name": "Agent short"})
	want(t, r, http.StatusOK)
	r.json(t, &l)
	if len(l.Setups) != 1 || l.Setups[0].Name != "Agent short" {
		t.Fatalf("renamed: %s", r.Body)
	}
	for _, op := range []string{"apply", "overwrite", "default"} {
		want(t, e.postJSON("/api/layouts/inbox/setups/"+id+"/"+op, tok, nil), http.StatusOK)
	}
	r = e.do(http.MethodDelete, "/api/layouts/inbox/setups/"+id, tok, nil, "")
	want(t, r, http.StatusOK)
	r.json(t, &l)
	if len(l.Setups) != 0 {
		t.Fatalf("deleted: %s", r.Body)
	}
	want(t, e.postJSON("/api/layouts/inbox/reset", tok, map[string]any{}), http.StatusOK)

	// "standard", as the API documents it, opens the standard layout for apply and
	// reset, the same as the all-zero id the core lists under reset_options.
	for _, restore := range []func() resp{
		func() resp { return e.postJSON("/api/layouts/inbox/setups/standard/apply", tok, nil) },
		func() resp {
			return e.postJSON("/api/layouts/inbox/reset", tok, map[string]any{"setup_id": "standard"})
		},
		func() resp {
			return e.postJSON("/api/layouts/inbox/setups/"+string(modulekit.LayoutStandard)+"/apply", tok, nil)
		},
	} {
		r = e.postJSON("/api/layouts/inbox/panels/filters/hide", tok, nil)
		want(t, r, http.StatusOK)
		r.json(t, &l)
		if !l.hidden("filters") {
			t.Fatalf("filters not hidden: %s", r.Body)
		}
		r = restore()
		want(t, r, http.StatusOK)
		r.json(t, &l)
		if l.hidden("filters") {
			t.Fatalf("the standard layout was not opened: %s", r.Body)
		}
	}
	if r := e.postJSON("/api/layouts/inbox/setups", tok, map[string]any{"name": ""}); r.Code != http.StatusBadRequest {
		t.Fatalf("empty name: %d %s", r.Code, r.Body)
	}

	// Only an admin sets a role's starting layout; the core decides.
	if r := e.postJSON("/api/layouts/inbox/role-layout", tok, map[string]any{"role": "staff"}); r.Code != http.StatusForbidden {
		t.Fatalf("staff set a role layout: %d %s", r.Code, r.Body)
	}
	want(t, e.postJSON("/api/layouts/inbox/role-layout", e.tok(ann), map[string]any{"role": "staff"}), http.StatusOK)
}

// layoutPagePanels is each staff page's panels as the manifest declares them.
func layoutPagePanels(page string) []string {
	return map[string][]string{"inbox": {"filters", "actions", "threads"}, "thread": {"messages", "reply", "status"}, "matter": {"threads", "new"}}[page]
}

// setupsJSON is the part of the core's arrangement the setup checks read.
type setupsJSON struct {
	Panels []struct {
		ID     string `json:"id"`
		Hidden bool   `json:"hidden"`
		Side   bool   `json:"side"`
	} `json:"panels"`
	Setups     []struct{ ID, Name string } `json:"setups"`
	Current    string                      `json:"current"`
	SetupLimit int                         `json:"setup_limit"`
	CanSave    bool                        `json:"can_save"`
}

// shape is the arrangement as the screen draws it: each panel in order with its column
// and whether it is hidden.
func (l setupsJSON) shape() []string {
	var out []string
	for _, p := range l.Panels {
		out = append(out, p.ID+map[bool]string{true: ":side", false: ":main"}[p.Side]+map[bool]string{true: ":hidden", false: ""}[p.Hidden])
	}
	return out
}

// Through the module's endpoints on the real core: Reset brings back the exact
// arrangement saved as the person's default, a role's starting layout set by an admin
// is what a staff member's standard reset opens, and a save past the setup limit is
// refused with layout_limit and saves nothing.
func TestLayoutAgentSetupsRestoreAndLimit(t *testing.T) {
	e := newEnv(t)
	tok := e.tok(sam)
	read := func(r resp) setupsJSON {
		t.Helper()
		want(t, r, http.StatusOK)
		var l setupsJSON
		r.json(t, &l)
		return l
	}

	// A customized default comes back exactly.
	read(e.postJSON("/api/layouts/inbox/panels/filters/hide", tok, nil))
	mine := read(e.postJSON("/api/layouts/inbox/panels/threads/side", tok, nil)).shape()
	saved := read(e.postJSON("/api/layouts/inbox/setups", tok, map[string]any{"name": "Mine", "default": true}))
	if len(saved.Setups) != 1 || saved.Current != "Mine" {
		t.Fatalf("saved: %d setups, current %q", len(saved.Setups), saved.Current)
	}
	read(e.postJSON("/api/layouts/inbox/panels/filters/show", tok, nil))
	read(e.postJSON("/api/layouts/inbox/panels/threads/main", tok, nil))
	back := read(e.postJSON("/api/layouts/inbox/reset", tok, map[string]any{}))
	if !slices.Equal(back.shape(), mine) || back.Current != "Mine" {
		t.Fatalf("reset to the default: %v current %q, want %v", back.shape(), back.Current, mine)
	}

	// An admin's starting layout for staff is what a staff member's standard reset opens.
	admin := e.tok(ann)
	read(e.postJSON("/api/layouts/inbox/panels/actions/hide", admin, nil))
	want(t, e.postJSON("/api/layouts/inbox/role-layout", admin, map[string]any{"role": "staff"}), http.StatusOK)
	std := read(e.postJSON("/api/layouts/inbox/reset", tok, map[string]any{"setup_id": "standard"}))
	for _, p := range std.Panels {
		if want := p.ID == "actions"; p.Hidden != want || p.Side {
			t.Fatalf("staff standard reset after the admin's starting layout: %v", std.shape())
		}
	}

	// Saves up to the limit work; one more is refused and nothing is written.
	l := read(e.get("/api/layouts/inbox", tok))
	if l.SetupLimit < len(l.Setups)+1 {
		t.Fatalf("setup limit %d with %d saved", l.SetupLimit, len(l.Setups))
	}
	for i := len(l.Setups); i < l.SetupLimit; i++ {
		read(e.postJSON("/api/layouts/inbox/setups", tok, map[string]any{"name": "Setup " + string(rune('A'+i))}))
	}
	l = read(e.get("/api/layouts/inbox", tok))
	if len(l.Setups) != l.SetupLimit || l.CanSave {
		t.Fatalf("at the limit: %d setups, limit %d, can save %v", len(l.Setups), l.SetupLimit, l.CanSave)
	}
	if r := e.postJSON("/api/layouts/inbox/setups", tok, map[string]any{"name": "One too many"}); r.Code != http.StatusConflict || !strings.Contains(r.Body, `"layout_limit"`) {
		t.Fatalf("a save past the limit: status %d, layout_limit %v", r.Code, strings.Contains(r.Body, "layout_limit"))
	}
	if l = read(e.get("/api/layouts/inbox", tok)); len(l.Setups) != l.SetupLimit {
		t.Fatalf("after the refused save: %d setups, limit %d", len(l.Setups), l.SetupLimit)
	}
}
