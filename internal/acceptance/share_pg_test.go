package acceptance_test

import (
	"net/http"
	"net/url"
	"testing"
)

// The single document-share control (MOD-CPT-04 to 08), on the real core's file API:
// send, read, revoke, wrong client and direct URL. Every file and person is synthetic.

// setShared turns the core's Share with Client switch on a file on or off as the
// attorney, with the PATCH the switch on the core's file pages sends.
func (e *env) setShared(file string, on bool) {
	e.t.Helper()
	e.c.Attorney.Must(http.StatusOK, "PATCH", "/api/v1/files/"+file, map[string]any{"shared_with_client": on})
	if e.shared(file) != on {
		e.t.Fatalf("shared_with_client of %s is not %v after the switch", file, on)
	}
}

// downloadURL is the core's direct download address of a file's current version, the
// one the portal's Download link carries.
func (e *env) downloadURL(file string) string {
	e.t.Helper()
	v, _ := e.c.Admin.Must(http.StatusOK, "GET", "/api/v1/files/"+file, nil).JSON["current_version_id"].(string)
	if v == "" {
		e.t.Fatalf("file %s has no current version", file)
	}
	return "/api/v1/files/" + file + "/versions/" + v + "/download?disposition=attachment"
}

// wantDownload opens the direct download URL both ways a client can: with their own
// core session, as the browser does, and through the module with their context token.
func (e *env) wantDownload(t *testing.T, who, file string, code int) {
	t.Helper()
	path := e.downloadURL(file)
	if r := e.c.Users[who].Raw("GET", path, nil); r.Code != code {
		t.Errorf("%s's own download of %s = %d, want %d", who, file, r.Code, code)
	}
	if r := e.coreGet(path, e.tok(who)); r.Code != code {
		t.Errorf("%s's download of %s through the module = %d, want %d", who, file, r.Code, code)
	}
}

func (e *env) attachmentRows(file string) int {
	e.t.Helper()
	return e.c.Count(`SELECT COUNT(*) FROM mod_client_portal.message_attachments WHERE file_id = $1`, file)
}

