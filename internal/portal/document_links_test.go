package portal_test

import (
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

func TestDocumentLinkNames(t *testing.T) {
	e := newEnv(t)
	e.setActive(e.casey, e.m1.ID)
	// Quotes and markup in names must stay inside escaped attribute values.
	name := `Client "A" & <draft>.pdf`
	e.fc.Lock(func() { e.f1Shared.Name = name })
	e.fc.Provider = fakecore.Provider{Installed: true, Signatures: []map[string]any{
		{"file_id": e.f1Shared.ID, "signing_request_id": "sr-casey", "matter_id": e.m1.ID, "signer_contact_id": e.cCasey.ID, "status": "awaiting_client"},
		{"file_id": e.f1Second.ID, "signing_request_id": "sr-other", "matter_id": e.m1.ID, "signer_contact_id": e.cJordan.ID, "status": "awaiting_client"},
	}}
	page := e.get("/client/documents", e.tok(e.casey))
	want(t, page, http.StatusOK)
	sandboxHTML(t, page.Body)
	for _, doc := range []*fakecore.File{e.f1Shared, e.f1Second} {
		row := regexp.MustCompile(`(?s)<li class="row" data-file="` + doc.ID + `".*?</li>`).FindString(page.Body)
		for _, action := range []string{"View", "Download"} {
			assertLinkName(t, row, action, action+" "+doc.Name)
		}
		if doc.ID == e.f1Shared.ID {
			assertLinkName(t, row, "Sign", "Sign "+doc.Name)
		} else {
			lacks(t, row, ">Sign</a>", "sr-other")
		}
	}
	lacks(t, page.Body, `<draft>`, e.f1Plain.Name, e.f1Atty.Name)
	home := e.get("/client/home", e.tok(e.casey))
	want(t, home, http.StatusOK)
	assertLinkName(t, home.Body, "Sign", "Sign "+name)
	// Signing remains absent when the provider is unavailable.
	e.fc.Provider.Installed = false
	for _, path := range []string{"/client/documents", "/client/home"} {
		page := e.get(path, e.tok(e.casey))
		want(t, page, http.StatusOK)
		lacks(t, page.Body, ">Sign</a>", "sr-casey", `aria-label="Sign `)
	}
}

func assertLinkName(t *testing.T, body, action, want string) {
	t.Helper()
	links := regexp.MustCompile(`<a\b[^>]*>(?:<svg[^>]*>(?:<[^>]*>)*<span>)?`+action+`(?:</span>)?</a>`).FindAllString(body, -1)
	for _, link := range links {
		label := regexp.MustCompile(`aria-label="([^"]*)"`).FindStringSubmatch(link)
		if label != nil && html.UnescapeString(label[1]) == want {
			return
		}
	}
	t.Errorf("no %s link named %q in %s", action, want, strings.Join(links, ", "))
}
