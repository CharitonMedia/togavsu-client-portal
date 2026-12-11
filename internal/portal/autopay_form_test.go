package portal_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// stopForm is the Turn off autopay form on a dashboard: its path inside the module,
// its context token and exactly the fields it carries.
func stopForm(t *testing.T, body, autopay string) (string, string, url.Values) {
	t.Helper()
	i := strings.Index(body, `/client/autopay/`+autopay+`/stop`)
	if i < 0 {
		t.Fatal("no Turn off autopay form")
	}
	start := strings.LastIndex(body[:i], "<form")
	end := strings.Index(body[i:], "</form>") + i
	form := body[start:end]
	u, err := url.Parse(formAction(t, form))
	if err != nil {
		t.Fatal(err)
	}
	fields := url.Values{}
	for _, m := range regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)">`).FindAllStringSubmatch(form, -1) {
		fields.Add(m[1], m[2])
	}
	if !strings.Contains(form, "<button>Turn off autopay</button>") {
		t.Fatalf("form %s", form)
	}
	return strings.TrimPrefix(u.Path, "/m/client-portal"), u.Query().Get("context"), fields
}

// TestMODCPT02AutopayForm is MOD-CPT-02 on the fake core: the dashboard shows the cap
// and the charges still scheduled, the stop form posts exactly its fields, a cancel
// the processor didn't confirm shows a plain sentence naming it and leaves autopay on,
// and another client's autopay is neither shown nor stopped. Walls are in the Postgres
// suite.
func TestMODCPT02AutopayForm(t *testing.T) {
	e := newEnv(t)
	on := &fakecore.Autopay{ID: e.fc.NewID(), MatterID: e.m1.ID, ContactID: e.cCasey.ID, CapCents: 5_000_00, Status: "active", CancelFails: true,
		Charges: []map[string]any{{"invoice_id": e.i1.ID, "invoice_number": "INV-101", "amount_cents": 1_000_00, "scheduled_for": "2026-11-20", "status": "scheduled"}}}
	other := &fakecore.Autopay{ID: e.fc.NewID(), MatterID: e.m2.ID, ContactID: e.cDrew.ID, CapCents: 2_500_00, Status: "active"}
	e.fc.Lock(func() { e.fc.Autopays = map[string]*fakecore.Autopay{on.ID: on, other.ID: other} })
	e.setActive(e.casey, e.m1.ID)

	home := e.get("/client/home", e.tok(e.casey))
	want(t, home, http.StatusOK)
	sandboxHTML(t, home.Body)
	has(t, home.Body, "Autopay is on, up to $5,000 per invoice.", "Invoice INV-101: $1,000 on Nov 20, 2026", "Turn off autopay")
	lacks(t, home.Body, other.ID, "Payment plans")
	path, tok, fields := stopForm(t, home.Body, on.ID)
	if len(fields) != 1 || fields.Get("matter_id") != e.m1.ID {
		t.Fatalf("stop form fields %v", fields)
	}

	failed := e.postForm(path, tok, fields)
	want(t, failed, http.StatusBadGateway)
	has(t, failed.Body, "LawPay didn&#39;t confirm the cancel, so autopay is still on.", "Turn off autopay")
	lacks(t, failed.Body, "autopay_cancel_failed")
	if r := e.postJSON("/api/autopay/"+on.ID+"/stop", e.tok(e.casey), nil); r.Code != http.StatusBadGateway || !strings.Contains(r.Body, `"code":"autopay_cancel_failed"`) {
		t.Fatalf("API stop on a failed cancel: %d %s", r.Code, r.Body)
	}

	e.fc.Lock(func() { on.CancelFails = false })
	done := e.postForm(path, tok, fields)
	want(t, done, http.StatusOK)
	sandboxHTML(t, done.Body)
	has(t, done.Body, "<h1>Autopay is off</h1>", "2026-0001 Casey Estate", "Your card or bank account won't be charged", "1 scheduled charge was cancelled.", "/m/client-portal/client/home?", "/m/client-portal/client/invoices?")
	e.fc.Lock(func() {
		if on.Status != "stopped" || on.Charges[0]["status"] != "cancelled" {
			t.Errorf("after stop %+v", on)
		}
	})

	// Drew's autopay isn't Casey's to stop.
	if r := e.postForm("/client/autopay/"+other.ID+"/stop", e.tok(e.casey), url.Values{"matter_id": {e.m1.ID}}); r.Code != http.StatusNotFound {
		t.Fatalf("another client's autopay: %d", r.Code)
	}
	if r := e.postForm("/client/autopay/"+on.ID+"/stop", e.tok(e.drew), url.Values{}); r.Code != http.StatusNotFound {
		t.Fatalf("another client stops it: %d", r.Code)
	}
	if r := e.postForm("/client/autopay/"+on.ID+"/stop", e.tok(e.sam), url.Values{}); r.Code != http.StatusNotFound {
		t.Fatalf("staff stops it: %d", r.Code)
	}
	e.fc.Lock(func() {
		if other.Status != "active" {
			t.Error("Drew's autopay was stopped")
		}
	})
}

