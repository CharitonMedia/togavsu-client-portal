package portal_test

import (
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestUploadFormFeedback(t *testing.T) {
	e := newEnv(t)
	e.setActive(e.casey, e.m1.ID)
	page := e.get("/client/documents", e.tok(e.casey))
	want(t, page, http.StatusOK)
	form := regexp.MustCompile(`(?s)<form id="upload-form".*?</form>`).FindString(page.Body)
	has(t, form, `type="file"`, `required`, `aria-describedby="upload-results"`, `id="upload-results" aria-live="polite"`)
	sandboxHTML(t, page.Body)

	// Execute the actual script served by the handler, including its event binding.
	js := e.get("/static/portal.js", "")
	want(t, js, http.StatusOK)
	cmd := exec.Command("node", "testdata/upload_form.cjs")
	cmd.Stdin = strings.NewReader(js.Body)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("upload script: %v\n%s", err, out)
	}
}

func TestUploadWithoutSelection(t *testing.T) {
	e := newEnv(t)
	tok := e.tok(e.casey)
	before := e.fc.FileCount()
	for _, query := range []string{"", "?matter_id=" + e.m1.ID, "?matter_id=" + e.m1.ID + "&name=&size=0"} {
		r := e.do(http.MethodPost, "/client/upload"+query, tok, nil, "application/octet-stream")
		want(t, r, http.StatusBadRequest)
		var body struct{ Message string }
		r.json(t, &body)
		if body.Message != "Choose at least one file to upload." {
			t.Errorf("empty selection %q: %q", query, body.Message)
		}
	}
	if e.fc.FileCount() != before || e.dbCount(`SELECT COUNT(*) FROM mod_client_portal.client_uploads`) != 0 {
		t.Error("empty selection left a file or upload ledger record")
	}
	// A selected empty file remains a different, readable refusal.
	r := e.upload(tok, e.m1.ID, "empty.pdf", nil)
	want(t, r, http.StatusBadRequest)
	has(t, r.Body, "That file was empty.")
	want(t, e.upload(tok, e.m1.ID, "Chosen.pdf", pdfBytes), http.StatusCreated)
	if e.fc.FileCount() != before+1 || e.dbCount(`SELECT COUNT(*) FROM mod_client_portal.client_uploads`) != 1 {
		t.Error("selected file did not land exactly once")
	}
	// Authentication still runs before upload validation.
	unauthenticated := e.do(http.MethodPost, "/client/upload", "", nil, "application/octet-stream")
	want(t, unauthenticated, http.StatusUnauthorized)
}
