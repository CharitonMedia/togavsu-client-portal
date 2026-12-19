package portal_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// An attorney-only file is firm only: every admin, attorney and staff user reads it,
// and no client or accountant does. The portal still never sends one to a client
// (MOD-POR-03 and MOD-POR-23).
func TestFirmOnlyFiles(t *testing.T) {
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

	// Sam reads the file but can't send it to Casey.
	sam := e.tok(e.sam)
	r := e.postJSON("/api/threads", sam, map[string]any{"matter_id": e.m1.ID, "contact_id": e.cCasey.ID, "body": "Notes.", "file_ids": []string{e.f1Atty.ID}})
	want(t, r, http.StatusBadRequest)
	has(t, r.Body, "A document you attached can't be sent.")
}
