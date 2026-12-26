package acceptance_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// E04 · Connect portal follow-up actions to intake revisions: the handoff on the
// real composed core.
//
// The traced handoff: staff "Request details" in intake (POST
// /api/matters/{matter_id}/request-details) saves a note on the matter and emails
// the client's contacts a link to /portal/intake/questionnaire. The core resolves
// that address to intake's published client tab (CORE-10) and frames the intake
// page with a fresh intake context token on every visit. Intake owns the
// questionnaire and the pending-details prompt on that page (E03); the portal's
// part is the destination: its client pages render intake's tab link from the
// core's client-context nav, and hide it — with nothing else lost — when intake
// is not installed. The portal stores nothing about intake's requests, so a
// request clearing on resubmission cannot hide a portal item.

const intakeFixture = "intake"

// frameContext pulls the context token out of a frame's src, the way a browser
// reads it before loading the page.
var frameContext = regexp.MustCompile(`context=([A-Za-z0-9._-]+)`)

// intakeStandIn answers the fixture's one page: a stand-in for intake's
// /client/questionnaire, echoing the matter_id the core forwarded. The
// requested-details prompt itself is intake's (E03); the fixture only proves the
// handoff lands on the intended questionnaire.
func intakeStandIn() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Your questionnaire</title></head>` +
			`<body><h1>Your questionnaire</h1><p data-page="questionnaire" data-matter="` + html.EscapeString(r.URL.Query().Get("matter_id")) + `">Open questionnaires</p></body></html>`))
	})
}

// installIntake installs the intake stand-in (testdata/intake) signed with its own
// trusted key, the way installProvider installs the lawpay-docuseal fixture.
func (e *env) installIntake() {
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
}

func TestIntakeFollowUpHandoff(t *testing.T) {
	e := newEnv(t)
	// Casey is a client party on M1, M3 and M4: a linked client with several
	// matters behind the questionnaire sends.
	pages := []string{"/client/home", "/client/documents", "/client/invoices", "/client/messages", "/client/account"}

	t.Run("unconfigured intake is handled gracefully", func(t *testing.T) {
		// Every client page loads and none links to intake; the core's nav lists
		// no intake tab; and the deep link the request-details email sends 404s
		// because the module is not installed — a link the portal never shows.
		for _, path := range pages {
			r := e.get(path, e.tok(casey))
			want(t, r, http.StatusOK)
			lacks(t, r.Body, "/portal/intake/")
		}
		nav := e.coreGet("/api/v1/nav/client-context", e.tok(casey))
		if nav.Code != http.StatusOK || strings.Contains(nav.Body, "intake") {
			t.Errorf("the core's client-context nav with intake absent: %d %s", nav.Code, nav.Body)
		}
		if r := e.c.As(casey).Do("GET", "/portal/intake/questionnaire", nil); r.Code != http.StatusNotFound {
			t.Errorf("the deep link with intake absent = %d", r.Code)
		}
	})

	e.installIntake()

	t.Run("the destination shows on every client page", func(t *testing.T) {
		for _, path := range pages {
			r := e.get(path, e.tok(casey))
			want(t, r, http.StatusOK)
			has(t, r.Body, `href="/portal/intake/questionnaire"`, ">Your questionnaire<")
		}
		nav := e.coreGet("/api/v1/nav/client-context", e.tok(casey))
		if nav.Code != http.StatusOK || !strings.Contains(nav.Body, `"intake"`) {
			t.Errorf("the core's client-context nav with intake installed: %d %s", nav.Code, nav.Body)
		}
	})

	t.Run("the link opens the intended questionnaire, session after session", func(t *testing.T) {
		// The address the staff request-details email sends, on each of Casey's
		// matters: the core forwards the matter the tab declared, so the page
		// opens on the matter the request was made on.
		for _, matter := range []string{e.m1, e.m3, e.m4} {
			r := e.c.As(casey).Do("GET", "/portal/intake/questionnaire?matter_id="+matter, nil)
			if r.Code != http.StatusOK {
				t.Fatalf("the deep link for %s = %d %s", matter, r.Code, r.Body)
			}
			has(t, r.Body, "/m/intake/client/questionnaire", "matter_id="+matter)
		}
		// Every visit is framed with a fresh intake context token: nothing is
		// remembered between visits, so the destination survives a fresh session.
		first := e.c.As(casey).Do("GET", "/portal/intake/questionnaire?matter_id="+e.m1, nil)
		second := e.c.As(casey).Do("GET", "/portal/intake/questionnaire?matter_id="+e.m1, nil)
		t1, t2 := frameContext.FindStringSubmatch(first.Body), frameContext.FindStringSubmatch(second.Body)
		if len(t1) < 2 || len(t2) < 2 || t1[1] == t2[1] {
			t.Errorf("the deep link reused its context token: %s %s", first.Body, second.Body)
		}
		// Without a matter the tab still opens: intake lists the sends the client
		// can see, which is how a client with several forms reaches the right one.
		if r := e.c.As(casey).Do("GET", "/portal/intake/questionnaire", nil); r.Code != http.StatusOK {
			t.Errorf("the deep link without a matter = %d", r.Code)
		}
		// Another linked client reaches their own matter the same way; Drew is not
		// a party on Casey's matters, so the core refuses his.
		if r := e.c.As(drew).Do("GET", "/portal/intake/questionnaire?matter_id="+e.m2, nil); r.Code != http.StatusOK {
			t.Errorf("Drew's deep link for M2 = %d", r.Code)
		}
		if r := e.c.As(drew).Do("GET", "/portal/intake/questionnaire?matter_id="+e.m1, nil); r.Code != http.StatusNotFound {
			t.Errorf("Drew's deep link for Casey's M1 = %d", r.Code)
		}
	})

	t.Run("one pending item leaving hides nothing else", func(t *testing.T) {
		// A signature pending on M1 (through the lawpay-docuseal fixture's view)
		// and intake's tab side by side: the dashboard's pending items and the
		// nav render both, and neither depends on the other.
		db := e.installProvider()
		if _, err := db.Exec(`INSERT INTO signature_requests_rows (signing_request_id, file_id, matter_id, signer_contact_id, status) VALUES ('sr-e04', $1, $2, $3, 'awaiting_client')`,
			e.f1Shared, e.m1, e.cCasey); err != nil {
			t.Fatal(err)
		}
		e.setActive(casey, e.m1)
		r := e.get("/client/home", e.tok(casey))
		want(t, r, http.StatusOK)
		has(t, r.Body, "Waiting for your signature", "signing_request_id=sr-e04", `href="/portal/intake/questionnaire"`)

		// Intake leaving the picture — the portal-side shape of a request
		// clearing on resubmission — removes only intake's link. Whether the
		// requested-details text clears on the questionnaire page is intake's
		// (E03); the portal holds no copy of the request, so it cannot hide a
		// portal item when one clears.
		e.c.Uninstall(intakeFixture, false)
		r = e.get("/client/home", e.tok(casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "/portal/intake/")
		has(t, r.Body, "Waiting for your signature", "signing_request_id=sr-e04")
		if r := e.c.As(casey).Do("GET", "/portal/intake/questionnaire", nil); r.Code != http.StatusNotFound {
			t.Errorf("the deep link after intake left = %d", r.Code)
		}
	})

	t.Run("the portal stores no intake requests", func(t *testing.T) {
		// No duplicate request storage: the portal's schema holds only its own
		// relations, none shaped like intake's sends, answers or requests.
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
