package acceptance_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// Payment plans and invoice autopay on the dashboard (batch 3 PRD 5.11): the module
// shows what the core answers and links to the core's own pages. Every amount and date
// the tests expect is read from the core, never typed here.

// sampleNames renames the coretest fixtures to the PRD's synthetic names: matter
// 2026-0001 Sample v. Placeholder, client Avery Sample.
func (e *env) sampleNames() {
	e.t.Helper()
	e.c.Admin.Must(http.StatusOK, "PATCH", "/api/v1/matters/"+e.m1, map[string]any{"name": "Sample v. Placeholder"})
	e.c.Admin.Must(http.StatusOK, "PATCH", "/api/v1/contacts/"+e.cCasey, map[string]any{"given_name": "Avery", "family_name": "Sample"})
	e.c.Admin.Must(http.StatusOK, "PATCH", "/api/v1/users/"+e.c.Client.ID, map[string]any{"name": "Avery Sample"})
}

// corePlan is a plan as the core gives it to the client.
type corePlan struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	Installments []struct {
		DueOn       string `json:"due_on"`
		AmountCents int64  `json:"amount_cents"`
		Status      string `json:"status"`
	} `json:"installments"`
}

// next is the plan's next installment as the core lists it.
func (p corePlan) next() (string, int64) {
	for _, in := range p.Installments {
		if in.Status == "upcoming" || in.Status == "pending" {
			return in.DueOn, in.AmountCents
		}
	}
	return "", 0
}

func (e *env) clientPlan(id string) corePlan {
	e.t.Helper()
	var p corePlan
	if err := jsonInto(e.c.Client.Must(http.StatusOK, "GET", "/api/v1/payment-plans/"+id, nil).Body, &p); err != nil {
		e.t.Fatal(err)
	}
	return p
}

// portalLink is the core's portal address for a plan page, asked as the module.
func (e *env) portalLink(kind, plan string) string {
	e.t.Helper()
	r := e.c.ModuleClient(ID).Do("GET", "/api/v1/portal/links?"+url.Values{"kind": {kind}, "id": {plan}}.Encode(), nil)
	if r.Code != http.StatusOK {
		e.t.Fatalf("portal link %s %s: %d %s", kind, plan, r.Code, r.Body)
	}
	u, _ := r.JSON["url"].(string)
	return u
}

// planCard is one plan in GET /api/payment-plans.
type planCard struct {
	ID        string `json:"id"`
	MatterID  string `json:"matter_id"`
	Matter    string `json:"matter"`
	Status    string `json:"status"`
	NextOn    string `json:"next_on"`
	NextCents int64  `json:"next_amount_cents"`
	Action    string `json:"action"`
	URL       string `json:"url"`
}

func (e *env) planCards(who, matter string) ([]planCard, bool) {
	e.t.Helper()
	r := e.get("/api/payment-plans?"+url.Values{"matter_id": {matter}}.Encode(), e.tok(who))
	want(e.t, r, http.StatusOK)
	var out struct {
		Data      []planCard `json:"data"`
		Available bool       `json:"available"`
	}
	r.json(e.t, &out)
	return out.Data, out.Available
}

// form is one form of a page, with exactly the fields a browser would submit.
type form struct {
	Method, Action string
	Fields         url.Values
	HTML           string
}

var (
	formRe   = regexp.MustCompile(`(?s)<form\b([^>]*)>(.*?)</form>`)
	inputRe  = regexp.MustCompile(`<input\b([^>]*)>`)
	selectRe = regexp.MustCompile(`(?s)<select\b([^>]*)>(.*?)</select>`)
	optionRe = regexp.MustCompile(`<option\b([^>]*)>`)
	textRe   = regexp.MustCompile(`(?s)<textarea\b([^>]*)>(.*?)</textarea>`)
	attrRe   = regexp.MustCompile(`([a-zA-Z_:-]+)(?:="([^"]*)")?`)
)

func attrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(s, -1) {
		out[m[1]] = html.UnescapeString(m[2])
	}
	return out
}

// forms parses every form on a page.
func forms(body string) []form {
	var out []form
	for _, m := range formRe.FindAllStringSubmatch(body, -1) {
		a := attrs(m[1])
		f := form{Method: strings.ToUpper(a["method"]), Action: a["action"], Fields: url.Values{}, HTML: m[0]}
		if f.Method == "" {
			f.Method = http.MethodGet
		}
		for _, in := range inputRe.FindAllStringSubmatch(m[2], -1) {
			ia := attrs(in[1])
			if ia["name"] == "" || ia["type"] == "file" {
				continue
			}
			if t := ia["type"]; t == "checkbox" || t == "radio" {
				if _, on := ia["checked"]; !on {
					continue
				}
			}
			f.Fields.Add(ia["name"], ia["value"])
		}
		for _, s := range selectRe.FindAllStringSubmatch(m[2], -1) {
			name := attrs(s[1])["name"]
			value, first := "", true
			for _, o := range optionRe.FindAllStringSubmatch(s[2], -1) {
				oa := attrs(o[1])
				if _, sel := oa["selected"]; sel || first {
					value, first = oa["value"], false
				}
			}
			f.Fields.Set(name, value)
		}
		for _, t := range textRe.FindAllStringSubmatch(m[2], -1) {
			f.Fields.Set(attrs(t[1])["name"], "Synthetic text")
		}
		out = append(out, f)
	}
	return out
}

// moduleForm is the form whose action is under the module and contains marker.
func moduleForm(t *testing.T, body, marker string) form {
	t.Helper()
	for _, f := range forms(body) {
		if strings.HasPrefix(f.Action, "/m/"+ID+"/") && strings.Contains(f.HTML, marker) {
			return f
		}
	}
	t.Fatalf("no form with %q on the page", marker)
	return form{}
}

// submit posts exactly the form's fields to its action, as a browser does through the
// core's /m/client-portal/ proxy.
func (e *env) submit(f form) resp {
	e.t.Helper()
	u, err := url.Parse(f.Action)
	if err != nil {
		e.t.Fatal(err)
	}
	path := strings.TrimPrefix(u.Path, "/m/"+ID)
	tok := u.Query().Get("context")
	q := u.Query()
	q.Del("context")
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	if f.Method == http.MethodGet {
		return e.get(path+"?"+f.Fields.Encode(), tok)
	}
	return e.postForm(path, tok, f.Fields)
}

// dollarsOf is an amount as the dashboard writes it.
func dollarsOf(cents int64) string {
	whole := fmt.Sprint(cents / 100)
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if cents%100 == 0 {
		return "$" + whole
	}
	return fmt.Sprintf("$%s.%02d", whole, cents%100)
}

func dayOf(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return t.Format("Jan 2, 2006")
}

// secrets are the synthetic credential values the suite gives the core and LawPay. None
// may reach a module page, a module answer or a module table.
var secrets = []string{"synthetic-token", "synthetic-card-token", "synthetic-secret", "synthetic-public", "synthetic-trust", "synthetic-op", "synthetic-postgres-password"}

// noSecrets fails when any synthetic credential is in body.
func noSecrets(t *testing.T, where, body string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(body, s) {
			t.Errorf("%s shows %q", where, s)
		}
	}
}

// installProcessor installs the pay-proc processor fixture (testdata/pay-proc), which
// doesn't provide payment.plans.v1, and makes it the firm's payment processor.
func (e *env) installProcessor() {
	e.t.Helper()
	files, err := modulekit.ReadDir("testdata/pay-proc")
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
	e.c.Handle("pay-proc", http.NotFoundHandler())
	e.c.TrustKey("Processor fixture key", pub)
	e.c.Install(signed)
	e.c.ApproveAll("pay-proc")
	e.c.Admin.Must(http.StatusOK, "PATCH", "/api/v1/settings/payments.processor", map[string]any{"value": "pay-proc"})
}

