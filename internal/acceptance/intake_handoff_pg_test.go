package acceptance_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// E04 · Connect portal follow-up actions to intake revisions: the end-to-end
// Dashboard follow-up alert and questionnaire handoff on the real composed core.
//
// Intake publishes the detail_requests view (record: matter, key: matter_id) and
// the questionnaire client tab taking [matter_id, send_id]. The portal reads that
// view with its optional views:intake.detail_requests:read permission, renders the
// "Action needed: staff requested more details" alert right on the Dashboard home
// screen with a direct link to the exact questionnaire, clears each item once
// resolved without hiding other pending actions, degrades gracefully when intake
// is absent, and stores no copy of intake requests in its own schema.

const intakeFixture = "intake"

// frameContext pulls the context token out of a frame's src, the way a browser
// reads it before loading the page.
var frameContext = regexp.MustCompile(`context=([A-Za-z0-9._-]+)`)

// intakeStandIn answers the fixture's client questionnaire page, echoing both the
// matter_id and send_id forwarded by the core from the portal's Dashboard link.
func intakeStandIn() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Your questionnaire</title></head>` +
			`<body><h1>Your questionnaire</h1><p data-page="questionnaire" data-matter="` + html.EscapeString(r.URL.Query().Get("matter_id")) +
			`" data-send="` + html.EscapeString(r.URL.Query().Get("send_id")) + `">Open questionnaires</p></body></html>`))
	})
}

// installIntake installs the intake stand-in (testdata/intake) signed with its own
// trusted key, the way installProvider installs the lawpay-docuseal fixture.
func (e *env) installIntake() *sql.DB {
	e.t.Helper()
	files, err := modulekit.ReadDir("testdata/intake")
	if err != nil {
		e.t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		e.t.Fatal(err)
	}
	signed, _, err := modulekit.BuildInstallable(priv, files)
	if err != nil {
		e.t.Fatal(err)
	}
	e.c.Handle(intakeFixture, intakeStandIn())
	e.c.TrustKey("Intake fixture key", pub)
	e.c.Install(signed)
	e.c.ApproveAll(intakeFixture)
	return e.c.ModuleDB(intakeFixture)
}

