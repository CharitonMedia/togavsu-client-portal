package portal_test

import (
	"net/http"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// The JSON endpoints that match the client pages, the staff new-message form and the
// staff widget: each answers what its page shows, refuses a missing or invalid context
// token, and refuses the wrong role or a matter behind a wall.

type pageCall struct {
	method, path string
	body         any
}

func (e *env) call(c pageCall, tok string) resp {
	if c.method == http.MethodPost {
		return e.postJSON(c.path, tok, c.body)
	}
	return e.get(c.path, tok)
}

func TestPageAPIsRefuseBadTokensAndRoles(t *testing.T) {
	e := newEnv(t)
	client := []pageCall{
		{http.MethodGet, "/api/matters", nil},
		{http.MethodGet, "/api/dashboard", nil},
		{http.MethodGet, "/api/documents?matter_id=" + e.m1.ID, nil},
		{http.MethodPost, "/api/documents/" + e.f1Shared.ID + "/view", map[string]any{}},
		{http.MethodGet, "/api/invoices", nil},
		{http.MethodGet, "/api/invoices/" + e.i1.ID, nil},
		{http.MethodGet, "/api/account", nil},
		{http.MethodPost, "/api/account", map[string]any{"email": "casey@example.test"}},
	}
	staff := []pageCall{
		{http.MethodGet, "/api/thread-options", nil},
		{http.MethodGet, "/api/widget", nil},
	}
	for _, c := range append(append([]pageCall{}, client...), staff...) {
		if r := e.call(c, ""); r.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with no token = %d, want 401", c.method, c.path, r.Code)
		}
		if r := e.call(c, "not-a-token"); r.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with an invalid token = %d, want 401", c.method, c.path, r.Code)
		}
		if r := e.call(c, e.fc.Token("another-module", e.casey.ID, "", 0)); r.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with another module's token = %d, want 401", c.method, c.path, r.Code)
		}
	}
	for _, c := range client {
		for _, u := range []*fakecore.User{e.avery, e.ann, e.cal} {
			if r := e.call(c, e.tok(u)); r.Code != http.StatusNotFound {
				t.Errorf("%s %s as %s = %d, want 404", c.method, c.path, u.Name, r.Code)
			}
		}
	}
	for _, c := range staff {
		for _, u := range []*fakecore.User{e.casey, e.cal} {
			if r := e.call(c, e.tok(u)); r.Code != http.StatusNotFound {
				t.Errorf("%s %s as %s = %d, want 404", c.method, c.path, u.Name, r.Code)
			}
		}
	}
}

