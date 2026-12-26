package portal_test

import (
	"net/http"
	"testing"
)

// E04 · Connect portal follow-up actions to intake revisions: the portal's side of
// the handoff, against the fake core.
//
// The traced handoff: staff "Request details" in the intake module (POST
// /api/matters/{matter_id}/request-details) saves a note on the matter and emails
// the client's contacts a link to /portal/intake/questionnaire. The core resolves
// that address to intake's published client tab (CORE-10) and frames the intake
// page with a fresh intake context token on every visit — the acceptance suite
// proves that on the real core. The intake module owns the questionnaire and the
// pending-details prompt on its own page (E03); the portal's part is the
// destination: every client page renders intake's tab link from
// GET /api/v1/nav/client-context (CORE-10), and hides it — with nothing else
// lost — when intake is not configured or the core's nav read fails. The portal
// stores nothing about intake's requests, so a request clearing on resubmission
// cannot hide a portal item.

// intakeNav is the row the core's client-context answers for intake's published
// questionnaire tab (package/togavsu-module.yaml in CharitonMedia/togavsu-intake).
var intakeNav = []map[string]any{{"module_id": "intake", "tab_id": "questionnaire", "title": "Your questionnaire"}}

func TestIntakeNavHandoff(t *testing.T) {
	e := newEnv(t)
	pages := []string{"home", "documents", "invoices", "messages", "account"}

	t.Run("intake absent", func(t *testing.T) {
		// Unconfigured intake: every client page loads and none links to it. The
		// core lists no intake tab, so the portal has nothing to draw.
		for _, page := range pages {
			r := e.get("/client/"+page, e.tok(e.casey))
			want(t, r, http.StatusOK)
			lacks(t, r.Body, "/portal/intake/")
		}
	})

	t.Run("intake configured", func(t *testing.T) {
		e.fc.OtherNav = intakeNav
		defer func() { e.fc.OtherNav = nil }()
		for _, page := range pages {
			r := e.get("/client/"+page, e.tok(e.casey))
			want(t, r, http.StatusOK)
			// The destination the staff request-details email points at, on every
			// client page, beside the portal's own tabs.
			has(t, r.Body, `href="/portal/intake/questionnaire"`, ">Your questionnaire<")
			has(t, r.Body, ">Dashboard<", ">Documents<", ">Invoices<", ">Messages<", ">Account<")
		}
		// A fresh session sees the same link: it is read from the core per
		// request, never kept in the portal.
		fresh := e.tok(e.casey)
		r := e.get("/client/home", fresh)
		want(t, r, http.StatusOK)
		has(t, r.Body, `href="/portal/intake/questionnaire"`)
	})

	t.Run("another module's tab beside intake", func(t *testing.T) {
		// Two modules' tabs render side by side, in the core's order: one
		// module's presence says nothing about the others.
		e.fc.OtherNav = append(append([]map[string]any{}, intakeNav...),
			map[string]any{"module_id": "billing-portal", "tab_id": "bills", "title": "Bills"})
		defer func() { e.fc.OtherNav = nil }()
		r := e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		has(t, r.Body, `href="/portal/intake/questionnaire"`, `href="/portal/billing-portal/bills"`, ">Bills<")
	})

	t.Run("core nav unavailable", func(t *testing.T) {
		// A failing nav read hides other modules' tabs and nothing else: the
		// portal's own pages and tabs still render, with no error page.
		e.fc.OtherNav = intakeNav
		e.fc.NavFails = true
		defer func() { e.fc.OtherNav = nil; e.fc.NavFails = false }()
		for _, page := range pages {
			r := e.get("/client/"+page, e.tok(e.casey))
			want(t, r, http.StatusOK)
			lacks(t, r.Body, "/portal/intake/", "/portal/billing-portal/", "core_unavailable")
			has(t, r.Body, ">Dashboard<", ">Documents<", ">Account<")
		}
	})
}
