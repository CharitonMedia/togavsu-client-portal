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
