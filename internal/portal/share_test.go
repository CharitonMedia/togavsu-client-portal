package portal_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// share turns the core's Share with Client switch on a file on or off, as the firm
// does on the core's file pages.
func (e *env) share(f *fakecore.File, on bool) {
	e.fc.Lock(func() { f.Shared = on })
}

// download asks the core for the file's current version as the user, the address the
// portal's Download and View links open.
func (e *env) download(u *fakecore.User, f *fakecore.File) int {
	return e.coreGet("/api/v1/files/"+f.ID+"/versions/"+f.VersionID+"/download?disposition=attachment", e.tok(u)).Code
}

// attachmentRows counts the stored attachment links of a file.
func (e *env) attachmentRows(f *fakecore.File) int {
	return e.dbCount(`SELECT COUNT(*) FROM mod_client_portal.message_attachments WHERE file_id = $1`, f.ID)
}

// The core's per-document Share with Client switch is the portal's one sharing
// control: a staff attachment turns it on, the portal reads by it alone, and turning it
// off takes the document back. The same cases run on the real core in
// internal/acceptance.
func TestSingleShareControl(t *testing.T) {
	e := newEnv(t)
	e.setActive(e.casey, e.m1.ID)
	casey := e.tok(e.casey)
	var th string

	t.Run("MOD-CPT-04", func(t *testing.T) {
		// The picker offers the attorney-only file, marked not shared yet.
		page := e.get("/staff/new?matter_id="+e.m1.ID, e.tok(e.sam))
		want(t, page, http.StatusOK)
		has(t, page.Body, e.f1Atty.ID, e.f1Atty.Name+" (not shared yet)", "attaching shares the document with the client")
		// The portal has no sharing control of its own beside the attachment.
		lacks(t, page.Body, "attorney_only", `name="shared_with_client"`)
		thread, msg := e.startThread(e.sam, e.m1.ID, e.cCasey.ID, "Notes", "Here are the notes.", e.f1Atty.ID)
		th = thread.ID
		if len(msg.Attachments) != 1 || msg.Attachments[0].FileID != e.f1Atty.ID {
			t.Errorf("attachments = %+v", msg.Attachments)
		}
		if !e.f1Atty.Shared || !e.f1Atty.AttorneyOnly {
			t.Errorf("shared=%v attorney_only=%v, want the switch on and attorney_only untouched", e.f1Atty.Shared, e.f1Atty.AttorneyOnly)
		}
		if n := e.fc.Count("client_portal.file_sent_to_client"); n != 1 {
			t.Errorf("%d sent-to-client rows, want 1", n)
		}
	})

	t.Run("MOD-CPT-05", func(t *testing.T) {
		docs := e.get("/client/documents", casey)
		want(t, docs, http.StatusOK)
		has(t, docs.Body, e.f1Atty.Name, e.f1Shared.Name)
		lacks(t, docs.Body, e.f1Plain.Name)
		want(t, e.get("/client/documents/"+e.f1Atty.ID+"/view", casey), http.StatusSeeOther)
		if c := e.download(e.casey, e.f1Atty); c != http.StatusOK {
			t.Errorf("Casey's download of the shared attorney-only file = %d, want 200", c)
		}
		zip := e.postForm("/client/documents/archive", casey, url.Values{"matter_id": {e.m1.ID}})
		want(t, zip, http.StatusOK)
		has(t, zip.Body, e.f1Atty.Name)
		lacks(t, zip.Body, e.f1Plain.Name)
		_, ms := e.openAs(e.casey, th)
		if len(ms) != 1 || len(ms[0].Attachments) != 1 || ms[0].Attachments[0].FileID != e.f1Atty.ID {
			t.Errorf("Casey's view of the attachment: %+v", ms)
		}
	})

	t.Run("MOD-CPT-06", func(t *testing.T) {
		rows := e.attachmentRows(e.f1Atty)
		e.share(e.f1Atty, false)
		docs := e.get("/client/documents", casey)
		want(t, docs, http.StatusOK)
		lacks(t, docs.Body, e.f1Atty.Name)
		has(t, docs.Body, e.f1Shared.Name)
		want(t, e.get("/client/documents/"+e.f1Atty.ID+"/view", casey), http.StatusNotFound)
		want(t, e.postJSON("/api/documents/"+e.f1Atty.ID+"/view", casey, map[string]any{}), http.StatusNotFound)
		if c := e.download(e.casey, e.f1Atty); c != http.StatusNotFound {
			t.Errorf("Casey's download of the revoked file = %d, want 404", c)
		}
		zip := e.postForm("/client/documents/archive", casey, url.Values{"matter_id": {e.m1.ID}})
		want(t, zip, http.StatusOK)
		lacks(t, zip.Body, e.f1Atty.Name)
		// The conversation stays readable; the revoked attachment is gone from it.
		_, ms := e.openAs(e.casey, th)
		if len(ms) != 1 || ms[0].Body != "Here are the notes." || len(ms[0].Attachments) != 0 {
			t.Errorf("Casey's view after the revoke: %+v", ms)
		}
		page := e.get("/client/messages?thread_id="+th, casey)
		want(t, page, http.StatusOK)
		has(t, page.Body, "Here are the notes.")
		lacks(t, page.Body, e.f1Atty.Name)
		// The firm keeps the record of what was sent.
		_, ms = e.openAs(e.sam, th)
		if len(ms) != 1 || len(ms[0].Attachments) != 1 || e.attachmentRows(e.f1Atty) != rows {
			t.Errorf("the firm's record after the revoke: %+v, %d rows, want %d", ms, e.attachmentRows(e.f1Atty), rows)
		}
		// Casey can't send it back while it is off.
		r := e.replyAs(e.casey, th, "Sending it back.", e.f1Atty.ID)
		want(t, r, http.StatusBadRequest)
		// Turning the switch on again restores it: there is no second state to clear.
		e.share(e.f1Atty, true)
		has(t, e.get("/client/documents", casey).Body, e.f1Atty.Name)
		if c := e.download(e.casey, e.f1Atty); c != http.StatusOK {
			t.Errorf("Casey's download after sharing again = %d, want 200", c)
		}
	})

	t.Run("MOD-CPT-07", func(t *testing.T) {
		e.setActive(e.drew, e.m2.ID)
		drew := e.tok(e.drew)
		// Wrong client: Drew is on M2 only, and the M1 file is shared with Casey.
		lacks(t, e.get("/client/documents", drew).Body, e.f1Atty.Name)
		want(t, e.get("/client/documents/"+e.f1Atty.ID+"/view", drew), http.StatusNotFound)
		want(t, e.postJSON("/api/documents/"+e.f1Atty.ID+"/view", drew, map[string]any{}), http.StatusNotFound)
		if c := e.download(e.drew, e.f1Atty); c != http.StatusNotFound {
			t.Errorf("Drew's download of Casey's file = %d, want 404", c)
		}
		want(t, e.postJSON("/api/threads", drew, map[string]any{"matter_id": e.m2.ID, "body": "see attached", "file_ids": []string{e.f1Atty.ID}}), http.StatusBadRequest)
		want(t, e.get("/api/threads/"+th, drew), http.StatusNotFound)
		// And Casey gets nothing of Drew's shared file.
		want(t, e.get("/client/documents/"+e.f2.ID+"/view", casey), http.StatusNotFound)
		if c := e.download(e.casey, e.f2); c != http.StatusNotFound {
			t.Errorf("Casey's download of Drew's file = %d, want 404", c)
		}
		// Unshared: never sent, so never readable.
		want(t, e.get("/client/documents/"+e.f1Plain.ID+"/view", casey), http.StatusNotFound)
		if c := e.download(e.casey, e.f1Plain); c != http.StatusNotFound {
			t.Errorf("Casey's download of the unshared file = %d, want 404", c)
		}
		// A staff attachment can't share a file onto another matter's conversation.
		n := e.dbCount(`SELECT COUNT(*) FROM mod_client_portal.messages`)
		want(t, e.replyAs(e.sam, th, "Wrong file.", e.f2.ID), http.StatusBadRequest)
		if e.dbCount(`SELECT COUNT(*) FROM mod_client_portal.messages`) != n {
			t.Error("a refused attachment wrote a message")
		}
	})
}
