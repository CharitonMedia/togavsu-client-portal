package acceptance_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Staff open a client's side of the portal (internal/portal/preview.go): it shows what the
// client sees and changes nothing.

var (
	previewBar = regexp.MustCompile(`(?s)<div class="preview".*?</div>`)
	tag        = regexp.MustCompile(`(?s)<[^>]*>`)
	spaces     = regexp.MustCompile(`\s+`)
	kept       = regexp.MustCompile(`data-(?:file|thread|invoice|matter|trust|balance|unread|new-docs|appointment|replenishment|signature|due)="[^"]*"`)
)

// seen is a client page's words and the records it names, without its links or the bar
// a preview adds.
func seen(body string) string {
	body = previewBar.ReplaceAllString(body, "")
	words := spaces.ReplaceAllString(html.UnescapeString(tag.ReplaceAllString(body, " ")), " ")
	return words + "\n" + strings.Join(kept.FindAllString(body, -1), "\n")
}

func TestPreview(t *testing.T) {
	e := newEnv(t)
	at := "/staff/preview/" + e.cCasey
	// This opens every page several times over in a few seconds.
	e.c.Admin.Must(http.StatusOK, "PATCH", "/api/v1/settings/security.api_rate_per_minute", map[string]any{"value": "100000"})

	first, _ := e.startThread(sam, e.m1, e.cCasey, "Your inventory", "The inventory is ready.", e.f1Shared)
	want(t, e.replyAs(casey, first.ID, "Thank you."), http.StatusCreated)
	e.startThread(sam, e.m1, e.cCasey, "Signing", "Can you come in Monday?")
	e.startThread(jordan, e.m3, e.cJordan, "From Jordan", "Only for the firm.")
	drews, _ := e.startThread(drew, e.m2, e.cDrew, "From Drew", "About the deed.")
	sent := e.invoice(e.m1, "sent")
	e.invoice(e.m4, "draft")
	e.setUpLawPay()
	account := e.c.Count(`SELECT COUNT(*) FROM core.trust_accounts`)
	if account == 0 {
		t.Fatal("no trust account")
	}
	var bank struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := jsonInto(e.c.Admin.Must(http.StatusOK, "GET", "/api/v1/trust-accounts", nil).Body, &bank); err != nil {
		t.Fatal(err)
	}
	for _, in := range []map[string]any{
		{"client_id": e.cCasey, "matter_id": e.m1, "entry_type": "deposit", "amount_cents": 250000, "method": "check", "description": "Retainer"},
		{"client_id": e.cCasey, "matter_id": e.m1, "entry_type": "withdrawal", "amount_cents": 40000, "method": "check", "check_number": "1001", "description": "Filing fee"},
		{"client_id": e.cJordan, "matter_id": e.m3, "entry_type": "deposit", "amount_cents": 99900, "method": "check", "description": "Jordan's money"},
	} {
		in["trust_account_id"] = bank.Data[0].ID
		if r := e.c.Admin.Do("POST", "/api/v1/trust-ledger", in, "Idempotency-Key", in["description"].(string)); r.Code != http.StatusCreated {
			t.Fatalf("trust entry %v: %d %s", in["description"], r.Code, r.Body)
		}
	}
	e.c.Admin.Must(http.StatusCreated, "POST", "/api/v1/trust-replenishment-requests", map[string]any{"matter_id": e.m1, "client_id": e.cCasey, "amount_requested_cents": 150000, "message": "For the appraisal."})
	for _, kind := range []string{"client_meeting", "internal"} {
		e.c.Attorney.Do("POST", "/api/v1/calendar-events", map[string]any{"matter_id": e.m1, "title": "Event " + kind,
			"kind": kind, "starts_at": time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339), "ends_at": time.Now().Add(73 * time.Hour).UTC().Format(time.RFC3339)})
	}

	// state is everything a client's visit can change.
	state := func() [6]int {
		return [6]int{e.messageCount(),
			e.c.Count(`SELECT COUNT(*) FROM mod_client_portal.messages WHERE read_at IS NULL`),
			e.c.Count(`SELECT COUNT(*) FROM mod_client_portal.file_views`),
			e.c.Count(`SELECT COUNT(*) FROM mod_client_portal.portal_preferences`),
			e.c.Count(`SELECT COUNT(*) FROM mod_client_portal.message_notifications`),
			e.c.Count(`SELECT COUNT(*) FROM core.events`)}
	}
	token := func() string { return e.tok(sam) }
	before := state()

	pages := []string{"/client/home", "/client/documents", "/client/invoices", "/client/messages", "/client/account", "/client/pick-matter"}
	for _, m := range []string{e.m1, e.m3, e.m4} {
		for _, p := range []string{"home", "documents", "invoices", "messages", "messages?compose=1", "account", "account?edit=1"} {
			sep := "?"
			if strings.Contains(p, "?") {
				sep = "&"
			}
			pages = append(pages, "/client/"+p+sep+"matter_id="+m)
		}
	}
	pages = append(pages, "/client/invoices?invoice_id="+sent+"&matter_id="+e.m1, "/client/messages?thread_id="+first.ID+"&matter_id="+e.m1)
	shown := map[string]string{}
	for _, p := range pages {
		r := e.get(at+p, token())
		want(t, r, http.StatusOK)
		has(t, r.Body, `data-preview="`+e.cCasey+`"`, "This is what")
		lacks(t, r.Body, `target="_top"`, "/portal/pay", "/portal/sign-out", "From Jordan", "Jordan's money", "Event internal", "Draft will.pdf", "Attorney notes.pdf")
		shown[p] = seen(r.Body)
	}
	if after := state(); after != before {
		t.Errorf("looking changed something: %v, was %v", after, before)
	}

	t.Run("matches the client's own pages", func(t *testing.T) {
		for _, p := range pages {
			if strings.Contains(p, "thread_id") {
				continue // opening it as the client marks it read
			}
			r := e.get(p, e.tok(casey))
			want(t, r, http.StatusOK)
			// The stand-in core gives Casey's sign-in another name than the contact's, which is the one staff read.
			own := strings.NewReplacer("Cleo Client", "Client Harlow", "Cleo.", "Client.").Replace(seen(r.Body))
			if own != shown[p] {
				t.Errorf("%s\n the client sees: %s\n the preview has: %s", p, own, shown[p])
			}
		}
		has(t, shown["/client/home?matter_id="+e.m1], "$1,500.00", "For the appraisal.", "Event client_meeting", "You have 2 unread messages")
		has(t, shown["/client/account?matter_id="+e.m1], "$2,100.00", "Retainer", "+$2,500.00", "-$400.00", "Filing fee", "Unpaid")
		has(t, shown["/client/messages?thread_id="+first.ID+"&matter_id="+e.m1], "The inventory is ready.", "Thank you.", "Engagement letter.pdf")
	})
	before = state()

	t.Run("presses do nothing", func(t *testing.T) {
		msg := url.Values{"matter_id": {e.m1}, "body": {"From the preview"}, "subject": {"x"}}
		for path, says := range map[string]string{"/client/messages": "nothing was sent", "/client/messages/" + first.ID: "nothing was sent",
			"/client/account": "nothing was changed", "/client/documents/archive": "zip file", "/client/stopped?what=sign-out": "still signed in as yourself"} {
			r := e.postForm(at+path, token(), msg)
			want(t, r, http.StatusOK)
			has(t, html.UnescapeString(r.Body), says)
		}
		q := url.Values{"name": {"a.pdf"}, "size": {"8"}, "matter_id": {e.m1}}
		up := e.do(http.MethodPost, at+"/client/upload?"+q.Encode(), token(), pdfBytes, "application/octet-stream")
		want(t, up, http.StatusConflict)
		has(t, up.Body, "This is a preview")
		r := e.postForm(at+"/client/active-matter", token(), url.Values{"matter_id": {e.m3}, "next": {"/client/messages?compose=1"}})
		want(t, r, http.StatusSeeOther)
		has(t, r.Header.Get("Location"), at+"/client/messages?", "matter_id="+e.m3, "compose=1")
		want(t, e.get(at+"/client/documents/"+e.f1Shared+"/view", token()), http.StatusSeeOther)
		for _, what := range []string{"pay", "sign", "questionnaire", "discovery", "password", "anything"} {
			want(t, e.get(at+"/client/stopped?what="+what, token()), http.StatusOK)
		}
		if after := state(); after != before {
			t.Errorf("a press changed something: %v, was %v", after, before)
		}
	})

	t.Run("keeps to the client's records", func(t *testing.T) {
		for _, p := range []string{at + "/client/documents/" + e.f1Plain + "/view", at + "/client/documents/" + e.f2 + "/view", at + "/client/home?matter_id=" + e.m2,
			at + "/client/messages?thread_id=" + drews.ID, "/staff/preview/" + guessedID + "/client/home", "/staff/preview/nobody/client/home"} {
			if r := e.get(p, token()); r.Code != http.StatusNotFound {
				t.Errorf("%s = %d, want 404", p, r.Code)
			}
		}
		for _, who := range []string{casey, drew} {
			for _, p := range []string{"/staff/preview", at + "/client/home"} {
				if r := e.get(p, e.tok(who)); r.Code != http.StatusNotFound {
					t.Errorf("a client opens %s = %d, want 404", p, r.Code)
				}
			}
		}
		if r := e.get("/client/home", token()); r.Code != http.StatusNotFound {
			t.Errorf("staff open the client's own page = %d, want 404", r.Code)
		}
	})

	t.Run("needs no sign-in", func(t *testing.T) {
		matter, contact := e.c.Matter("No sign-in yet", "", nil)
		users := e.c.Count(`SELECT COUNT(*) FROM core.users`)
		r := e.get("/staff/preview/"+contact+"/client/home", token())
		want(t, r, http.StatusOK)
		has(t, html.UnescapeString(r.Body), "They don't have a sign-in yet.", e.number(matter))
		list := e.get("/staff/preview", token())
		want(t, list, http.StatusOK)
		has(t, list.Body, `data-contact="`+contact+`"`, `data-contact="`+e.cCasey+`"`, "/staff/preview/"+contact+"/client/home")
		if named := e.get("/staff/preview?contact_id="+contact+"&matter_id="+matter, token()); named.Code != http.StatusSeeOther || !strings.Contains(named.Header.Get("Location"), "/staff/preview/"+contact+"/client/home") {
			t.Errorf("the tab with a client named = %d %s", named.Code, named.Header.Get("Location"))
		}
		access := e.get("/staff/access", e.tok(sam, matter))
		has(t, access.Body, "See what they see", "/modules/client-portal/tabs/client-view?contact_id="+contact)
		if n := e.c.Count(`SELECT COUNT(*) FROM core.users`); n != users {
			t.Error("the preview made a sign-in")
		}
	})
}