func TestIntakeFollowUpHandoff(t *testing.T) {
	e := newEnv(t)
	pages := []string{"/client/home", "/client/documents", "/client/invoices", "/client/messages", "/client/account"}

	t.Run("unconfigured intake is handled gracefully", func(t *testing.T) {
		for _, path := range pages {
			r := e.get(path, e.tok(casey))
			want(t, r, http.StatusOK)
			lacks(t, r.Body, "/portal/intake/", "data-intake-followups")
		}
		nav := e.coreGet("/api/v1/nav/client-context", e.tok(casey))
		if nav.Code != http.StatusOK || strings.Contains(nav.Body, "intake") {
			t.Errorf("the core's client-context nav with intake absent: %d %s", nav.Code, nav.Body)
		}
		if r := e.c.As(casey).Do("GET", "/portal/intake/questionnaire", nil); r.Code != http.StatusNotFound {
			t.Errorf("the deep link with intake absent = %d", r.Code)
		}
	})

	intakeDB := e.installIntake()
	execIntake := func(q string, args ...any) {
		t.Helper()
		if _, err := intakeDB.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("the destination tab shows on every client page", func(t *testing.T) {
		for _, path := range pages {
			r := e.get(path, e.tok(casey))
			want(t, r, http.StatusOK)
			has(t, r.Body, `href="/portal/intake/questionnaire"`, ">Your questionnaire<")
			lacks(t, r.Body, "data-intake-followups")
		}
		nav := e.coreGet("/api/v1/nav/client-context", e.tok(casey))
		if nav.Code != http.StatusOK || !strings.Contains(nav.Body, `"intake"`) {
			t.Errorf("the core's client-context nav with intake installed: %d %s", nav.Code, nav.Body)
		}
	})

	t.Run("portal home shows pending follow-up alerts for several forms and opens the intended questionnaire across fresh sessions", func(t *testing.T) {
		// Seed two pending intake detail requests for Casey across matters/forms,
		// plus one for Jordan on shared matter M3 (must stay hidden from Casey).
		execIntake(`INSERT INTO detail_requests_rows (request_id, matter_id, send_id, contact_id, form_title, message, status, requested_at) VALUES
			('dr-m1', $1, 'send-m1-general', $2, 'General intake', 'ATLAS-307 Please confirm filing county', 'pending', 100),
			('dr-m3', $3, 'send-m3-assets', $2, 'Asset schedule', 'Please confirm parcel number', 'pending', 200),
			('dr-jordan', $3, 'send-m3-jordan', $4, 'Co-party intake', 'Jordan-only request', 'pending', 150)`,
			e.m1, e.cCasey, e.m3, e.cJordan)

		// Verify the real core serves the view to client-portal with Casey's token.
		vr := e.coreGet("/api/v1/modules/"+intakeFixture+"/views/detail_requests?record_id="+e.m1+"&record_id="+e.m3, e.tok(casey))
		if vr.Code != http.StatusOK || !strings.Contains(vr.Body, "dr-m1") {
			t.Fatalf("detail_requests view through core for Casey = %d %s", vr.Code, vr.Body)
		}

		// Portal Dashboard renders both of Casey's pending actions, not Jordan's.
		home := e.get("/client/home", e.tok(casey))
		want(t, home, http.StatusOK)
		has(t, home.Body,
			"data-intake-followups",
			"Action needed: staff requested more details",
			"General intake",
			"ATLAS-307 Please confirm filing county",
			`href="/portal/intake/questionnaire?matter_id=`+e.m1+`&amp;send_id=send-m1-general"`,
			"Asset schedule",
			"Please confirm parcel number",
			`href="/portal/intake/questionnaire?matter_id=`+e.m3+`&amp;send_id=send-m3-assets"`,
		)
		lacks(t, home.Body, "Jordan-only request", "send-m3-jordan")

		// Dashboard JSON API returns the exact follow-up items and links.
		api := e.get("/api/dashboard", e.tok(casey))
		want(t, api, http.StatusOK)
		var dash struct {
			IntakeFollowUps []struct {
				RequestID string `json:"request_id"`
				MatterID  string `json:"matter_id"`
				SendID    string `json:"send_id"`
				Link      string `json:"questionnaire_link"`
			} `json:"intake_follow_ups"`
		}
		if err := json.Unmarshal([]byte(api.Body), &dash); err != nil {
			t.Fatal(err)
		}
		if len(dash.IntakeFollowUps) != 2 {
			t.Fatalf("dashboard intake_follow_ups = %+v, want 2 items", dash.IntakeFollowUps)
		}

		// Opening the exact Dashboard link frames the intended questionnaire with
		// BOTH matter_id and send_id forwarded, and mints a fresh context token on
		// every visit (surviving a fresh session).
		first := e.c.As(casey).Do("GET", dash.IntakeFollowUps[0].Link, nil)
		if first.Code != http.StatusOK {
			t.Fatalf("opening Dashboard link %s = %d %s", dash.IntakeFollowUps[0].Link, first.Code, first.Body)
		}
		has(t, first.Body, "/m/intake/client/questionnaire", "matter_id="+e.m1, "send_id=send-m1-general")

		second := e.c.As(casey).Do("GET", dash.IntakeFollowUps[0].Link, nil)
		if second.Code != http.StatusOK {
			t.Fatalf("second visit to %s = %d", dash.IntakeFollowUps[0].Link, second.Code)
		}
		t1, t2 := frameContext.FindStringSubmatch(first.Body), frameContext.FindStringSubmatch(second.Body)
		if len(t1) < 2 || len(t2) < 2 || t1[1] == t2[1] {
			t.Errorf("the deep link reused its context token: %s %s", first.Body, second.Body)
		}

		// Opening the second Dashboard link opens the second form on M3.
		m3Res := e.c.As(casey).Do("GET", dash.IntakeFollowUps[1].Link, nil)
		if m3Res.Code != http.StatusOK {
			t.Fatalf("opening second Dashboard link %s = %d", dash.IntakeFollowUps[1].Link, m3Res.Code)
		}
		has(t, m3Res.Body, "/m/intake/client/questionnaire", "matter_id="+e.m3, "send_id=send-m3-assets")

		// Jordan sees Jordan's own Dashboard alert, not Casey's; Drew cannot open Casey's link.
		jordanHome := e.get("/client/home", e.tok(jordan))
		want(t, jordanHome, http.StatusOK)
		has(t, jordanHome.Body, "Jordan-only request", "send-m3-jordan")
		lacks(t, jordanHome.Body, "ATLAS-307", "send-m1-general")
		if r := e.c.As(drew).Do("GET", dash.IntakeFollowUps[0].Link, nil); r.Code != http.StatusNotFound {
			t.Errorf("Drew's deep link for Casey's M1 = %d", r.Code)
		}
	})

	t.Run("resubmission clears the action without hiding another pending item", func(t *testing.T) {
		sigDB := e.installProvider()
		if _, err := sigDB.Exec(`INSERT INTO signature_requests_rows (signing_request_id, file_id, matter_id, signer_contact_id, status) VALUES ('sr-e04', $1, $2, $3, 'awaiting_client')`,
			e.f1Shared, e.m1, e.cCasey); err != nil {
			t.Fatal(err)
		}
		// Add a second pending intake request on M1 so we test clearing one of two on
		// the same active matter alongside a pending signature.
		execIntake(`INSERT INTO detail_requests_rows (request_id, matter_id, send_id, contact_id, form_title, message, status, requested_at) VALUES
			('dr-m1-second', $1, 'send-m1-financial', $2, 'Financial affidavit', 'Please upload latest statement', 'pending', 250)`,
			e.m1, e.cCasey)

		e.setActive(casey, e.m1)
		r := e.get("/client/home", e.tok(casey))
		want(t, r, http.StatusOK)
		has(t, r.Body,
			"ATLAS-307 Please confirm filing county",
			"Please upload latest statement",
			"Waiting for your signature",
			"signing_request_id=sr-e04",
		)

		// Resubmission resolves dr-m1: clears dr-m1 without hiding dr-m1-second or sr-e04.
		execIntake(`UPDATE detail_requests_rows SET status = 'resolved' WHERE request_id = 'dr-m1'`)
		r = e.get("/client/home", e.tok(casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "ATLAS-307 Please confirm filing county", "send-m1-general")
		has(t, r.Body,
			"data-intake-followups",
			"Please upload latest statement",
			"send-m1-financial",
			"Waiting for your signature",
			"signing_request_id=sr-e04",
		)

		// Resolving the remaining intake item hides the intake banner while keeping sr-e04.
		execIntake(`UPDATE detail_requests_rows SET status = 'resolved' WHERE request_id = 'dr-m1-second'`)
		r = e.get("/client/home", e.tok(casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "data-intake-followups", "Please upload latest statement")
		has(t, r.Body, "Waiting for your signature", "signing_request_id=sr-e04", `href="/portal/intake/questionnaire"`)

		// Uninstalling intake hides intake cleanly while keeping signature requests intact.
		e.c.Uninstall(intakeFixture, false)
		r = e.get("/client/home", e.tok(casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "/portal/intake/", "data-intake-followups")
		has(t, r.Body, "Waiting for your signature", "signing_request_id=sr-e04")
		if r := e.c.As(casey).Do("GET", "/portal/intake/questionnaire", nil); r.Code != http.StatusNotFound {
			t.Errorf("the deep link after intake left = %d", r.Code)
		}
	})

	t.Run("the portal stores no intake requests", func(t *testing.T) {
		mdb := e.c.ModuleDB(ID)
		rows, err := mdb.Query(`SELECT table_name FROM information_schema.tables WHERE table_schema = 'mod_client_portal'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		banned := []string{"request", "form", "send", "answer", "questionnaire", "intake", "detail"}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			for _, b := range banned {
				if strings.Contains(name, b) {
					t.Errorf("the portal stores %q: intake's requests belong to intake", name)
				}
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	})
}
