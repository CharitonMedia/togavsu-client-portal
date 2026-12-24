package portal_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// An attorney-only file is read by every admin, attorney and staff user and by no
// accountant. The flag is no second veto on sharing: a client reads the file by Share
// with Client alone, so an unshared one stays hidden and a staff attachment shares it
// (MOD-CPT-04 and MOD-CPT-05).
func TestAttorneyOnlyFiles(t *testing.T) {
	e := newEnv(t)
	for _, u := range []*fakecore.User{e.ann, e.avery, e.sam} {
		tok := e.tok(u)
		want(t, e.coreGet("/api/v1/files/"+e.f1Atty.ID, tok), http.StatusOK)
		list := e.coreGet("/api/v1/files?matter_id="+e.m1.ID, tok)
		want(t, list, http.StatusOK)
		if !strings.Contains(list.Body, e.f1Atty.ID) {
			t.Errorf("%s's file list lacks the attorney-only file: %s", u.Name, list.Body)
		}
	}
	for _, u := range []*fakecore.User{e.cal, e.casey} {
		tok := e.tok(u)
		want(t, e.coreGet("/api/v1/files/"+e.f1Atty.ID, tok), http.StatusNotFound)
		if list := e.coreGet("/api/v1/files?matter_id="+e.m1.ID, tok); strings.Contains(list.Body, e.f1Atty.ID) {
			t.Errorf("%s's file list holds the attorney-only file", u.Name)
		}
	}

	// Sam sends the file to Casey: attaching is the share.
	r := e.postJSON("/api/threads", e.tok(e.sam), map[string]any{"matter_id": e.m1.ID, "contact_id": e.cCasey.ID, "body": "Notes.", "file_ids": []string{e.f1Atty.ID}})
	want(t, r, http.StatusCreated)
	if !e.f1Atty.Shared || !e.f1Atty.AttorneyOnly {
		t.Errorf("after the attachment: shared=%v attorney_only=%v, want both true", e.f1Atty.Shared, e.f1Atty.AttorneyOnly)
	}
	want(t, e.coreGet("/api/v1/files/"+e.f1Atty.ID, e.tok(e.casey)), http.StatusOK)
	// The accountant still can't read it.
	want(t, e.coreGet("/api/v1/files/"+e.f1Atty.ID, e.tok(e.cal)), http.StatusNotFound)
}
