package portal

import (
	"bytes"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	clientportal "github.com/CharitonMedia/togavsu-client-portal"
	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// Staff screen layouts (PRD 8.6). The staff Messages screens listed under layout_pages
// in the manifest are drawn as panels in the viewer's order: the core keeps every
// person's arrangement and saved setups, so a paralegal and an attorney can each put
// the parts they use first. The setup bar and Customize buttons are the kit's plain
// forms; they post to /m/client-portal/layout/..., which makes the change as the
// viewer and sends the frame back to the screen. A layout changes only the order and
// what is shown; every read still goes to the core as the viewer. The client's portal
// tabs are not arranged here.

// layoutAction is the frame address the layout forms post to.
const layoutAction = "/m/" + ID + "/layout"

// LayoutWaitDefault bounds the read of the viewer's arrangement, and only that read
// (Config.LayoutWait, the serve flag -layout-wait): a core that takes the call and
// never answers must not hold the screen, so after this wait the screen draws in the
// manifest's order with no setup bar. The screen's data reads keep the request's
// context.
const LayoutWaitDefault = "3s"

// layoutWait is Config.LayoutWait, or LayoutWaitDefault when it isn't set.
func (s *Server) layoutWait() time.Duration {
	if s.c.LayoutWait > time.Duration(zero) {
		return s.c.LayoutWait
	}
	d, err := time.ParseDuration(LayoutWaitDefault)
	if err != nil {
		panic(err)
	}
	return d
}

// layoutPages are the manifest's layout_pages by id: each screen's panels in the order
// the screen draws them before anyone arranges it.
var layoutPages = func() map[string]modulekit.LayoutPage {
	files, err := clientportal.Files()
	if err != nil {
		panic(err)
	}
	m, err := modulekit.ParseManifest(files[clientportal.ManifestFile])
	if err != nil {
		panic(err)
	}
	out := map[string]modulekit.LayoutPage{}
	for _, p := range m.LayoutPages {
		out[p.ID] = p
	}
	return out
}()

func (s *Server) layoutClient() modulekit.LayoutClient {
	return modulekit.LayoutClient{Core: s.c.Core, Token: s.c.Token, Module: ID, HTTP: s.c.HTTP}
}

// standardView is page as the manifest declares it, with no setup bar: what a screen
// draws when the core can't give the viewer's arrangement, so the screen still works.
func standardView(page string) modulekit.LayoutView {
	lp := layoutPages[page]
	a := modulekit.LayoutArrangement{Page: modulekit.LayoutPageID(ID, page), Title: lp.Title}
	for _, p := range lp.Panels {
		col := "main"
		if p.Side {
			col = "side"
		}
		a.Panels = append(a.Panels, modulekit.LayoutPanel{ID: p.ID, Title: p.Title, Tab: p.Tab, Column: col, Side: p.Side, Hidden: p.Hidden})
	}
	return modulekit.LayoutView{Page: page, Arrangement: a}
}

// screen is an arranged staff page: the setup bar, the shown panels of each column in
// the viewer's order with their bodies drawn, and the Customize list of hidden panels.
type screen struct {
	Page     string
	Arranged bool
	Top      template.HTML
	Bar      template.HTML
	Main     []screenPanel
	Side     []screenPanel
	Hidden   template.HTML
}

type screenPanel struct {
	ID, Title string
	Buttons   template.HTML
	Body      template.HTML
}

// arranged draws a staff layout page. Each shown panel's body is the template
// "<page>.<panel>" run with d; layoutView says what path and params are.
func (s *Server) arranged(w http.ResponseWriter, r *http.Request, status int, page, path string, params url.Values, d staffData) {
	s.arrangedAs(w, r, status, s.layoutView(r, page, path, params, d.V), d)
}

// arrangedAs draws a staff layout page from a layout the caller already resolved, so a
// screen can check which panels are shown before it loads (or marks read) their data.
func (s *Server) arrangedAs(w http.ResponseWriter, r *http.Request, status int, lv screenLayout, d staffData) {
	sc, err := s.arrange(lv, d)
	if err != nil {
		s.c.Log("client-portal: page %s: %v", lv.Page, err)
		http.Error(w, "the page could not be drawn", http.StatusInternalServerError)
		return
	}
	d.Screen = sc
	s.staffRender(w, status, "staff-screen", d)
}

// screenLayout is the viewer's arrangement of one staff page. Arranged is false when
// the core couldn't give it, and the page then draws as the manifest declares it.
type screenLayout struct {
	modulekit.LayoutView
	Arranged bool
}

// layoutView reads the viewer's arrangement of page. path is the screen's GET address
// in the frame (without /m/client-portal), with params: a page redrawn after a form
// post still returns its layout forms to the screen, not to the post's address.
func (s *Server) layoutView(r *http.Request, page, path string, params url.Values, v *viewer) screenLayout {
	q := url.Values{}
	for k, vs := range params {
		q[k] = vs
	}
	if v != nil {
		q.Set(modulekit.ContextParam, v.Token)
	}
	for _, k := range []string{modulekit.EditParam, modulekit.NoticeParam} {
		if val := r.URL.Query().Get(k); val != "" {
			q.Set(k, val)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.layoutWait())
	defer cancel()
	at := r.Clone(ctx)
	at.URL = &url.URL{Path: path, RawQuery: q.Encode()}
	lv, err := modulekit.LayoutViewFor(at, s.layoutClient(), page, layoutAction)
	if err != nil || !completeLayout(page, lv.Arrangement) {
		return screenLayout{LayoutView: standardView(page)}
	}
	return screenLayout{LayoutView: lv, Arranged: true}
}

// completeLayout reports whether the core's answer names every panel the manifest
// declares for page. An answer with no panels, or one missing a panel, would draw an
// empty or partial screen under a working setup bar, so it is treated like a core
// that didn't answer and the screen draws in the manifest's order.
func completeLayout(page string, a modulekit.LayoutArrangement) bool {
	got := map[string]bool{}
	for _, p := range a.Panels {
		got[p.ID] = true
	}
	for _, p := range layoutPages[page].Panels {
		if !got[p.ID] {
			return false
		}
	}
	// The manifest declares at least one panel per page, so a full match is never empty.
	return true
}

func (s *Server) arrange(lv screenLayout, d staffData) (*screen, error) {
	page := lv.Page
	sc := &screen{Page: page, Arranged: lv.Arranged}
	var top bytes.Buffer
	if err := pages.ExecuteTemplate(&top, page+".top", d); err != nil {
		return nil, err
	}
	sc.Top = template.HTML(top.String())
	// Draw each shown panel's body first. A panel whose body is empty this time (it has
	// nothing to show for this item) is left out of the columns, and out of the view the
	// Customize buttons are worked out from, so Move up and Move down only step past
	// panels the person can see.
	bodies := map[string]template.HTML{}
	for _, p := range lv.Arrangement.Panels {
		if p.Hidden {
			continue
		}
		var buf bytes.Buffer
		if err := pages.ExecuteTemplate(&buf, page+"."+p.ID, d); err != nil {
			return nil, err
		}
		if strings.TrimSpace(buf.String()) != "" {
			bodies[p.ID] = template.HTML(buf.String())
		}
	}
	drawn := lv.LayoutView
	drawn.Arrangement.Panels = nil
	for _, p := range lv.Arrangement.Panels {
		if _, ok := bodies[p.ID]; ok || p.Hidden {
			drawn.Arrangement.Panels = append(drawn.Arrangement.Panels, p)
		}
	}
	if lv.Arranged {
		sc.Bar, sc.Hidden = drawn.Bar(), drawn.HiddenPanels("")
	}
	for _, side := range []bool{false, true} {
		for _, p := range drawn.Column("", side) {
			sp := screenPanel{ID: p.ID, Title: p.Title, Buttons: drawn.Buttons(p.ID), Body: bodies[p.ID]}
			if side {
				sc.Side = append(sc.Side, sp)
			} else {
				sc.Main = append(sc.Main, sp)
			}
		}
	}
	return sc, nil
}

// layoutForms serves the setup bar's and Customize buttons' forms for firm users. It
// sends the frame back with the form's context token, which the page keeps fresh, in
// place of the one the screen was opened with.
func (s *Server) layoutForms() http.HandlerFunc {
	kit := modulekit.LayoutFormHandler(s.layoutClient())
	return s.staffPage(func(w http.ResponseWriter, r *http.Request, v *viewer) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "the form could not be read", http.StatusBadRequest)
			return
		}
		// One viewer per request: the change is made with the token the guard checked.
		// A form whose context differs from it (a header or address naming someone
		// else) is refused.
		if posted := r.PostForm.Get(modulekit.ContextParam); posted == "" {
			r.PostForm.Set(modulekit.ContextParam, v.Token)
		} else if posted != v.Token {
			renderMessage(w, http.StatusForbidden, "This form doesn't match your session. Reload the page and try again.")
			return
		}
		if back, err := url.Parse(r.PostForm.Get("back")); err == nil && back.Path != "" {
			bq := back.Query()
			bq.Set(modulekit.ContextParam, r.PostForm.Get(modulekit.ContextParam))
			back.RawQuery = bq.Encode()
			r.PostForm.Set("back", back.String())
		}
		kit.ServeHTTP(w, r)
	})
}

// usesCoreStyles reports whether a page's head links the core's stylesheet ahead of
// the module's. Every staff page links it, not only the arranged ones: a staff form
// that posts with HTMX (New message, Retract) swaps in the arranged conversation
// without its head, so the page it came from must already have the layout styles or
// a two-column setup would draw as one stacked column.
func usesCoreStyles(d any) bool {
	_, ok := d.(staffData)
	return ok
}
