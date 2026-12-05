package portal_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func sandboxHTML(t *testing.T, body string) {
	t.Helper()
	for _, pattern := range []string{`(?i)\son[a-z]+\s*=`, `(?i)javascript\s*:`, `(?i)hx-(confirm|prompt)\s*=`, `(?is)<script\b[^>]*>\s*[^<\s]`} {
		if regexp.MustCompile(pattern).MatchString(body) {
			t.Errorf("rendered HTML contains sandbox-incompatible content: %s", pattern)
		}
	}
}

func formAction(t *testing.T, form string) string {
	t.Helper()
	m := regexp.MustCompile(`action="([^"]+)"`).FindStringSubmatch(form)
	if m == nil {
		t.Fatal("form has no action")
	}
	return html.UnescapeString(m[1])
}

func TestHeaderMatterForm(t *testing.T) {
	e := newEnv(t)
	tok := e.tok(e.casey)
	page := e.get("/client/documents", tok)
	want(t, page, http.StatusOK)
	sandboxHTML(t, page.Body)
	lacks(t, page.Body, `id="upload-form"`)
	form := regexp.MustCompile(`(?s)<form class="picker".*?</form>`).FindString(page.Body)
	has(t, form, `method="post"`, `name="matter_id"`, e.m1.ID, e.m3.ID, `name="next" value="/client/documents"`)
	lacks(t, form, "<noscript>")
	if !regexp.MustCompile(`<button[^>]*>[^<]+</button>`).MatchString(form) {
		t.Error("matter selector has no visible submit button")
	}
	action := formAction(t, form)
	// The action URL carries context, so this is an ordinary browser form POST.
	want(t, e.postForm(action, "", url.Values{"matter_id": {e.m2.ID}, "next": {"/client/documents"}}), http.StatusNotFound)
	lacks(t, e.get("/client/documents", tok).Body, `id="upload-form"`)
	for _, matter := range []string{e.m1.ID, e.m3.ID} {
		r := e.postForm(action, "", url.Values{"matter_id": {matter}, "next": {"/client/documents"}})
		want(t, r, http.StatusSeeOther)
		docs := e.get(r.Header.Get("Location"), "")
		want(t, docs, http.StatusOK)
		has(t, docs.Body, `id="upload-form"`, `data-matter="`+matter+`"`)
		// Opening Documents again uses the saved choice.
		has(t, e.get("/client/documents", tok).Body, `data-matter="`+matter+`"`)
	}
	for _, path := range []string{"home", "documents", "invoices", "messages", "account", "pick-matter"} {
		r := e.get("/client/"+path, tok)
		want(t, r, http.StatusOK)
		sandboxHTML(t, r.Body)
	}
	if !strings.Contains(page.Header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Error("page does not retain its script CSP")
	}
}

func TestRetractConfirmationForm(t *testing.T) {
	e := newEnv(t)
	thread, msg := e.startThread(e.sam, e.m1.ID, e.cCasey.ID, "Retraction", "Remove this message")
	tok := e.tok(e.sam)
	path := "/staff/messages/" + msg.ID + "/retract"
	page := e.get("/staff/thread/"+thread.ID, tok)
	want(t, page, http.StatusOK)
	sandboxHTML(t, page.Body)
	form := regexp.MustCompile(`(?s)<form[^>]*action="[^"]*/retract[^"]*".*?</form>`).FindString(page.Body)
	has(t, form, "<button>Retract</button>")
	confirmation := e.postForm(formAction(t, form), "", url.Values{})
	want(t, confirmation, http.StatusOK)
	sandboxHTML(t, confirmation.Body)
	has(t, confirmation.Body, "Retract this message?", `name="confirm" value="yes"`, ">Confirm</button>", ">Cancel</a>")
	_, messages := e.openAs(e.sam, thread.ID)
	if messages[0].Removed {
		t.Error("first click retracted the message before confirmation")
	}
	cancel := regexp.MustCompile(`<a href="([^"]+)">Cancel</a>`).FindStringSubmatch(confirmation.Body)
	if cancel == nil {
		t.Fatal("confirmation has no Cancel link")
	}
	want(t, e.get(html.UnescapeString(cancel[1]), ""), http.StatusOK)
	_, messages = e.openAs(e.sam, thread.ID)
	if messages[0].Removed {
		t.Error("Cancel retracted the message")
	}
	// A forged or omitted confirmation cannot remove anything.
	want(t, e.postForm(path, tok, url.Values{"confirm": {"no"}}), http.StatusOK)
	_, messages = e.openAs(e.sam, thread.ID)
	if messages[0].Removed {
		t.Error("invalid confirmation retracted the message")
	}
	for _, vals := range []url.Values{{}, {"confirm": {"yes"}}} {
		want(t, e.postForm(path, e.tok(e.avery), vals), http.StatusForbidden)
		want(t, e.postForm(path, e.tok(e.casey), vals), http.StatusNotFound)
		want(t, e.postForm("/staff/messages/"+guessedID+"/retract", tok, vals), http.StatusNotFound)
	}
	confirmed := e.postForm(formAction(t, confirmation.Body), "", url.Values{"confirm": {"yes"}})
	want(t, confirmed, http.StatusOK)
	has(t, confirmed.Body, "Message retracted.", "Message removed")
	lacks(t, confirmed.Body, msg.Body, ">Retract</button>")
	_, messages = e.openAs(e.casey, thread.ID)
	if !messages[0].Removed || messages[0].Body != "" {
		t.Errorf("confirmed message = %+v", messages[0])
	}
	for _, path := range []string{"/staff/inbox", "/staff/new", "/staff/search", "/staff/thread/" + thread.ID} {
		r := e.get(path, tok)
		want(t, r, http.StatusOK)
		sandboxHTML(t, r.Body)
	}
}