func TestPaymentPlansAndAutopay(t *testing.T) {
	e := newEnv(t)
	e.sampleNames()
	e.c.EnablePaymentPlans()
	m1Label := e.number(e.m1) + " Sample v. Placeholder"
	firstOn := time.Now().UTC().AddDate(0, 0, 10).Format("2006-01-02")
	pages := []string{"/client/home", "/client/documents", "/client/invoices", "/client/account", "/client/messages"}

	offered := e.c.OfferPaymentPlan(e.m1, e.cCasey, 1_200_00, 200_00, 4, "month", firstOn)
	walled := e.c.OfferPaymentPlan(e.m4, e.cCasey, 900_00, 0, 3, "week", firstOn)

	t.Run("MOD-CPT-01", func(t *testing.T) {
		e.setActive(casey, e.m1)
		home := e.get("/client/home", e.tok(casey))
		want(t, home, http.StatusOK)
		core := e.clientPlan(offered.ID)
		nextOn, nextCents := core.next()
		if nextOn == "" {
			t.Fatalf("the core lists no next installment: %+v", core)
		}
		review := e.portalLink("plan", offered.ID)
		if u, err := url.Parse(review); err != nil || u.Path != "/portal/plans/"+offered.ID {
			t.Fatalf("core plan link %q", review)
		}
		has(t, home.Body, "Payment plans", `data-plan="`+offered.ID+`"`, `data-plan-status="offered"`, m1Label,
			"Waiting for you to authorize", dollarsOf(offered.TotalCents)+" in all", dollarsOf(offered.DownPaymentCents)+" down",
			fmt.Sprintf("then %d payments of %s monthly", offered.InstallmentCount, dollarsOf(offered.InstallmentCents)),
			"Next payment: "+dollarsOf(nextCents)+" on "+dayOf(nextOn),
			`target="_top" href="`+html.EscapeString(review)+`">Review and authorize</a>`)
		lacks(t, home.Body, walled.ID, "Update card or bank account")
		// The core page the link opens is the client's own.
		u, _ := url.Parse(review)
		if r := e.c.Client.Do("GET", u.Path, nil); r.Code != http.StatusOK {
			t.Fatalf("core plan page %d", r.Code)
		}
		cards, ok := e.planCards(casey, e.m1)
		if !ok || len(cards) != 1 || cards[0].ID != offered.ID || cards[0].URL != review || cards[0].Action != "Review and authorize" ||
			cards[0].NextOn != nextOn || cards[0].NextCents != nextCents || cards[0].Matter != m1Label {
			t.Fatalf("plans API %+v %v", cards, ok)
		}

		// Authorized, the plan is active and links to the core's card page.
		e.c.AuthorizePaymentPlan(e.c.Client, offered.ID)
		home = e.get("/client/home", e.tok(casey))
		method := e.portalLink("payment_method", offered.ID)
		if u, err := url.Parse(method); err != nil || u.Path != "/portal/plans/"+offered.ID+"/method" {
			t.Fatalf("core method link %q", method)
		}
		nextOn, nextCents = e.clientPlan(offered.ID).next()
		has(t, home.Body, `data-plan-status="active"`, "Active.", "Next payment: "+dollarsOf(nextCents)+" on "+dayOf(nextOn),
			`target="_top" href="`+html.EscapeString(method)+`">Update card or bank account</a>`)
		lacks(t, home.Body, "Review and authorize")
		if u, _ := url.Parse(method); e.c.Client.Do("GET", u.Path, nil).Code != http.StatusOK {
			t.Fatal("core method page")
		}

		// The walled matter: Avery is on its wall and sees its plan there; staff outside
		// the wall and another client see nothing of it.
		e.setActive(casey, e.m4)
		home = e.get("/client/home", e.tok(casey))
		has(t, home.Body, `data-plan="`+walled.ID+`"`, "then 3 payments of "+dollarsOf(walled.InstallmentCents)+" weekly")
		// The core answers 404 to the module's portal link call for a walled matter's
		// plan, so the card says the page can't be opened instead of guessing an address.
		if r := e.c.ModuleClient(ID).Do("GET", "/api/v1/portal/links?kind=plan&id="+walled.ID, nil); r.Code == http.StatusOK {
			has(t, home.Body, ">Review and authorize</a>")
		} else {
			has(t, home.Body, "The plan page can't be opened right now.")
		}
		lacks(t, home.Body, `data-plan="`+offered.ID+`"`)
		if r := e.c.Staff.Do("GET", "/api/v1/payment-plans/"+walled.ID, nil); r.Code != http.StatusNotFound {
			t.Fatalf("staff outside the wall reads the plan: %d", r.Code)
		}
		for _, path := range []string{"/client/home", "/api/payment-plans?matter_id=" + e.m4} {
			if r := e.get(path, e.tok(sam)); r.Code != http.StatusNotFound || strings.Contains(r.Body, walled.ID) {
				t.Fatalf("staff %s = %d %s", path, r.Code, r.Body)
			}
		}
		for _, path := range []string{"/client/home", "/api/payment-plans"} {
			r := e.get(path, e.tok(drew))
			want(t, r, http.StatusOK)
			lacks(t, r.Body, offered.ID, walled.ID)
		}
		if r := e.get("/api/payment-plans?matter_id="+e.m4, e.tok(drew)); r.Code != http.StatusNotFound {
			t.Fatalf("another client names the walled matter: %d %s", r.Code, r.Body)
		}
		e.setActive(casey, e.m1)
	})

	t.Run("MOD-CPT-02", func(t *testing.T) {
		init := e.c.Client.Must(http.StatusOK, "POST", "/api/v1/portal/pay/init", map[string]any{"purpose": "trust_deposit", "matter_id": e.m1})
		offer, _ := init.JSON["autopay"].(map[string]any)
		if offer == nil || offer["offered"] != true {
			t.Fatalf("no autopay box on the core pay page: %s", init.Body)
		}
		paid := e.c.Client.Must(http.StatusOK, "POST", "/api/v1/portal/pay", map[string]any{"token_id": "synthetic-card-token", "session_token": init.JSON["session_token"],
			"amount_cents": 50_00, "autopay": true, "autopay_cap_cents": offer["default_cap_cents"], "autopay_authorization_text": offer["authorization_text"]})
		autopay, _ := paid.JSON["autopay_id"].(string)
		if autopay == "" {
			t.Fatalf("autopay not on: %s", paid.Body)
		}
		inv := e.invoice(e.m1, "sent")
		sched := e.c.LawPay.Scheduled()
		if len(sched) != 1 || sched[0].Status != "ACTIVE" {
			t.Fatalf("scheduled %+v", sched)
		}
		var ap struct {
			CapCents int64 `json:"cap_cents"`
		}
		if err := jsonInto(e.c.Client.Must(http.StatusOK, "GET", "/api/v1/invoice-autopay/"+autopay, nil).Body, &ap); err != nil {
			t.Fatal(err)
		}

		home := e.get("/client/home", e.tok(casey))
		want(t, home, http.StatusOK)
		has(t, home.Body, `data-autopay="`+autopay+`"`, "Autopay is on, up to "+dollarsOf(ap.CapCents)+" per invoice.",
			"Invoice "+e.invoiceNumber(inv)+": "+dollarsOf(sched[0].AmountCents)+" on "+dayOf(sched[0].Start), "Turn off autopay")
		// No autopay form in the portal: the box lives on the core pay page.
		lacks(t, home.Body, `name="autopay"`, `name="autopay_cap_cents"`)

		r := e.get("/api/autopay", e.tok(casey))
		want(t, r, http.StatusOK)
		has(t, r.Body, autopay)
		// Another client can neither see nor stop it.
		r = e.get("/api/autopay", e.tok(drew))
		want(t, r, http.StatusOK)
		lacks(t, r.Body, autopay)
		if r := e.postJSON("/api/autopay/"+autopay+"/stop", e.tok(drew), nil); r.Code != http.StatusNotFound {
			t.Fatalf("another client stops autopay: %d %s", r.Code, r.Body)
		}
		if r := e.postForm("/client/autopay/"+autopay+"/stop", e.tok(sam), url.Values{"matter_id": {e.m1}}); r.Code != http.StatusNotFound {
			t.Fatalf("staff stops autopay: %d", r.Code)
		}
		if s := e.c.LawPay.Scheduled(); s[0].Status != "ACTIVE" {
			t.Fatalf("refused stops cancelled the charge: %+v", s)
		}

		// Turn off autopay, posting exactly the form's fields.
		f := moduleForm(t, home.Body, "Turn off autopay")
		if f.Method != http.MethodPost || len(f.Fields) != 1 || f.Fields.Get("matter_id") != e.m1 {
			t.Fatalf("stop form %+v", f)
		}
		done := e.submit(f)
		want(t, done, http.StatusOK)
		has(t, done.Body, "<h1>Autopay is off</h1>", m1Label, "1 scheduled charge was cancelled.", "Back to the dashboard", "See your invoices")
		lacks(t, done.Body, `{"id"`, `"cancelled_charges"`)
		if s := e.c.LawPay.Scheduled(); s[0].Status != "CANCELED" {
			t.Fatalf("LawPay charge after stop: %+v", s)
		}
		if st, _ := e.c.Client.Must(http.StatusOK, "GET", "/api/v1/invoice-autopay/"+autopay, nil).JSON["status"].(string); st != "stopped" {
			t.Fatalf("core autopay status %q", st)
		}
		home = e.get("/client/home", e.tok(casey))
		lacks(t, home.Body, `data-autopay="`+autopay+`"`, "Turn off autopay")
	})

	t.Run("MOD-CPT-03", func(t *testing.T) {
		// A processor module without payment.plans.v1 becomes the firm's processor. The
		// core keeps each plan on the processor it was made with, so the LawPay plan
		// Avery authorized keeps running, and the core still lists it to its payer and
		// serves its card page. The card shows it; every page still draws.
		e.installProcessor()
		if p, _ := e.c.Client.Must(http.StatusOK, "GET", "/api/v1/payments/hosted-fields", nil).JSON["processor"].(string); p != "pay-proc" {
			t.Fatalf("processor override not in effect: %q", p)
		}
		var core struct {
			Processor string `json:"processor"`
			Status    string `json:"status"`
		}
		if err := jsonInto(e.c.Client.Must(http.StatusOK, "GET", "/api/v1/payment-plans/"+offered.ID, nil).Body, &core); err != nil {
			t.Fatal(err)
		}
		if core.Processor != "lawpay" || core.Status != "active" {
			t.Fatalf("the core's plan after the override: %+v", core)
		}
		e.setActive(casey, e.m1)
		for _, who := range []string{casey, drew} {
			for _, path := range pages {
				if r := e.get(path, e.tok(who)); r.Code != http.StatusOK {
					t.Errorf("%s %s with a processor override = %d", who, path, r.Code)
				}
			}
		}
		method := e.portalLink("payment_method", offered.ID)
		home := e.get("/client/home", e.tok(casey))
		has(t, home.Body, "Payment plans", `data-plan="`+offered.ID+`"`, `data-plan-status="active"`,
			`target="_top" href="`+html.EscapeString(method)+`">Update card or bank account</a>`)
		if u, _ := url.Parse(method); e.c.Client.Do("GET", u.Path, nil).Code != http.StatusOK {
			t.Fatal("core method page under the override")
		}
		cards, ok := e.planCards(casey, e.m1)
		if !ok || len(cards) != 1 || cards[0].ID != offered.ID || cards[0].URL != method {
			t.Fatalf("plans API under the override %+v %v", cards, ok)
		}
		lacks(t, e.get("/client/home", e.tok(drew)).Body, "Payment plans", "data-plan=")
	})

	t.Run("forms", func(t *testing.T) {
		// Every module form on the dashboard and the result page posts what it carries.
		e.c.Admin.Must(http.StatusOK, "PATCH", "/api/v1/settings/payments.processor", map[string]any{"value": "lawpay"})
		home := e.get("/client/home", e.tok(casey))
		want(t, home, http.StatusOK)
		for _, f := range forms(home.Body) {
			if !strings.HasPrefix(f.Action, "/m/"+ID+"/") {
				continue
			}
			if r := e.submit(f); r.Code >= http.StatusBadRequest {
				t.Errorf("form %s = %d %s", f.Action, r.Code, r.Body)
			}
		}
	})

	t.Run("no secrets", func(t *testing.T) {
		for _, path := range append(pages, "/api/payment-plans", "/api/autopay") {
			noSecrets(t, path, e.get(path, e.tok(casey)).Body)
		}
		db := e.c.ModuleDB(ID)
		rows, err := db.Query(`SELECT quote_ident(table_schema) || '.' || quote_ident(table_name) FROM information_schema.tables
			WHERE table_type = 'BASE TABLE' AND table_schema = current_schema()`)
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, n)
		}
		rows.Close()
		if len(tables) == 0 {
			t.Fatal("no module tables read")
		}
		for _, table := range tables {
			var dump string
			if err := db.QueryRow(`SELECT COALESCE(string_agg(row_to_json(t)::text, ''), '') FROM ` + table + ` t`).Scan(&dump); err != nil {
				t.Fatalf("%s: %v", table, err)
			}
			noSecrets(t, table, dump)
		}
	})
}