// A client's message reaches somebody on every matter: the matter's team, or the admins
// when the matter has no attorney and no assigned staff.
func TestClientMessageAlwaysTellsSomeone(t *testing.T) {
	e := newEnv(t)
	told := func(msg string) (string, string) {
		t.Helper()
		var status, detail string
		if err := e.c.ModuleDB(ID).QueryRow(`SELECT status, detail FROM message_notifications WHERE message_id = $1`, msg).Scan(&status, &detail); err != nil {
			t.Fatal(err)
		}
		return status, detail
	}
	n := func(title string) int {
		return e.c.Count(`SELECT COUNT(*) FROM core.notifications WHERE kind = 'client-portal.client_message' AND user_id = $1`, title)
	}
	e.c.Admin.Must(http.StatusOK, "PATCH", "/api/v1/matters/"+e.m2, map[string]any{"responsible_attorney_user_id": "", "assigned_staff_user_ids": []string{}})
	before := n(e.c.Admin.ID)
	th, msg := e.startThread(drew, e.m2, e.cDrew, "Anyone there?", "I have a question.")
	if s, d := told(msg.ID); s != "sent" || d != "admins notified" {
		t.Errorf("a message on a matter with nobody on it: %s, %s", s, d)
	}
	if n(e.c.Admin.ID) != before+1 {
		t.Error("the admin wasn't told")
	}
	// A reply can be only a document.
	r := e.replyAs(drew, th.ID, "", e.f2)
	want(t, r, http.StatusCreated)
	want(t, e.replyAs(drew, th.ID, " "), http.StatusBadRequest)
	page := e.get("/client/messages?thread_id="+th.ID, e.tok(drew))
	has(t, page.Body, "/download?disposition=attachment", "Drew deed.pdf", "Sent")
}