func TestClientPageAPIs(t *testing.T) {
	e := newEnv(t)
	casey := e.tok(e.casey)
	e.fc.SetTrust(e.cCasey.ID, e.m1.ID, 50000)
	e.fc.Lock(func() { e.fc.Payments.Ready = true })

	t.Run("matters", func(t *testing.T) {
		var out struct {
			Data   []struct{ ID string } `json:"data"`
			Active *string               `json:"active_matter_id"`
		}
		r := e.get("/api/matters", casey)
		want(t, r, http.StatusOK)
		r.json(t, &out)
		got := map[string]bool{}
		for _, m := range out.Data {
			got[m.ID] = true
		}
		if len(out.Data) != 3 || !got[e.m1.ID] || !got[e.m3.ID] || !got[e.m4.ID] || got[e.m2.ID] {
			t.Errorf("Casey's matters = %+v, want M1, M3 and M4", out.Data)
		}
		if out.Active != nil {
			t.Errorf("active matter = %q before Casey chose one", *out.Active)
		}
		// With several matters and none chosen, the documents list needs a matter.
		r = e.get("/api/documents", casey)
		want(t, r, http.StatusBadRequest)
		has(t, r.Body, "matter_required")
		e.setActive(e.casey, e.m1.ID)
		want(t, e.get("/api/matters", casey), http.StatusOK)
		e.get("/api/matters", casey).json(t, &out)
		if out.Active == nil || *out.Active != e.m1.ID {
			t.Errorf("active matter = %v, want M1", out.Active)
		}
	})

	t.Run("dashboard", func(t *testing.T) {
		var out struct {
			AccessEnded bool    `json:"access_ended"`
			Active      *string `json:"active_matter_id"`
			NewDocs     int     `json:"new_documents"`
			BalanceDue  int64   `json:"balance_due_cents"`
			Trust       int64   `json:"trust_balance_cents"`
			DepositOK   bool    `json:"deposits_enabled"`
			DepositLink string  `json:"deposit_link"`
		}
		r := e.get("/api/dashboard?matter_id="+e.m1.ID, casey)
		want(t, r, http.StatusOK)
		r.json(t, &out)
		if out.AccessEnded || out.Active == nil || *out.Active != e.m1.ID {
			t.Errorf("dashboard = %+v, want M1 active", out)
		}
		if out.NewDocs != 2 || out.BalanceDue != 100000 || out.Trust != 50000 {
			t.Errorf("dashboard counts = %+v, want 2 new documents, $1,000.00 due, $500.00 in trust", out)
		}
		if !out.DepositOK || out.DepositLink == "" {
			t.Errorf("dashboard deposit = %v %q, want a deposit link", out.DepositOK, out.DepositLink)
		}
		page := e.get("/client/home?matter_id="+e.m1.ID, casey)
		want(t, page, http.StatusOK)
		has(t, page.Body, `data-new-docs="2"`, `data-balance="100000"`, `data-trust="50000"`)
		want(t, e.get("/api/dashboard?matter_id="+e.m2.ID, casey), http.StatusNotFound)

		// A client with no matter left sees access ended and the firm's phone and email.
		lone := e.fc.AddContact("Lee Former", "lee@example.test")
		lee := e.clientUser(lone, "lee@example.test")
		var ended struct {
			AccessEnded bool `json:"access_ended"`
			Firm        struct {
				Phone string `json:"phone"`
				Email string `json:"email"`
			} `json:"firm"`
		}
		r = e.get("/api/dashboard", e.tok(lee))
		want(t, r, http.StatusOK)
		r.json(t, &ended)
		if !ended.AccessEnded || ended.Firm.Phone != "555-0100" || ended.Firm.Email != "office@example.test" {
			t.Errorf("access-ended dashboard = %s", r.Body)
		}
	})

	t.Run("documents and view", func(t *testing.T) {
		type doc struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			New          bool   `json:"new"`
			DownloadPath string `json:"download_path"`
		}
		list := func() map[string]doc {
			var out struct {
				Data []doc `json:"data"`
			}
			r := e.get("/api/documents?matter_id="+e.m1.ID, casey)
			want(t, r, http.StatusOK)
			r.json(t, &out)
			m := map[string]doc{}
			for _, d := range out.Data {
				m[d.ID] = d
			}
			return m
		}
		docs := list()
		if len(docs) != 2 || !docs[e.f1Shared.ID].New || !docs[e.f1Second.ID].New {
			t.Fatalf("documents = %+v, want the two shared documents, both new", docs)
		}
		if docs[e.f1Shared.ID].DownloadPath == "" {
			t.Error("document has no download path")
		}
		r := e.postJSON("/api/documents/"+e.f1Shared.ID+"/view", casey, map[string]any{})
		want(t, r, http.StatusOK)
		has(t, r.Body, "disposition=inline")
		if docs := list(); docs[e.f1Shared.ID].New || !docs[e.f1Second.ID].New {
			t.Errorf("after viewing, documents = %+v, want only the viewed one cleared", docs)
		}
		for _, f := range []*fakecore.File{e.f1Plain, e.f1Atty, e.f2} {
			if r := e.postJSON("/api/documents/"+f.ID+"/view", casey, map[string]any{}); r.Code != http.StatusNotFound {
				t.Errorf("view %s = %d, want 404", f.Name, r.Code)
			}
		}
		want(t, e.get("/api/documents?matter_id="+e.m2.ID, casey), http.StatusNotFound)
	})

	t.Run("invoices", func(t *testing.T) {
		var out struct {
			Data []struct {
				ID      string `json:"id"`
				Status  string `json:"status"`
				PayLink string `json:"pay_link"`
			} `json:"data"`
		}
		r := e.get("/api/invoices?matter_id="+e.m1.ID, casey)
		want(t, r, http.StatusOK)
		r.json(t, &out)
		if len(out.Data) != 1 || out.Data[0].ID != e.i1.ID || out.Data[0].Status != "sent" || out.Data[0].PayLink == "" {
			t.Fatalf("invoices = %s, want INV-101, still sent, with a pay link", r.Body)
		}
		var one struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		r = e.get("/api/invoices/"+e.i1.ID, casey)
		want(t, r, http.StatusOK)
		r.json(t, &one)
		if one.ID != e.i1.ID || one.Status != "viewed" {
			t.Errorf("opened invoice = %+v, want INV-101 viewed", one)
		}
		for _, id := range []string{e.i1Draft.ID, e.i1Void.ID, e.i2.ID, guessedID, "not-an-id"} {
			if r := e.get("/api/invoices/"+id, casey); r.Code != http.StatusNotFound {
				t.Errorf("GET invoice %s = %d, want 404", id, r.Code)
			}
		}
	})

	t.Run("account", func(t *testing.T) {
		type account struct {
			Contact struct {
				Email   string `json:"email"`
				Phone   string `json:"phone"`
				Address struct {
					City string `json:"city"`
				} `json:"address"`
			} `json:"contact"`
			DepositOK bool `json:"deposits_enabled"`
		}
		var got account
		r := e.get("/api/account", casey)
		want(t, r, http.StatusOK)
		r.json(t, &got)
		if got.Contact.Email != "casey@example.test" || !got.DepositOK {
			t.Errorf("account = %s", r.Body)
		}
		r = e.postJSON("/api/account", casey, map[string]any{"phone": "+12025550105", "address": map[string]string{"line1": "1 Main St", "city": "Macon"}})
		want(t, r, http.StatusOK)
		r = e.get("/api/account", casey)
		r.json(t, &got)
		if got.Contact.Email != "casey@example.test" || got.Contact.Phone != "+12025550105" || got.Contact.Address.City != "Macon" {
			t.Errorf("after saving, account = %s, want the email kept and the phone and city saved", r.Body)
		}
		r = e.postJSON("/api/account", casey, map[string]any{"phone": "12"})
		want(t, r, http.StatusBadRequest)
		has(t, r.Body, "validation_failed", "Phone:")
		r = e.postJSON("/api/account", casey, map[string]any{"email": "not an email"})
		want(t, r, http.StatusBadRequest)
		has(t, r.Body, "Email: check this field")
		want(t, e.postJSON("/api/account", casey, "not an object"), http.StatusBadRequest)
		want(t, e.get("/api/account?matter_id="+e.m2.ID, casey), http.StatusNotFound)
	})
}

