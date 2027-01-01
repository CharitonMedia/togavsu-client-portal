package portal_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/dbtest"
	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// Payments through the core's built-in LawPay (core PRD section 8.23), signing through
// lawpay-docuseal's view, and the platform rules (SPEC section 8, MOD-POR-30 to 35).

var payHref = regexp.MustCompile(`href="(/portal/(?:pay|lawpay-docuseal/[a-z]+)\?[^"]+)"`)

func providerLinks(body string) []*url.URL {
	var out []*url.URL
	for _, m := range payHref.FindAllStringSubmatch(body, -1) {
		u, err := url.Parse(html.UnescapeString(m[1]))
		if err == nil {
			out = append(out, u)
		}
	}
	return out
}

// payLinks are the links to the core's pay page.
func payLinks(body string) []*url.URL {
	var out []*url.URL
	for _, u := range providerLinks(body) {
		if u.Path == "/portal/pay" {
			out = append(out, u)
		}
	}
	return out
}

// payFirm opens the line that tells a client how to pay when they can't online.
const payFirm = "You can't pay online here right now."

func TestPaymentsAndSigning(t *testing.T) {
	e := newEnv(t)
	e.setActive(e.casey, e.m1.ID)
	pages := []string{"/client/home", "/client/documents", "/client/invoices", "/client/invoices?invoice_id=" + e.i1.ID, "/client/account", "/client/messages"}

	t.Run("MOD-POR-30", func(t *testing.T) {
		sig := []map[string]any{{"file_id": e.f1Shared.ID, "signing_request_id": "sr-1", "matter_id": e.m1.ID, "signer_contact_id": e.cCasey.ID, "status": "awaiting_client"}}
		absent := fakecore.Provider{Signatures: sig}
		declined := fakecore.Provider{Installed: true, Signatures: sig, Declined: map[string]bool{"signature_requests": true}}
		// Payments are the core's: with lawpay-docuseal absent or declined, Pay and
		// Make a deposit stay, and only Sign goes.
		e.fc.Payments = fakecore.Payments{Ready: true}
		for name, p := range map[string]fakecore.Provider{"absent": absent, "declined": declined} {
			e.fc.Provider = p
			for _, path := range pages {
				r := e.get(path, e.tok(e.casey))
				if r.Code != http.StatusOK {
					t.Errorf("%s: %s = %d", name, path, r.Code)
					continue
				}
				for _, u := range providerLinks(r.Body) {
					if u.Path != "/portal/pay" {
						t.Errorf("%s: %s links to %v", name, path, u)
					}
				}
				lacks(t, r.Body, ">Sign<")
			}
			has(t, e.get("/client/invoices", e.tok(e.casey)).Body, ">Pay<")
			has(t, e.get("/client/account", e.tok(e.casey)).Body, "Deposit to trust")
		}
		// With payments not set up in Administrative > Payments, the core reports
		// deposits off: no Pay or deposit control, and every page still loads.
		e.fc.Payments = fakecore.Payments{}
		e.fc.Provider = fakecore.Provider{}
		for _, path := range pages {
			r := e.get(path, e.tok(e.casey))
			if r.Code != http.StatusOK {
				t.Errorf("payments off: %s = %d", path, r.Code)
				continue
			}
			if links := payLinks(r.Body); len(links) != 0 {
				t.Errorf("payments off: %s links to %v", path, links)
			}
			lacks(t, r.Body, ">Pay<", "Deposit to trust", "Administrative")
		}
		// An invoice that's due says how to pay instead, in the client's words.
		for _, path := range []string{"/client/invoices", "/client/account", "/client/invoices?invoice_id=" + e.i1.ID} {
			if n := strings.Count(html.UnescapeString(e.get(path, e.tok(e.casey)).Body), payFirm); n != 1 {
				t.Errorf("payments off: %s says how to pay %d times, want once", path, n)
			}
		}
	})

	t.Run("MOD-POR-31", func(t *testing.T) {
		e.fc.Payments = fakecore.Payments{Ready: true}
		defer func() { e.fc.Payments = fakecore.Payments{} }()
		paid := e.fc.AddInvoice(e.m1.ID, "INV-PAID", "paid", 5000, 5000)
		r := e.get("/client/invoices", e.tok(e.casey))
		want(t, r, http.StatusOK)
		links := payLinks(r.Body)
		if len(links) != 1 { // the open invoice only: the paid one has no Pay
			t.Fatalf("pay links %v", links)
		}
		// Pay is a trust deposit on the invoice's own matter through the core's pay
		// page, as in Unified; the core refuses a direct invoice payment.
		u := links[0]
		q := u.Query()
		if q.Get("matter_id") != e.m1.ID || q.Get("return_to") != "/portal/client-portal/invoices?invoice_id="+e.i1.ID ||
			q.Get("invoice_id") != e.i1.ID || q.Has("purpose") || q.Has("amount_cents") {
			t.Errorf("Pay opens %s", u)
		}
		if !strings.Contains(r.Body, `target="_top" href="/portal/pay?`) {
			t.Error("Pay doesn't open at the top level")
		}
		has(t, r.Body, `data-invoice="`+paid.ID+`"`)
		detail := e.get("/client/invoices?invoice_id="+e.i1.ID, e.tok(e.casey))
		has(t, detail.Body, `target="_top" href="/portal/pay?invoice_id=`+e.i1.ID+`&amp;matter_id=`+e.m1.ID)
		if links := payLinks(e.get("/client/invoices?invoice_id="+paid.ID, e.tok(e.casey)).Body); len(links) != 0 {
			t.Errorf("the paid invoice's page shows %d Pay links, want none", len(links))
		}

		// With deposits on, no page tells the client to pay another way.
		lacks(t, html.UnescapeString(r.Body+detail.Body), payFirm)

		// A replenishment request on the active matter starts the deposit from that
		// request, returning to the dashboard.
		rq := fakecore.Replenishment{ID: e.fc.NewID(), MatterID: e.m1.ID, ContactID: e.cCasey.ID, AmountCents: 90000, Status: "active"}
		e.fc.Lock(func() { e.fc.Replenishments = append(e.fc.Replenishments, rq) })
		home := e.get("/client/home", e.tok(e.casey))
		var dep *url.URL
		for _, u := range payLinks(home.Body) {
			if u.Query().Get("replenishment_request_id") == rq.ID {
				dep = u
			}
		}
		if dep == nil || dep.Query().Get("matter_id") != e.m1.ID || dep.Query().Get("return_to") != "/portal/client-portal/home" {
			t.Errorf("replenishment deposit link %v in %v", dep, payLinks(home.Body))
		}
		// The same request with payments off says how to pay it.
		e.fc.Payments = fakecore.Payments{}
		off := html.UnescapeString(e.get("/client/home", e.tok(e.casey)).Body)
		has(t, off, "Trust replenishment requested", payFirm)
		lacks(t, off, "Deposit to trust")
		e.fc.Payments = fakecore.Payments{Ready: true}
		acct := e.get("/client/account", e.tok(e.casey))
		has(t, acct.Body, `target="_top" href="/portal/pay?matter_id=`+e.m1.ID+`&amp;return_to=`)
	})

	t.Run("MOD-POR-32", func(t *testing.T) {
		e.fc.Provider = fakecore.Provider{Installed: true, Signatures: []map[string]any{
			{"file_id": e.f1Shared.ID, "signing_request_id": "sr-casey", "matter_id": e.m1.ID, "signer_contact_id": e.cCasey.ID, "status": "awaiting_client"},
			{"file_id": e.f3.ID, "signing_request_id": "sr-jordan", "matter_id": e.m3.ID, "signer_contact_id": e.cJordan.ID, "status": "awaiting_client"},
		}}
		r := e.get("/client/documents", e.tok(e.casey))
		links := providerLinks(r.Body)
		if len(links) != 1 || links[0].Path != "/portal/lawpay-docuseal/sign" || links[0].Query().Get("signing_request_id") != "sr-casey" ||
			links[0].Query().Get("return_to") != "/portal/client-portal/documents" {
			t.Errorf("sign links %v", links)
		}
		home := e.get("/client/home", e.tok(e.casey))
		has(t, home.Body, "Waiting for your signature", "signing_request_id=sr-casey")
		e.setActive(e.casey, e.m3.ID)
		r = e.get("/client/documents", e.tok(e.casey))
		want(t, r, http.StatusOK)
		has(t, r.Body, e.f3.Name)
		if links := providerLinks(r.Body); len(links) != 0 {
			t.Errorf("Casey sees Jordan's signing request: %v", links)
		}
		lacks(t, r.Body, "sr-jordan", "data-signature")
		// Jordan sees their own.
		e.setActive(e.jordan, e.m3.ID)
		has(t, e.get("/client/documents", e.tok(e.jordan)).Body, "signing_request_id=sr-jordan")
		e.fc.Provider = fakecore.Provider{}
	})
}