// TestMODCPT03PlansHidden is MOD-CPT-03 when the core gives the portal no plans: the
// admin declined payments:read and a processor module without payment.plans.v1 is the
// firm's processor. The core refuses the plan and autopay reads, so no plan card or
// autopay shows, the JSON says available is false, and every page still draws.
func TestMODCPT03PlansHidden(t *testing.T) {
	e := newEnv(t, "payments:read", "payments:write")
	e.c.EnablePaymentPlans()
	firstOn := time.Now().UTC().AddDate(0, 0, 10).Format("2006-01-02")
	plan := e.c.OfferPaymentPlan(e.m1, e.cCasey, 600_00, 0, 3, "month", firstOn)
	e.installProcessor()
	e.setActive(casey, e.m1)
	if r := e.c.ModuleClient(ID).Do("GET", "/api/v1/payment-plans?matter_id="+e.m1, nil); r.Code < http.StatusBadRequest {
		t.Fatalf("the core lists plans to the module without payments:read: %d", r.Code)
	}
	for _, who := range []string{casey, drew} {
		for _, path := range []string{"/client/home", "/client/documents", "/client/invoices", "/client/account", "/client/messages"} {
			r := e.get(path, e.tok(who))
			if r.Code != http.StatusOK {
				t.Errorf("%s %s with plans hidden = %d", who, path, r.Code)
			}
			lacks(t, r.Body, "Payment plans", "data-plan=", plan.ID, "Review and authorize", "Update card", "Autopay is on")
		}
	}
	cards, ok := e.planCards(casey, e.m1)
	if ok || len(cards) != 0 {
		t.Fatalf("plans API with plans hidden: %+v available=%v", cards, ok)
	}
	r := e.get("/api/dashboard", e.tok(casey))
	want(t, r, http.StatusOK)
	has(t, r.Body, `"payment_plans":[]`, `"autopays":[]`)
}