func TestSingleShareControl(t *testing.T) {
	e := newEnv(t)
	e.setActive(casey, e.m1)
	const notes = "Attorney notes.pdf"
	var th string

	// MOD-CPT-04: a staff attachment turns the core's own switch on, attorney-only or not.
	t.Run("MOD-CPT-04", func(t *testing.T) {
		if e.shared(e.f1Atty) {
			t.Fatal("the fixture file is already shared")
		}
		e.wantDownload(t, casey, e.f1Atty, http.StatusNotFound)
		page := e.get("/staff/new?matter_id="+e.m1, e.tok(sam))
		want(t, page, http.StatusOK)
		has(t, page.Body, e.f1Atty, notes+" (not shared yet)", "attaching shares the document with the client")
		lacks(t, page.Body, "attorney_only", `name="shared_with_client"`)
		thread, msg := e.startThread(sam, e.m1, e.cCasey, "Notes", "Here are the notes.", e.f1Atty)
		th = thread.ID
		if len(msg.Attachments) != 1 || msg.Attachments[0].FileID != e.f1Atty {
			t.Errorf("attachments = %+v", msg.Attachments)
		}
		f := e.c.Admin.Must(http.StatusOK, "GET", "/api/v1/files/"+e.f1Atty, nil).JSON
		if f["shared_with_client"] != true || f["attorney_only"] != true {
			t.Errorf("shared_with_client=%v attorney_only=%v, want the switch on and attorney_only untouched", f["shared_with_client"], f["attorney_only"])
		}
		if n := e.events(e.m1, "client_portal.file_sent_to_client"); n != 1 {
			t.Errorf("%d sent-to-client rows, want 1", n)
		}
	})

	// MOD-CPT-05: the client reads by the switch alone; attorney_only is no veto.
	t.Run("MOD-CPT-05", func(t *testing.T) {
		tok := e.tok(casey)
		docs := e.get("/client/documents", tok)
		want(t, docs, http.StatusOK)
		has(t, docs.Body, notes, "Engagement letter.pdf", e.downloadURL(e.f1Atty))
		lacks(t, docs.Body, "Draft will.pdf")
		want(t, e.get("/client/documents/"+e.f1Atty+"/view", tok), http.StatusSeeOther)
		e.wantDownload(t, casey, e.f1Atty, http.StatusOK)
		zip := e.postForm("/client/documents/archive", tok, url.Values{"matter_id": {e.m1}})
		want(t, zip, http.StatusOK)
		has(t, zip.Body, notes)
		lacks(t, zip.Body, "Draft will.pdf")
		_, ms := e.openAs(casey, th)
		if len(ms) != 1 || len(ms[0].Attachments) != 1 || ms[0].Attachments[0].FileID != e.f1Atty {
			t.Errorf("Casey's view of the attachment: %+v", ms)
		}
	})

	// MOD-CPT-06: the switch off takes the document out of the listing and refuses the
	// direct URL; the conversation stays.
	t.Run("MOD-CPT-06", func(t *testing.T) {
		tok := e.tok(casey)
		rows := e.attachmentRows(e.f1Atty)
		e.setShared(e.f1Atty, false)
		docs := e.get("/client/documents", tok)
		want(t, docs, http.StatusOK)
		lacks(t, docs.Body, notes, e.f1Atty)
		has(t, docs.Body, "Engagement letter.pdf")
		want(t, e.get("/client/documents/"+e.f1Atty+"/view", tok), http.StatusNotFound)
		want(t, e.postJSON("/api/documents/"+e.f1Atty+"/view", tok, map[string]any{}), http.StatusNotFound)
		e.wantDownload(t, casey, e.f1Atty, http.StatusNotFound)
		zip := e.postForm("/client/documents/archive", tok, url.Values{"matter_id": {e.m1}})
		want(t, zip, http.StatusOK)
		lacks(t, zip.Body, notes)
		_, ms := e.openAs(casey, th)
		if len(ms) != 1 || ms[0].Body != "Here are the notes." || len(ms[0].Attachments) != 0 {
			t.Errorf("Casey's view after the revoke: %+v", ms)
		}
		page := e.get("/client/messages?thread_id="+th, tok)
		want(t, page, http.StatusOK)
		has(t, page.Body, "Here are the notes.")
		lacks(t, page.Body, notes, e.f1Atty)
		_, ms = e.openAs(sam, th)
		if len(ms) != 1 || len(ms[0].Attachments) != 1 || e.attachmentRows(e.f1Atty) != rows {
			t.Errorf("the firm's record after the revoke: %+v, %d rows, want %d", ms, e.attachmentRows(e.f1Atty), rows)
		}
		want(t, e.replyAs(casey, th, "Sending it back.", e.f1Atty), http.StatusBadRequest)
		// On again, and the same single switch restores it.
		e.setShared(e.f1Atty, true)
		has(t, e.get("/client/documents", tok).Body, notes)
		e.wantDownload(t, casey, e.f1Atty, http.StatusOK)
	})

	// MOD-CPT-07: wrong client, unshared and revoked files are refused.
	t.Run("MOD-CPT-07", func(t *testing.T) {
		e.setActive(drew, e.m2)
		dtok, ctok := e.tok(drew), e.tok(casey)
		// Wrong client: the M1 file is shared, and Drew is a client on M2 only.
		lacks(t, e.get("/client/documents", dtok).Body, notes, e.f1Atty)
		want(t, e.get("/client/documents/"+e.f1Atty+"/view", dtok), http.StatusNotFound)
		want(t, e.postJSON("/api/documents/"+e.f1Atty+"/view", dtok, map[string]any{}), http.StatusNotFound)
		e.wantDownload(t, drew, e.f1Atty, http.StatusNotFound)
		want(t, e.postJSON("/api/threads", dtok, map[string]any{"matter_id": e.m2, "body": "see attached", "file_ids": []string{e.f1Atty}}), http.StatusBadRequest)
		want(t, e.get("/api/threads/"+th, dtok), http.StatusNotFound)
		want(t, e.get("/client/documents/"+e.f2+"/view", ctok), http.StatusNotFound)
		e.wantDownload(t, casey, e.f2, http.StatusNotFound)
		// Unshared.
		want(t, e.get("/client/documents/"+e.f1Plain+"/view", ctok), http.StatusNotFound)
		e.wantDownload(t, casey, e.f1Plain, http.StatusNotFound)
		// Revoked.
		e.setShared(e.f1Atty, false)
		want(t, e.get("/client/documents/"+e.f1Atty+"/view", ctok), http.StatusNotFound)
		e.wantDownload(t, casey, e.f1Atty, http.StatusNotFound)
		// A staff attachment can't share another matter's file into this conversation.
		n := e.messageCount()
		want(t, e.replyAs(sam, th, "Wrong file.", e.f2), http.StatusBadRequest)
		if e.messageCount() != n {
			t.Error("a refused attachment wrote a message")
		}
		// Attaching again is the share again, through the same switch.
		want(t, e.replyAs(sam, th, "The notes again.", e.f1Atty), http.StatusCreated)
		if !e.shared(e.f1Atty) {
			t.Error("attaching again didn't share the file")
		}
		e.wantDownload(t, casey, e.f1Atty, http.StatusOK)
	})
}
