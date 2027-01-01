package portal_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// E04 · Connect portal follow-up actions to intake revisions: the portal's side of
// the handoff, against the fake core.
//
// The portal reads pending staff detail requests from intake's published
// detail_requests view (optional scope views:intake.detail_requests:read), renders
// the "The firm asked for a few more details" alert on the Dashboard home
// screen with a direct link to /portal/intake/questionnaire?matter_id=...&send_id=...,
// and also keeps intake's navigation tab link from GET /api/v1/nav/client-context.
// When intake is unconfigured, disabled, or the optional view permission is declined,
// the portal hides the alert cleanly and every page still works.

// intakeNav is the row the core's client-context answers for intake's published
// questionnaire tab (package/togavsu-module.yaml in CharitonMedia/togavsu-intake).
var intakeNav = []map[string]any{{"module_id": "intake", "tab_id": "questionnaire", "title": "Your questionnaire"}}

func TestIntakeNavHandoff(t *testing.T) {
	e := newEnv(t)
	pages := []string{"home", "documents", "invoices", "messages", "account"}

	t.Run("intake absent", func(t *testing.T) {
		for _, page := range pages {
			r := e.get("/client/"+page, e.tok(e.casey))
			want(t, r, http.StatusOK)
			lacks(t, r.Body, "/portal/intake/", "data-intake-followups")
		}
	})

	t.Run("intake configured", func(t *testing.T) {
		e.fc.OtherNav = intakeNav
		defer func() { e.fc.OtherNav = nil }()
		for _, page := range pages {
			r := e.get("/client/"+page, e.tok(e.casey))
			want(t, r, http.StatusOK)
			if page != "home" {
				has(t, r.Body, ">Dashboard<")
				continue
			}
			has(t, r.Body, `href="/portal/intake/questionnaire"`, "Questionnaire</h2>", "Documents", "Messages</h2>", "Account</h2>")
		}
		fresh := e.tok(e.casey)
		r := e.get("/client/home", fresh)
		want(t, r, http.StatusOK)
		has(t, r.Body, `href="/portal/intake/questionnaire"`)
	})

	t.Run("another module's tab beside intake", func(t *testing.T) {
		e.fc.OtherNav = append(append([]map[string]any{}, intakeNav...),
			map[string]any{"module_id": "billing-portal", "tab_id": "bills", "title": "Bills"})
		defer func() { e.fc.OtherNav = nil }()
		r := e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		has(t, r.Body, `href="/portal/intake/questionnaire"`, `href="/portal/billing-portal/bills"`, "Bills</h2>")
	})

	t.Run("core nav unavailable", func(t *testing.T) {
		e.fc.OtherNav = intakeNav
		e.fc.NavFails = true
		defer func() { e.fc.OtherNav = nil; e.fc.NavFails = false }()
		for _, page := range pages {
			r := e.get("/client/"+page, e.tok(e.casey))
			want(t, r, http.StatusOK)
			lacks(t, r.Body, "/portal/intake/", "/portal/billing-portal/", "core_unavailable")
			if page == "home" {
				has(t, r.Body, "Messages</h2>", "Account</h2>")
			}
		}
	})
}

