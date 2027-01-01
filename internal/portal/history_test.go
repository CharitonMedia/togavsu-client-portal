package portal_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// oldThread is a conversation from the portal the firm used before.
func (e *env) oldThread(source string, m *fakecore.Matter, c *fakecore.Contact, messages ...map[string]any) map[string]any {
	return map[string]any{"source_id": source, "matter_id": m.ID, "contact_id": c.ID, "subject": "Closing date", "created_at": "2026-07-04T01:30:00Z", "messages": messages}
}

func (e *env) historyRows() int {
	return e.dbCount(`SELECT (SELECT COUNT(*) FROM mod_client_portal.message_threads) + (SELECT COUNT(*) FROM mod_client_portal.messages) +
  (SELECT COUNT(*) FROM mod_client_portal.history_sources) + (SELECT COUNT(*) FROM mod_client_portal.document_history) + (SELECT COUNT(*) FROM mod_client_portal.file_views)`)
}

func TestHistory(t *testing.T) {
	e := newEnv(t)
	e.fc.Lock(func() { e.fc.Firm["time_zone"] = "America/Chicago" })
	e.setActive(e.casey, e.m1.ID)
	ann, casey := e.tok(e.ann), e.tok(e.casey)
	first := map[string]any{"source_id": "m1", "author": "client", "body": "When do we close?", "created_at": "2026-07-04T01:30:00Z", "read_at": "2026-07-04T14:00:00Z", "file_ids": []string{e.f1Shared.ID}}
	second := map[string]any{"source_id": "m2", "author": "staff", "author_user_id": e.sam.ID, "body": "Friday at ten.", "created_at": "2026-07-04T15:00:00Z"}
	added := func(r resp, threads, messages, documents, views int) {
		t.Helper()
		want(t, r, http.StatusOK)
		var got struct{ Threads, Messages, Documents, Views int }
		r.json(t, &got)
		if got.Threads != threads || got.Messages != messages || got.Documents != documents || got.Views != views {
			t.Fatalf("added %+v, want %d %d %d %d", got, threads, messages, documents, views)
		}
	}

	t.Run("MOD-POR-36", func(t *testing.T) {
		events, notes, mails := e.fc.Count(""), len(e.fc.Notifications), len(e.fc.Mail)
		body := map[string]any{"threads": []any{e.oldThread("t1", e.m1, e.cCasey, first, second)}}
		added(e.postJSON("/api/history", ann, body), 1, 2, 0, 0)
		if e.fc.Count("") != events || len(e.fc.Notifications) != notes || len(e.fc.Mail) != mails {
			t.Error("bringing history over told somebody")
		}
		home := e.get("/client/home", casey)
		has(t, home.Body, `data-unread="1"`)
		var list struct {
			Data []struct{ ID, Subject string }
		}
		e.get("/api/threads", casey).json(t, &list)
		if len(list.Data) != 1 || list.Data[0].Subject != "Closing date" {
			t.Fatalf("Casey's threads: %+v", list.Data)
		}
		page := e.get("/client/messages?thread_id="+list.Data[0].ID+"&matter_id="+e.m1.ID, casey)
		want(t, page, http.StatusOK)
		has(t, page.Body, "When do we close?", "Friday at ten.", "Jul 3, 2026 8:30 PM CDT", "Jul 4, 2026 10:00 AM CDT", ">You<", ">Sam<", e.f1Shared.Name)
		if strings.Index(page.Body, `<p class="body">When do we close?`) > strings.Index(page.Body, `<p class="body">Friday at ten.`) {
			t.Error("the messages are out of order")
		}
		// Drew sees none of it.
		lacks(t, e.get("/client/messages", e.tok(e.drew)).Body, "Closing date")

		added(e.postJSON("/api/history", ann, body), 0, 0, 0, 0)
		third := map[string]any{"source_id": "m3", "author": "client", "body": "Thank you.", "created_at": "2026-07-05T15:00:00Z"}
		added(e.postJSON("/api/history", ann, map[string]any{"threads": []any{e.oldThread("t1", e.m1, e.cCasey, first, second, third)}}), 0, 1, 0, 0)
		// The same source id can't move to another client.
		want(t, e.postJSON("/api/history", ann, map[string]any{"threads": []any{e.oldThread("t1", e.m2, e.cDrew, third)}}), http.StatusConflict)
	})

	t.Run("MOD-POR-37", func(t *testing.T) {
		n := e.historyRows()
		ok := map[string]any{"source_id": "x1", "author": "client", "body": "Hello", "created_at": "2026-07-04T01:30:00Z"}
		good := map[string]any{"threads": []any{e.oldThread("x", e.m1, e.cCasey, ok)}}
		want(t, e.postJSON("/api/history", e.tok(e.sam), good), http.StatusForbidden)
		want(t, e.postJSON("/api/history", casey, good), http.StatusNotFound)
		with := func(k string, v any) map[string]any {
			m := map[string]any{}
			for key, val := range ok {
				m[key] = val
			}
			m[k] = v
			return m
		}
		stranger := e.fc.AddContact("Robin Nologin", "robin@example.test")
		e.fc.AddParty(e.m1.ID, stranger.ID, "client")
		for name, th := range map[string]map[string]any{
			"not a client on the matter": e.oldThread("x", e.m1, e.cDrew, ok),
			"no sign-in":                 e.oldThread("x", e.m1, stranger, ok),
			"no firm author":             e.oldThread("x", e.m1, e.cCasey, with("author", "staff")),
			"unknown firm author":        e.oldThread("x", e.m1, e.cCasey, with("author", "staff"), map[string]any{"source_id": "x2", "author": "staff", "author_user_id": e.cCasey.ID, "body": "Hi", "created_at": "2026-07-04T01:30:00Z"}),
			"a time to come":             e.oldThread("x", e.m1, e.cCasey, with("created_at", "2027-07-04T01:30:00Z")),
			"read before it was sent":    e.oldThread("x", e.m1, e.cCasey, with("read_at", "2026-07-01T01:30:00Z")),
			"another matter's document":  e.oldThread("x", e.m1, e.cCasey, with("file_ids", []string{e.f2.ID})),
			"no text":                    e.oldThread("x", e.m1, e.cCasey, with("body", " ")),
		} {
			// A good conversation in the same call isn't kept either.
			r := e.postJSON("/api/history", ann, map[string]any{"threads": []any{e.oldThread("y", e.m1, e.cCasey, with("source_id", "y1")), th}})
			if r.Code != http.StatusBadRequest {
				t.Errorf("%s = %d, want 400: %s", name, r.Code, r.Body)
			}
		}
		if e.historyRows() != n {
			t.Error("a refused history wrote something")
		}
	})

	t.Run("MOD-POR-38", func(t *testing.T) {
		added(e.postJSON("/api/history", ann, map[string]any{"documents": []any{
			map[string]any{"file_id": e.f1Shared.ID, "added_at": "2026-05-02T15:00:00Z", "viewed_by": []any{map[string]any{"contact_id": e.cCasey.ID, "at": "2026-05-03T15:00:00Z"}}},
			map[string]any{"file_id": e.f1Second.ID, "added_at": "2026-06-02T15:00:00Z", "from_client": true},
			map[string]any{"file_id": e.f1Plain.ID, "added_at": "2026-06-03T15:00:00Z"},
		}}), 0, 0, 3, 1)
		docs := e.get("/client/documents", casey)
		want(t, docs, http.StatusOK)
		has(t, docs.Body, "Uploaded by you", "Jun 2, 2026", "From the firm", "May 2, 2026")
		lacks(t, docs.Body, e.f1Plain.Name, `aria-label="New"`)
		if strings.Index(docs.Body, e.f1Second.Name) > strings.Index(docs.Body, e.f1Shared.Name) {
			t.Error("the documents aren't newest first")
		}
		if e.f1Plain.Shared {
			t.Error("history shared a document")
		}
		has(t, e.get("/client/home", casey).Body, "View documents from the firm and upload your own.")
	})
}