func TestStaffPageAPIs(t *testing.T) {
	e := newEnv(t)
	avery, sam := e.tok(e.avery), e.tok(e.sam)

	t.Run("thread options", func(t *testing.T) {
		var open struct {
			Max     int                   `json:"max_chars"`
			Matters []struct{ ID string } `json:"matters"`
		}
		r := e.get("/api/thread-options", avery)
		want(t, r, http.StatusOK)
		r.json(t, &open)
		if open.Max <= 0 || len(open.Matters) == 0 {
			t.Errorf("thread options = %s, want open matters and the longest message", r.Body)
		}
		var one struct {
			Matter  struct{ ID string }         `json:"matter"`
			Clients []struct{ ID, Name string } `json:"clients"`
			Files   []struct {
				ID string `json:"id"`
			} `json:"files"`
		}
		r = e.get("/api/thread-options?matter_id="+e.m1.ID, avery)
		want(t, r, http.StatusOK)
		r.json(t, &one)
		if one.Matter.ID != e.m1.ID || len(one.Clients) != 1 || one.Clients[0].ID != e.cCasey.ID || one.Clients[0].Name != "Casey Client" {
			t.Errorf("thread options for M1 = %s", r.Body)
		}
		files := map[string]bool{}
		for _, f := range one.Files {
			files[f.ID] = true
		}
		if !files[e.f1Plain.ID] || !files[e.f1Shared.ID] || files[e.f1Atty.ID] {
			t.Errorf("attachable files = %v, want firm documents but not attorney-only ones", files)
		}
		// M4 is walled to Avery; Sam is behind the wall.
		want(t, e.get("/api/thread-options?matter_id="+e.m4.ID, sam), http.StatusNotFound)
		want(t, e.get("/api/thread-options?matter_id="+e.m4.ID, avery), http.StatusOK)
	})

	t.Run("widget", func(t *testing.T) {
		th, _ := e.startThread(e.casey, e.m1.ID, "", "Question", "When is the signing?")
		var out struct {
			Unread int `json:"unread"`
			Data   []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		r := e.get("/api/widget", avery)
		want(t, r, http.StatusOK)
		r.json(t, &out)
		if out.Unread != 1 || len(out.Data) != 1 || out.Data[0].ID != th.ID {
			t.Errorf("widget = %s, want Casey's one unread message", r.Body)
		}
		page := e.get("/staff/widget", avery)
		want(t, page, http.StatusOK)
		has(t, page.Body, `data-unread="1"`, th.ID)
		e.startThread(e.casey, e.m4.ID, "", "Walled", "About the walled matter")
		want(t, e.get("/api/widget?matter_id="+e.m4.ID, sam), http.StatusNotFound)
		r = e.get("/api/widget", sam)
		want(t, r, http.StatusOK)
		lacks(t, r.Body, "Walled")
	})
}