func TestIntakeDashboardFollowUps(t *testing.T) {
	e := newEnv(t)

	t.Run("unconfigured intake hides alert gracefully", func(t *testing.T) {
		e.fc.Intake = fakecore.Intake{}
		r := e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "data-intake-followups", "The firm asked for a few more details")

		api := e.get("/api/dashboard", e.tok(e.casey))
		want(t, api, http.StatusOK)
		var out struct {
			IntakeFollowUps []map[string]any `json:"intake_follow_ups"`
		}
		if err := json.Unmarshal([]byte(api.Body), &out); err != nil {
			t.Fatal(err)
		}
		if out.IntakeFollowUps == nil || len(out.IntakeFollowUps) != 0 {
			t.Fatalf("intake_follow_ups with intake absent = %#v, want empty slice", out.IntakeFollowUps)
		}
	})

	t.Run("declined optional permission or failing view degrades gracefully", func(t *testing.T) {
		rows := []map[string]any{{
			"request_id": "dr-1", "matter_id": e.m1.ID, "send_id": "send-1",
			"contact_id": e.cCasey.ID, "form_title": "General intake",
			"message": "ATLAS-307 Please confirm filing county", "status": "pending", "requested_at": int64(100),
		}}
		e.fc.Intake = fakecore.Intake{
			Installed:      true,
			Declined:       map[string]bool{"detail_requests": true},
			DetailRequests: rows,
		}
		r := e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "data-intake-followups", "ATLAS-307")

		e.fc.Intake = fakecore.Intake{
			Installed:      true,
			Fails:          true,
			DetailRequests: rows,
		}
		r = e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "data-intake-followups", "ATLAS-307", "core_unavailable")
		has(t, r.Body, ">Dashboard<", ">Documents<")
	})

	t.Run("dashboard renders pending follow-ups for several forms and isolates recipients", func(t *testing.T) {
		e.fc.Intake = fakecore.Intake{
			Installed: true,
			DetailRequests: []map[string]any{
				{
					"request_id": "dr-m3", "matter_id": e.m3.ID, "send_id": "send-m3",
					"contact_id": e.cCasey.ID, "form_title": "Property inventory",
					"message": "Please list account balances", "status": "pending", "requested_at": int64(200),
				},
				{
					"request_id": "dr-m1", "matter_id": e.m1.ID, "send_id": "send-m1",
					"contact_id": e.cCasey.ID, "form_title": "General intake",
					"message": "ATLAS-307 Please confirm filing county", "status": "pending", "requested_at": int64(100),
				},
				{
					"request_id": "dr-jordan", "matter_id": e.m3.ID, "send_id": "send-jordan",
					"contact_id": e.cJordan.ID, "form_title": "Co-party questionnaire",
					"message": "Jordan-only request", "status": "pending", "requested_at": int64(150),
				},
			},
		}
		defer func() { e.fc.Intake = fakecore.Intake{} }()

		// Casey with no active matter chosen sees both of Casey's pending requests,
		// never Jordan's, each linking to its own matter and questionnaire send.
		r := e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		has(t, r.Body,
			"data-intake-followups",
			"The firm asked for a few more details",
			"General intake",
			"ATLAS-307 Please confirm filing county",
			`href="/portal/intake/questionnaire?matter_id=`+e.m1.ID+`&amp;send_id=send-m1"`,
			"Property inventory",
			"Please list account balances",
			`href="/portal/intake/questionnaire?matter_id=`+e.m3.ID+`&amp;send_id=send-m3"`,
		)
		lacks(t, r.Body, "Jordan-only request", "send-jordan")

		// Survives a fresh session token.
		fresh := e.get("/client/home", e.tok(e.casey))
		want(t, fresh, http.StatusOK)
		has(t, fresh.Body, "ATLAS-307 Please confirm filing county", "send-m1", "send-m3")

		// JSON API exposes the same ordered list with direct links.
		api := e.get("/api/dashboard", e.tok(e.casey))
		want(t, api, http.StatusOK)
		var out struct {
			IntakeFollowUps []struct {
				RequestID string `json:"request_id"`
				MatterID  string `json:"matter_id"`
				SendID    string `json:"send_id"`
				FormTitle string `json:"form_title"`
				Message   string `json:"message"`
				Link      string `json:"questionnaire_link"`
			} `json:"intake_follow_ups"`
		}
		if err := json.Unmarshal([]byte(api.Body), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.IntakeFollowUps) != 2 {
			t.Fatalf("intake_follow_ups len = %d, want 2: %+v", len(out.IntakeFollowUps), out.IntakeFollowUps)
		}
		if out.IntakeFollowUps[0].RequestID != "dr-m1" || out.IntakeFollowUps[0].Link != "/portal/intake/questionnaire?matter_id="+e.m1.ID+"&send_id=send-m1" {
			t.Errorf("first follow-up = %+v", out.IntakeFollowUps[0])
		}
		if out.IntakeFollowUps[1].RequestID != "dr-m3" || out.IntakeFollowUps[1].Link != "/portal/intake/questionnaire?matter_id="+e.m3.ID+"&send_id=send-m3" {
			t.Errorf("second follow-up = %+v", out.IntakeFollowUps[1])
		}

		// Jordan sees Jordan's request and not Casey's.
		jr := e.get("/client/home", e.tok(e.jordan))
		want(t, jr, http.StatusOK)
		has(t, jr.Body, "Jordan-only request", "send-jordan")
		lacks(t, jr.Body, "ATLAS-307", "send-m1", "send-m3")
	})

	t.Run("resubmission clears one action without hiding another pending item", func(t *testing.T) {
		e.fc.Provider = fakecore.Provider{
			Installed: true,
			Signatures: []map[string]any{{
				"file_id": e.f1Shared.ID, "signing_request_id": "sr-keep",
				"matter_id": e.m1.ID, "signer_contact_id": e.cCasey.ID, "status": "awaiting_client",
			}},
		}
		req1 := map[string]any{
			"request_id": "dr-1", "matter_id": e.m1.ID, "send_id": "send-1",
			"contact_id": e.cCasey.ID, "form_title": "General intake",
			"message": "ATLAS-307 Please confirm filing county", "status": "pending", "requested_at": int64(100),
		}
		req2 := map[string]any{
			"request_id": "dr-2", "matter_id": e.m1.ID, "send_id": "send-2",
			"contact_id": e.cCasey.ID, "form_title": "Financial affidavit",
			"message": "Please attach last pay stub", "status": "pending", "requested_at": int64(200),
		}
		e.fc.Intake = fakecore.Intake{Installed: true, DetailRequests: []map[string]any{req1, req2}}
		defer func() {
			e.fc.Provider = fakecore.Provider{}
			e.fc.Intake = fakecore.Intake{}
		}()

		r := e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		has(t, r.Body, "ATLAS-307 Please confirm filing county", "Please attach last pay stub", "Waiting for your signature", "sr-keep")

		// Resubmit req1: clears req1 while req2 and the signature item remain visible.
		req1["status"] = "resolved"
		r = e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "ATLAS-307 Please confirm filing county", "send-1")
		has(t, r.Body, "data-intake-followups", "Please attach last pay stub", "send-2", "Waiting for your signature", "sr-keep")

		// Resubmit req2: banner disappears completely, signature item still stays.
		req2["status"] = "resolved"
		r = e.get("/client/home", e.tok(e.casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "data-intake-followups", "Please attach last pay stub", "send-2")
		has(t, r.Body, "Waiting for your signature", "sr-keep")
	})
}