// TestMODCPT03PlansHiddenWithoutPlans is MOD-CPT-03 on the fake core, which answers no
// plan or processor reads: no plan card, and every client page still draws.
func TestMODCPT03PlansHiddenWithoutPlans(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/client/home", "/client/documents", "/client/invoices", "/client/account", "/client/messages"} {
		r := e.get(path, e.tok(e.casey))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "Payment plans", "data-plan=")
	}
	r := e.get("/api/payment-plans", e.tok(e.casey))
	want(t, r, http.StatusOK)
	has(t, r.Body, `"data":[]`, `"available":false`)
}

// TestAutopayOnPaymentModule is MOD-CPT-02 for an autopay a payment module holds (its
// source charge may have been a card or a bank account): the dashboard shows it like a
// LawPay one, a cancel the module didn't confirm names the module, not LawPay, and a
// charge waiting for the firm's check keeps the core's 409.
func TestAutopayOnPaymentModule(t *testing.T) {
	e := newEnv(t)
	on := &fakecore.Autopay{ID: e.fc.NewID(), MatterID: e.m1.ID, ContactID: e.cCasey.ID, Processor: "synthetic-pay", ProcessorName: "Synthetic Pay",
		CapCents: 750_50, Status: "active", CancelFails: true,
		Charges: []map[string]any{{"invoice_id": e.i1.ID, "invoice_number": "INV-101", "amount_cents": 700_00, "scheduled_for": "2026-12-01", "status": "scheduled"},
			{"invoice_id": e.fc.NewID(), "invoice_number": "INV-099", "amount_cents": 100_00, "scheduled_for": "2026-11-01", "status": "paid"}}}
	e.fc.Lock(func() { e.fc.Autopays = map[string]*fakecore.Autopay{on.ID: on} })
	e.setActive(e.casey, e.m1.ID)

	home := e.get("/client/home", e.tok(e.casey))
	want(t, home, http.StatusOK)
	has(t, home.Body, "Autopay is on, up to $750.50 per invoice.", "Invoice INV-101: $700 on Dec 1, 2026", "Turn off autopay")
	lacks(t, home.Body, "INV-099")
	path, tok, fields := stopForm(t, home.Body, on.ID)

	failed := e.postForm(path, tok, fields)
	want(t, failed, http.StatusBadGateway)
	has(t, failed.Body, "Synthetic Pay didn&#39;t confirm the cancel, so autopay is still on.")
	lacks(t, failed.Body, "LawPay")
	r := e.postJSON("/api/autopay/"+on.ID+"/stop", e.tok(e.casey), nil)
	if r.Code != http.StatusBadGateway || !strings.Contains(r.Body, `"code":"autopay_cancel_failed"`) || !strings.Contains(r.Body, "Synthetic Pay didn") {
		t.Fatalf("API stop on a failed module cancel: %d %s", r.Code, r.Body)
	}

	e.fc.Lock(func() { on.CancelStatus = http.StatusConflict })
	if r := e.postJSON("/api/autopay/"+on.ID+"/stop", e.tok(e.casey), nil); r.Code != http.StatusConflict || !strings.Contains(r.Body, `"code":"autopay_cancel_failed"`) {
		t.Fatalf("API stop on a charge waiting for a check: %d %s", r.Code, r.Body)
	}
	e.fc.Lock(func() {
		if on.Status != "active" {
			t.Error("a refused stop turned autopay off")
		}
	})

	r = e.get("/api/autopay", e.tok(e.casey))
	want(t, r, http.StatusOK)
	has(t, r.Body, on.ID, `"cap_cents":75050`)
	lacks(t, r.Body, "INV-099")
}