func TestPlatform(t *testing.T) {
	e := newEnv(t)
	th, _ := e.startThread(e.sam, e.m1.ID, e.cCasey.ID, "Platform", "Hello.", e.f1Shared.ID)
	e.replyAs(e.casey, th.ID, "Unread one.")
	e.replyAs(e.casey, th.ID, "Unread two.")
	e.setActive(e.casey, e.m1.ID)
	want(t, e.get("/client/documents/"+e.f1Shared.ID+"/view", e.tok(e.casey)), http.StatusSeeOther)
	want(t, e.upload(e.tok(e.casey), e.m1.ID, "Upload.pdf", pdfBytes), http.StatusCreated)

	t.Run("MOD-POR-33", func(t *testing.T) {
		var schema, owner string
		err := e.db.Admin.QueryRow(`SELECT n.nspname, pg_get_userbyid(c.relowner) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.relname = 'message_threads'`).Scan(&schema, &owner)
		if err != nil || schema != dbtest.Schema || owner != dbtest.Role {
			t.Fatalf("message_threads is in %q owned by %q (%v)", schema, owner, err)
		}
		tables := e.dbCount(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = $1`, dbtest.Schema)
		if tables != 11 { // ten tables and the thread_summary view
			t.Errorf("%d relations in %s, want 11", tables, dbtest.Schema)
		}
		var path string
		if err := e.db.Module.QueryRow(`SHOW search_path`).Scan(&path); err != nil || path != dbtest.Schema {
			t.Errorf("module search_path = %q (%v)", path, err)
		}
		for _, tbl := range dbtest.CoreTables {
			var id string
			err := e.db.Module.QueryRow(`SELECT id FROM core.` + tbl + ` LIMIT 1`).Scan(&id)
			if err == nil || !strings.Contains(err.Error(), "permission denied") {
				t.Errorf("module login read core.%s: %v", tbl, err)
			}
		}
		if _, err := e.db.Module.Exec(`CREATE TABLE core.intruder (id TEXT)`); err == nil {
			t.Error("module login created a table in core")
		}
	})

	t.Run("MOD-POR-34", func(t *testing.T) {
		for _, c := range []struct{ table, id string }{{"contacts", e.cCasey.ID}, {"matters", e.m1.ID}, {"users", e.sam.ID}, {"files", e.f1Shared.ID}} {
			_, err := e.db.Admin.Exec(`DELETE FROM core.`+c.table+` WHERE id = $1`, c.id)
			if err == nil || !strings.Contains(err.Error(), "violates foreign key constraint") {
				t.Errorf("hard delete of core.%s: %v", c.table, err)
			}
		}
		var schema string
		if err := e.db.Admin.QueryRow(`SELECT DISTINCT n.nspname FROM pg_constraint k JOIN pg_namespace n ON n.oid = k.connamespace
  WHERE k.contype = 'f' AND k.confrelid = 'core.contacts'::regclass`).Scan(&schema); err != nil || schema != dbtest.Schema {
			t.Errorf("keys onto core.contacts live in %q (%v)", schema, err)
		}
		if n := e.dbCount(`SELECT COUNT(*) FROM pg_constraint k JOIN pg_namespace n ON n.oid = k.connamespace
  WHERE n.nspname = $1 AND k.contype = 'f' AND k.confdeltype <> 'r'`, dbtest.Schema); n != 0 {
			t.Errorf("%d foreign keys are not ON DELETE RESTRICT", n)
		}
	})

	t.Run("MOD-POR-35", func(t *testing.T) {
		r := e.coreGet("/api/v1/matters/"+e.m1.ID+"?include=client-portal.thread_summary", e.tok(e.sam))
		want(t, r, http.StatusOK)
		var m struct {
			Included map[string][]struct {
				Active int `json:"active_threads"`
				Unread int `json:"unread_from_client"`
				Last   int `json:"last_message_at"`
			} `json:"included"`
		}
		r.json(t, &m)
		rows := m.Included["client-portal.thread_summary"]
		if len(rows) != 1 || rows[0].Active != 1 || rows[0].Unread != 2 || rows[0].Last == 0 {
			t.Errorf("thread_summary for Sam: %+v", rows)
		}
		for _, u := range []*fakecore.User{e.drew, e.jordan} {
			if r := e.coreGet("/api/v1/matters/"+e.m1.ID+"?include=client-portal.thread_summary", e.tok(u)); r.Code != http.StatusNotFound {
				t.Errorf("%s reading M1's summary = %d", u.Name, r.Code)
			}
		}
		if r := e.coreGet("/api/v1/matters/"+e.m4.ID+"?include=client-portal.thread_summary", e.tok(e.sam)); r.Code != http.StatusOK {
			t.Errorf("Sam reading M4's summary = %d", r.Code)
		}
	})
}
