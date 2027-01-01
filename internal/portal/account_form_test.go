package portal_test

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/portal"
)

// contactBackend keeps the real module handlers and fake core access checks, while
// allowing a core validation reply or inspection of the JSON sent to self-contact.
func contactBackend(t *testing.T, e *env, patch func(http.ResponseWriter, *http.Request) bool) {
	t.Helper()
	core := e.fc.Handler()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch && r.URL.Path == "/api/v1/me/contact" && patch(w, r) {
			return
		}
		core.ServeHTTP(w, r)
	}))
	t.Cleanup(backend.Close)
	e.h = portal.New(portal.Config{Core: backend.URL, Token: e.fc.ModuleToken, DB: e.db.Module, Now: e.clock, Log: t.Logf}).Handler()
}

func TestAccountPhoneForm(t *testing.T) {
	e := newEnv(t)
	e.fc.Lock(func() { e.fc.Firm["address"] = "123 Main Street, Washington, DC 20001, USA" })
	tok := e.tok(e.casey)
	page := e.get("/client/account?edit=1", tok)
	want(t, page, http.StatusOK)
	sandboxHTML(t, page.Body)
	form := page.Body[strings.Index(page.Body, `<form method="post" action="/m/client-portal/client/account`):]
	action := formAction(t, form)
	post := func(phone string) resp {
		return e.postForm(action, "", url.Values{"email": {"casey@example.test"}, "phone": {phone}, "line1": {"123 Main St"}, "city": {"Washington"}})
	}
	for _, phone := range []string{"202-555-0105", "(202) 555-0105", "202.555.0105", "1 (202) 555-0105", "+12025550105"} {
		r := post(phone)
		want(t, r, http.StatusOK)
		has(t, html.UnescapeString(r.Body), "Saved.", `name="phone" value="+12025550105"`)
		var contact portal.MyContact
		e.coreGet("/api/v1/me/contact", tok).json(t, &contact)
		if contact.Phone != "+12025550105" {
			t.Errorf("%q saved as %q", phone, contact.Phone)
		}
	}
	for _, phone := range []string{"555-0105", "invalid", "+0123456", "202-555-0105 ext 9"} {
		r := post(phone)
		want(t, r, http.StatusBadRequest)
		has(t, html.UnescapeString(r.Body), "Phone:", `name="phone" value="`+phone+`"`)
		lacks(t, r.Body, "Check the email", "Saved.")
		var contact portal.MyContact
		e.coreGet("/api/v1/me/contact", tok).json(t, &contact)
		if contact.Phone != "+12025550105" {
			t.Errorf("invalid phone changed saved contact: %+v", contact)
		}
	}
	r := post("")
	want(t, r, http.StatusOK)
	has(t, r.Body, "Saved.", `name="phone" value=""`)
	var contact portal.MyContact
	e.coreGet("/api/v1/me/contact", tok).json(t, &contact)
	if contact.Phone != "" {
		t.Errorf("clear left phone %q", contact.Phone)
	}
	e.fc.Lock(func() {
		if old, current := e.cCasey.History[len(e.cCasey.History)-2], e.cCasey.History[len(e.cCasey.History)-1]; old.Phone != "+12025550105" || old.EffectiveTo == 0 || current.Phone != "" {
			t.Errorf("clear did not preserve contact history: %+v", e.cCasey.History)
		}
	})
	// A non-US or unknown firm must not acquire a US country code by guessing.
	for _, address := range []string{"123 Main Street, Washington, DC 20001", "10 Downing Street, London, UK", ""} {
		e.fc.Lock(func() { e.fc.Firm["address"] = address })
		r := post("202-555-0105")
		if strings.Contains(address, "DC 20001") {
			want(t, r, http.StatusOK)
		} else {
			want(t, r, http.StatusBadRequest)
			has(t, r.Body, "Phone:")
		}
		want(t, post("+442079460123"), http.StatusOK)
	}
}

func TestAccountCoreValidationFields(t *testing.T) {
	e := newEnv(t)
	var field string
	var patchCount int
	contactBackend(t, e, func(w http.ResponseWriter, r *http.Request) bool {
		patchCount++
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation", "field": field, "message": "invalid field"})
		return true
	})
	for key, label := range map[string]string{"email": "Email", "phone": "Phone", "address.line1": "Address", "address.line2": "Address line 2", "address.city": "City", "address.region": "State", "address.postal_code": "ZIP", "address.country": "Country"} {
		field = key
		r := e.postForm("/client/account", e.tok(e.casey), url.Values{"email": {"casey@example.test"}, "phone": {"+12025550105"}, "line1": {"123 Main St"}})
		want(t, r, http.StatusBadRequest)
		has(t, r.Body, label+":")
		lacks(t, r.Body, "Check the email address", "Saved.")
	}
	if patchCount != 8 {
		t.Errorf("field tests made %d core calls, want 8", patchCount)
	}
	// The current core rejects phone removal. Do not claim success or blame email.
	field = "phone"
	r := e.postForm("/client/account", e.tok(e.casey), url.Values{"email": {"casey@example.test"}, "phone": {""}})
	want(t, r, http.StatusBadRequest)
	has(t, r.Body, "Phone:", "cannot remove")
	lacks(t, r.Body, "Saved.", "Check the email")
	e.fc.Lock(func() {
		if len(e.cCasey.History) != 1 {
			t.Errorf("rejected clear changed history: %+v", e.cCasey.History)
		}
	})
}

func TestAccountSelfContactPayload(t *testing.T) {
	e := newEnv(t)
	tok := e.tok(e.casey)
	var payload map[string]json.RawMessage
	contactBackend(t, e, func(w http.ResponseWriter, r *http.Request) bool {
		raw, _ := io.ReadAll(r.Body)
		payload = nil
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Error(err)
		}
		r.Body = io.NopCloser(strings.NewReader(string(raw)))
		return false
	})
	r := e.postForm("/client/account", tok, url.Values{"email": {"casey@example.test"}, "phone": {""}, "line1": {"123 Main St"}, "city": {"Washington"}})
	want(t, r, http.StatusOK)
	if string(payload["phone"]) != `""` || payload["address"] == nil || payload["mailing_address"] != nil {
		t.Errorf("self-contact PATCH has wrong keys: %s", payload)
	}
	has(t, r.Body, `name="line1" value="123 Main St"`, `name="city" value="Washington"`)
	// Saving an email when there is no phone or address must not send an empty
	// phone/address to a core that rejects those optional fields when supplied.
	e.fc.Lock(func() {
		e.cCasey.History[len(e.cCasey.History)-1].Line1 = ""
		e.cCasey.History[len(e.cCasey.History)-1].City = ""
	})
	want(t, e.postForm("/client/account", tok, url.Values{"email": {"casey@example.test"}}), http.StatusOK)
	if payload["phone"] != nil || payload["address"] != nil {
		t.Errorf("absent contact fields should be omitted: %s", payload)
	}
}
