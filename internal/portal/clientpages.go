package portal

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
)

// clientData is what every client page draws in its header and nav.
type clientData struct {
	Title, Tab, Path string
	V                *viewer
	Firm             FirmProfile
	Choice           Choice
	Nav              []NavTab
	Trail            []crumb
	Error, Notice    string
	Body             any
	now              time.Time
}

// Ends says when a closed matter leaves the portal, in words, while it is counting down.
func (d clientData) Ends() string {
	m := d.Choice.Active
	if m == nil || m.Status != "closed" {
		return ""
	}
	last, ok := m.lastDay()
	if !ok {
		return ""
	}
	days := one
	for day := d.now.In(d.Firm.Zone()); day.Format(time.DateOnly) < last.Format(time.DateOnly); day = day.AddDate(zero, zero, one) {
		days++
	}
	unit := " days"
	if days == one {
		unit = " day"
	}
	return itoa(days) + unit + " (on " + last.Format("Jan 2, 2006") + ")"
}

// Ago is how long ago something happened: "2h ago", "3d ago", then the day.
func (d clientData) Ago(unix int64) string {
	at := time.Unix(unix, int64(zero))
	gone := d.now.Sub(at)
	for _, step := range agoSteps {
		if unit, _ := time.ParseDuration(step.unit); gone >= unit {
			if n := int(gone / unit); n < step.most {
				return itoa(n) + step.word
			}
			return d.Firm.Day(at)
		}
	}
	return "just now"
}

// agoSteps are the units of Ago, longest first. Past a week the day itself shows.
var agoSteps = []struct {
	unit, word string
	most       int
}{{"24h", "d ago", 7 * one}, {"1h", "h ago", 24 * one}, {"1m", "m ago", 60 * one}}

// DayAt is a stored moment's day, in the firm's zone.
func (d clientData) DayAt(unix int64) string { return d.Firm.Day(time.Unix(unix, int64(zero))) }

// At is a stored moment's day and time, in the firm's zone.
func (d clientData) At(unix int64) string {
	return time.Unix(unix, int64(zero)).In(d.Firm.Zone()).Format("Jan 2, 2006, 3:04 PM")
}

// HeaderStyle is the client header color from Settings > Appearance.
func (d clientData) HeaderStyle() string { return "--header: " + d.Firm.HeaderColor() }

// clientBase reads what every client page needs. ended is true when the client has no
// readable matter left: the page is then the access-ended page.
func (s *Server) clientBase(ctx context.Context, v *viewer, tab, path, named string) (clientData, bool, error) {
	c, err := s.choose(ctx, v, named)
	if err != nil {
		return clientData{}, false, err
	}
	d := clientData{Title: "Client Portal", Tab: tab, Path: path, V: v, Firm: s.firm(ctx, v), Choice: c, now: s.c.Now()}
	if len(c.All) == 0 {
		return d, true, nil
	}
	for _, t := range s.nav(ctx, v, c.All) {
		if t.ModuleID != ID {
			d.Nav = append(d.Nav, t)
		}
	}
	return d, false, nil
}

// clientView runs a client page: the base, the access-ended page when nothing is
// readable, else body(d) to fill the page's own part.
func (s *Server) clientView(w http.ResponseWriter, r *http.Request, v *viewer, tab, name string, status int, note, errText string, body func(*clientData) error) {
	named := r.URL.Query().Get("matter_id")
	if r.Method == http.MethodPost {
		if m := r.PostFormValue("matter_id"); m != "" {
			named = m
		}
	}
	d, ended, err := s.clientBase(r.Context(), v, tab, "/client/"+tab, named)
	if err != nil {
		s.fail(w, r, false, err)
		return
	}
	if ended {
		render(w, http.StatusOK, "access-ended", d)
		return
	}
	d.Notice, d.Error = note, errText
	if err := body(&d); err != nil {
		s.fail(w, r, false, err)
		return
	}
	render(w, status, name, d)
}

func (s *Server) accessEndedPage(w http.ResponseWriter, r *http.Request, v *viewer) {
	d := clientData{Title: "Client Portal", V: v, Firm: s.firm(r.Context(), v), now: s.c.Now()}
	render(w, http.StatusOK, "access-ended", d)
}

// --- dashboard ---

type awaiting struct {
	Name      string `json:"name"`
	RequestID string `json:"signing_request_id"`
	SignLink  string `json:"sign_link"`
}

// homeBody is the dashboard. The JSON names are what GET /api/dashboard answers.
type homeBody struct {
	Greeting        string           `json:"-"`
	Welcome         string           `json:"welcome_text"`
	NewDocs         int              `json:"new_documents"`
	Unread          int              `json:"unread_messages"`
	BalanceDue      int64            `json:"balance_due_cents"`
	Trust           int64            `json:"trust_balance_cents"`
	Replenishments  []Replenishment  `json:"replenishment_requests"`
	DepositOK       bool             `json:"deposits_enabled"`
	Next            *Appointment     `json:"next_appointment"`
	Awaiting        []awaiting       `json:"awaiting_signature"`
	IntakeFollowUps []intakeFollowUp `json:"intake_follow_ups"`
}

func (s *Server) homePage(w http.ResponseWriter, r *http.Request, v *viewer) {
	s.clientView(w, r, v, "home", "home", http.StatusOK, "", "", func(d *clientData) error {
		b, err := s.dashboard(r.Context(), v, d.Choice)
		if err != nil {
			return err
		}
		if me, err := s.me(r.Context(), v); err == nil {
			b.Greeting = greeting(me.Name, s.c.Now().In(d.Firm.Zone()))
		}
		d.Title, d.Body = "Dashboard", b
		return nil
	})
}

// dashboard counts what the Dashboard shows for the active matter, or for every
// readable matter when none is chosen.
func (s *Server) dashboard(ctx context.Context, v *viewer, c Choice) (homeBody, error) {
	b := homeBody{}
	if set, err := s.settings(ctx); err == nil {
		b.Welcome = set.WelcomeText
	}
	scope := map[string]bool{}
	for _, m := range c.Scope() {
		scope[m.ID] = true
	}
	contact, err := s.myContact(ctx, v)
	if err != nil {
		return homeBody{}, err
	}
	for _, m := range c.Scope() {
		docs, err := s.documents(ctx, v, m.ID)
		if err != nil {
			return homeBody{}, err
		}
		var ids []string
		names := map[string]string{}
		for _, doc := range docs {
			if doc.New {
				b.NewDocs++
			}
			ids = append(ids, doc.ID)
			names[doc.ID] = doc.Name
		}
		for file, sigs := range s.signatures(ctx, v, contact, ids) {
			for _, sg := range sigs {
				if sg.Status == "awaiting_client" {
					b.Awaiting = append(b.Awaiting, awaiting{Name: names[file], RequestID: sg.SigningRequestID, SignLink: signLink(sg.SigningRequestID)})
				}
			}
		}
		invs, err := s.invoices(ctx, v, m.ID)
		if err != nil {
			return homeBody{}, err
		}
		for _, in := range invs {
			if in.Status == "sent" || in.Status == "viewed" {
				b.BalanceDue += in.BalanceDueCents
			}
		}
	}
	ts, err := s.listThreads(ctx, v, ThreadFilter{})
	if err != nil {
		return homeBody{}, err
	}
	for _, t := range ts {
		if scope[t.MatterID] {
			b.Unread += t.Unread
		}
	}
	if trust, err := s.trust(ctx, v); err == nil {
		for _, t := range trust {
			if !scope[t.MatterID] {
				continue
			}
			b.Trust += t.BalanceCents
			for _, rq := range t.ReplenishmentRequests {
				if rq.Status == "active" {
					b.Replenishments = append(b.Replenishments, rq)
				}
			}
		}
	}
	if appts, err := s.appointments(ctx, v); err == nil {
		sort.SliceStable(appts, func(i, j int) bool { return appts[i].Start < appts[j].Start })
		for _, a := range appts {
			if scope[a.MatterID] {
				a := a
				b.Next = &a
				break
			}
		}
	}
	b.DepositOK = s.anyDeposits(ctx, v, c)
	b.IntakeFollowUps = s.intakeFollowUps(ctx, v, contact, c.Scope())
	return b, nil
}

// anyDeposits reports whether the client can deposit on the chosen matter, or on any of
// theirs when none is chosen.
func (s *Server) anyDeposits(ctx context.Context, v *viewer, c Choice) bool {
	return slices.ContainsFunc(c.Scope(), func(m Matter) bool { return s.depositsEnabled(ctx, v, m.ID) })
}

// --- matter picker ---

// safeNext keeps a picker's return path inside the module's client pages.
func safeNext(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/client/") || strings.Contains(u.Path, "..") {
		return "/client/home"
	}
	return next
}

func (s *Server) pickMatterPage(w http.ResponseWriter, r *http.Request, v *viewer) {
	next := safeNext(r.URL.Query().Get("next"))
	s.clientView(w, r, v, "pick-matter", "pick", http.StatusOK, "", "", func(d *clientData) error {
		d.Title, d.Body = "Choose a matter", map[string]string{"Next": next}
		return nil
	})
}

func (s *Server) pickMatterPost(w http.ResponseWriter, r *http.Request, v *viewer) {
	matter := r.PostFormValue("matter_id")
	if err := s.saveActive(r.Context(), v, matter); err != nil {
		s.fail(w, r, false, err)
		return
	}
	next := safeNext(r.PostFormValue("next"))
	u, _ := url.Parse(next)
	q := u.Query()
	q.Set("context", v.Token)
	q.Set("matter_id", matter)
	http.Redirect(w, r, "/m/"+ID+u.Path+"?"+q.Encode(), http.StatusSeeOther)
}

// --- documents ---

func (s *Server) documentsPage(w http.ResponseWriter, r *http.Request, v *viewer) {
	s.clientView(w, r, v, "documents", "documents", http.StatusOK, "", "", func(d *clientData) error {
		d.Title, d.Trail = "Documents", []crumb{{Name: "Documents"}}
		body := map[string]any{}
		if d.Choice.Active != nil {
			docs, err := s.signedDocuments(r.Context(), v, d.Choice.Active.ID)
			if err != nil {
				return err
			}
			body["Docs"] = docs
		}
		d.Body = body
		return nil
	})
}

// signedDocuments is the documents page's list for one matter: each shared document
// with the viewer's own signature requests on it.
func (s *Server) signedDocuments(ctx context.Context, v *viewer, matter string) ([]Document, error) {
	docs, err := s.documents(ctx, v, matter)
	if err != nil {
		return nil, err
	}
	contact, err := s.myContact(ctx, v)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(docs))
	for _, doc := range docs {
		ids = append(ids, doc.ID)
	}
	sigs := s.signatures(ctx, v, contact, ids)
	for i := range docs {
		docs[i].Signatures = sigs[docs[i].ID]
	}
	return docs, nil
}

// --- invoices ---

// invoices lists the invoices the core shows the client on the matter; drafts and
// voids never show.
func (s *Server) invoices(ctx context.Context, v *viewer, matter string) ([]Invoice, error) {
	var page struct {
		Data []Invoice `json:"data"`
	}
	if err := s.api.Get(ctx, v.Token, "/api/v1/invoices?limit=100&matter_id="+url.QueryEscape(matter), &page); err != nil {
		return nil, err
	}
	var out []Invoice
	for _, in := range page.Data {
		if in.Status == "sent" || in.Status == "viewed" || in.Status == "paid" {
			out = append(out, in)
		}
	}
	return out, nil
}

type invoiceRow struct {
	Invoice Invoice
	PayHref string
	Picker  bool
}

func (s *Server) invoicesPage(w http.ResponseWriter, r *http.Request, v *viewer) {
	invoiceID := r.URL.Query().Get("invoice_id")
	s.clientView(w, r, v, "invoices", "invoices", http.StatusOK, "", "", func(d *clientData) error {
		ctx := r.Context()
		d.Title = "Invoices"
		d.Trail = []crumb{{"Account", "/client/account"}, {Name: "Invoices"}}
		all, err := s.scopeInvoices(ctx, v, d.Choice)
		if err != nil {
			return err
		}
		var detail *Invoice
		if invoiceID != "" {
			in, err := s.openInvoice(ctx, v, d.Choice, invoiceID)
			if err != nil {
				return err
			}
			detail = &in
			for i := range all {
				if all[i].ID == in.ID {
					all[i] = in
				}
			}
		}
		row := func(in Invoice) invoiceRow { return s.invoiceRow(ctx, v, d.Choice, in) }
		body := map[string]any{}
		var rows invoiceRows
		for _, in := range all {
			rows = append(rows, row(in))
		}
		body["Rows"] = rows
		if detail != nil {
			rw := row(*detail)
			body["Detail"] = &rw
			d.Trail = []crumb{{"Account", "/client/account"}, {Name: "Invoice #" + detail.Number}}
			if m, ok := d.Choice.has(detail.MatterID); ok {
				body["Matter"] = &m
			}
			if trust, err := s.trust(ctx, v); err == nil {
				sum := int64(zero)
				for _, t := range trust {
					sum += t.BalanceCents
				}
				body["Trust"], body["HasTrust"] = sum, true
			}
		}
		d.Body = body
		return nil
	})
}

// invoiceRows are the invoices a page lists.
type invoiceRows []invoiceRow

// Ask reports whether one of them is due and can't be paid online, so the page says how
// to pay instead.
func (rs invoiceRows) Ask() bool { return slices.ContainsFunc(rs, invoiceRow.Ask) }

// Ask reports whether the invoice is due and can't be paid online.
func (rw invoiceRow) Ask() bool { return invoicePayable(rw.Invoice) && rw.PayHref == "" }

// invoiceRow is an invoice with the client's way to pay on it, when there is one.
func (s *Server) invoiceRow(ctx context.Context, v *viewer, c Choice, in Invoice) invoiceRow {
	rw := invoiceRow{Invoice: in}
	if invoicePayable(in) && s.depositsEnabled(ctx, v, in.MatterID) {
		if c.Active == nil {
			rw.PayHref, rw.Picker = link(v, "/client/pick-matter", "next", "/client/invoices"), true
		} else {
			rw.PayHref = outside(v, payLink(in), "pay")
		}
	}
	return rw
}

// scopeInvoices lists the client's invoices on the active matter, or on every readable
// matter when none is chosen.
func (s *Server) scopeInvoices(ctx context.Context, v *viewer, c Choice) ([]Invoice, error) {
	var all []Invoice
	for _, m := range c.Scope() {
		invs, err := s.invoices(ctx, v, m.ID)
		if err != nil {
			return nil, err
		}
		all = append(all, invs...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].IssuedOn > all[j].IssuedOn })
	return all, nil
}

// openInvoice reads one invoice the client may see. Opening an invoice is the core's
// viewed transition.
func (s *Server) openInvoice(ctx context.Context, v *viewer, c Choice, id string) (Invoice, error) {
	if !validID(id) {
		return Invoice{}, errNotFound
	}
	var in Invoice
	if err := s.api.Get(ctx, v.Token, "/api/v1/invoices/"+id, &in); err != nil {
		return Invoice{}, err
	}
	if in.Status != "sent" && in.Status != "viewed" && in.Status != "paid" {
		return Invoice{}, errNotFound
	}
	if _, ok := c.has(in.MatterID); !ok {
		return Invoice{}, errNotFound
	}
	return in, nil
}

// --- messages ---

// clientMessagesData fills the Messages page: the conversation list with threadID open,
// or the new message form.
func (s *Server) clientMessagesData(ctx context.Context, v *viewer, d *clientData, threadID string, compose bool) error {
	set, err := s.settings(ctx)
	if err != nil {
		return err
	}
	body := map[string]any{"Max": set.MessageMaxChars, "Compose": compose && d.Choice.Active != nil}
	d.Title, d.Body, d.Trail = "Messages", body, []crumb{{Name: "Messages"}}
	files := func(matter string) error {
		docs, err := s.documents(ctx, v, matter)
		body["Files"], body["For"] = docs, matter
		return err
	}
	if compose && d.Choice.Active != nil {
		d.Trail = []crumb{{"Messages", "/client/messages"}, {Name: "New message"}}
		return files(d.Choice.Active.ID)
	}
	ts, err := s.listThreads(ctx, v, ThreadFilter{})
	if err != nil {
		return err
	}
	if d.Choice.Active != nil {
		ts = slices.DeleteFunc(ts, func(t Thread) bool { return t.MatterID != d.Choice.Active.ID && t.ID != threadID })
	}
	if threadID != "" {
		t, ms, err := s.openThread(ctx, v, threadID)
		if err != nil {
			return err
		}
		for i := range ts {
			if ts[i].ID == t.ID && v.Preview == nil {
				ts[i].Unread = zero
			}
		}
		body["Thread"], body["Messages"] = t, ms
		if len(ms) > zero {
			body["Starter"] = firstName(ms[0].AuthorName, "the firm")
		}
		d.Trail = []crumb{{"Messages", "/client/messages"}, {Name: t.Subject}}
		if t.Subject == "" {
			d.Trail[one].Name = "Thread"
		}
		if err := files(t.MatterID); err != nil {
			return err
		}
	}
	rows, err := s.glimpses(ctx, v, ts)
	body["Threads"] = rows
	return err
}

func (s *Server) clientMessagesPage(w http.ResponseWriter, r *http.Request, v *viewer) {
	s.clientView(w, r, v, "messages", "client-messages", http.StatusOK, "", "", func(d *clientData) error {
		return s.clientMessagesData(r.Context(), v, d, r.URL.Query().Get("thread_id"), r.URL.Query().Get("compose") != "")
	})
}

func (s *Server) clientNewThreadPost(w http.ResponseWriter, r *http.Request, v *viewer) {
	_ = r.ParseForm()
	c, err := s.choose(r.Context(), v, r.PostFormValue("matter_id"))
	if err != nil {
		s.fail(w, r, false, err)
		return
	}
	if c.Active == nil {
		http.Redirect(w, r, link(v, "/client/pick-matter", "next", "/client/messages?compose=1"), http.StatusSeeOther)
		return
	}
	t, _, err := s.startThread(r.Context(), v, NewThread{MatterID: c.Active.ID, Subject: r.PostFormValue("subject"),
		Body: r.PostFormValue("body"), FileIDs: r.PostForm["file_ids"]})
	s.afterClientPost(w, r, v, t.ID, err)
}

func (s *Server) clientReplyPost(w http.ResponseWriter, r *http.Request, v *viewer) {
	_ = r.ParseForm()
	id := r.PathValue("thread_id")
	_, err := s.reply(r.Context(), v, id, r.PostFormValue("body"), r.PostForm["file_ids"])
	s.afterClientPost(w, r, v, id, err)
}

// afterClientPost redraws the messages page with the thread open, or with the refusal
// on screen.
func (s *Server) afterClientPost(w http.ResponseWriter, r *http.Request, v *viewer, threadID string, err error) {
	status, note, errText := http.StatusOK, "Message sent.", ""
	if err != nil {
		e := asAPIError(err)
		if e.Status == http.StatusNotFound || e.Status >= http.StatusInternalServerError {
			s.fail(w, r, false, err)
			return
		}
		status, note, errText = e.Status, "", e.Message
	}
	s.clientView(w, r, v, "messages", "client-messages", status, note, errText, func(d *clientData) error {
		return s.clientMessagesData(r.Context(), v, d, threadID, threadID == "")
	})
}

// --- account ---

// accountBody is what GET /api/account answers.
type accountBody struct {
	Contact   MyContact    `json:"contact"`
	DepositOK bool         `json:"deposits_enabled"`
	Ledger    []TrustEntry `json:"trust_ledger"`
}

// account reads the client's contact details and, for the active matter, whether a
// deposit can be made and their trust ledger.
func (s *Server) account(ctx context.Context, v *viewer, active *Matter) (*accountBody, error) {
	c, err := s.details(ctx, v)
	if err != nil {
		return nil, err
	}
	body := &accountBody{Contact: c}
	if active != nil {
		body.DepositOK = s.depositsEnabled(ctx, v, active.ID)
		body.Ledger = s.ledger(ctx, v, []Matter{*active})
	}
	return body, nil
}

// ledger is the client's trust entries on the matters, newest first; entries of one day
// keep the core's posting order, last first. A matter whose ledger can't be read adds none.
func (s *Server) ledger(ctx context.Context, v *viewer, matters []Matter) []TrustEntry {
	var out []TrustEntry
	for _, m := range matters {
		if rows, err := s.trustLedger(ctx, v, m.ID); err == nil {
			out = append(out, rows...)
		}
	}
	slices.Reverse(out)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	return out
}

// ledgerRow is a trust entry, its amount below zero for money out, with the client's
// balance after it.
type ledgerRow struct {
	TrustEntry
	Balance int64
}

// recordID is the core's own id for an invoice, which it adds to an entry's description.
var recordID = regexp.MustCompile(` \(invoice [0-9a-f]{8}-[0-9a-f-]{27}\)`)

// cardPayment is how the core describes a deposit paid online: "Payment" and LawPay's own
// id for the charge. A check number is shorter.
var cardPayment = regexp.MustCompile(`^Payment [A-Za-z0-9_-]{16,}$`)

// entryWords is a trust entry's description without ids that mean nothing to a client.
func entryWords(s string) string {
	if cardPayment.MatchString(s) {
		return "Online payment"
	}
	return recordID.ReplaceAllString(s, "")
}

// ledgerRows is the client's trust entries newest first, in and out told apart. When one
// matter's entries can't be, the amounts stay as the core gave them and ok is false.
func (s *Server) ledgerRows(ctx context.Context, v *viewer, matters []Matter, held map[string]int64) (rows []ledgerRow, ok bool) {
	ok = true
	for _, m := range matters {
		entries, err := s.trustLedger(ctx, v, m.ID)
		if err != nil {
			continue
		}
		if !inAndOut(entries, held[m.ID]) {
			ok = false
		}
		for _, e := range entries {
			e.Description = entryWords(e.Description)
			rows = append(rows, ledgerRow{TrustEntry: e})
		}
	}
	slices.Reverse(rows)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Date > rows[j].Date })
	after := int64(zero)
	for i := range slices.Backward(rows) {
		after += rows[i].AmountCents
		rows[i].Balance = after
	}
	return rows, ok
}

// inAndOut makes the money that left a matter's trust negative. The core gives a client
// each entry's amount without saying which way it went: the type settles that, except for
// an adjustment or a reversal, which go whichever way makes the entries add up to the
// balance held. It reports false, and leaves the entries alone, when no one way does.
//
// ponytail: it tries every way the unsettled entries could go, so past a dozen on one
// matter it gives up. Upgrade path: the core adds the direction to me/trust-ledger.
func inAndOut(entries []TrustEntry, balance int64) bool {
	most := 12 * one
	var signs []int64
	var open []int
	sum := int64(zero)
	for i, e := range entries {
		sign := int64(one)
		switch e.Type {
		case "withdrawal", "transfer_to_operating", "refund":
			sign = -sign
		case "adjustment", "reversal":
			open = append(open, i)
		}
		signs = append(signs, sign)
		sum += sign * e.AmountCents
	}
	if len(open) > most {
		return false
	}
	found, ways := zero, zero
	for way := range one << len(open) {
		total := sum
		for bit, i := range open {
			if way>>bit&one == one {
				total -= entries[i].AmountCents + entries[i].AmountCents
			}
		}
		if total == balance {
			found, ways = way, ways+one
		}
	}
	if ways != one {
		return false
	}
	for bit, i := range open {
		if found>>bit&one == one {
			signs[i] = -signs[i]
		}
	}
	for i := range entries {
		entries[i].AmountCents *= signs[i]
	}
	return true
}

// TypeName is the entry's type in words, for an entry with no description.
func (r ledgerRow) TypeName() string {
	words := strings.ReplaceAll(r.Type, "_", " ")
	if words == "" {
		return ""
	}
	return initial(words) + words[one:]
}

// accountPageBody is the Account page: contact details, invoices, and the client's money
// in trust across their matters, as one account.
type accountPageBody struct {
	*accountBody
	Name           string
	Editing        bool
	Rows           invoiceRows
	Replenishments []Replenishment
	Trust          int64
	Updated        string
	Entries        []ledgerRow
	Signed         bool // each entry is known to be money in or money out
	held           map[string]int64
}

func (s *Server) accountData(ctx context.Context, v *viewer, d *clientData, editing bool) error {
	b, err := s.account(ctx, v, d.Choice.Active)
	if err != nil {
		return err
	}
	b.DepositOK = s.anyDeposits(ctx, v, d.Choice)
	body := &accountPageBody{accountBody: b, Editing: editing, held: map[string]int64{}}
	if me, err := s.me(ctx, v); err == nil {
		body.Name = me.Name
	}
	invs, err := s.scopeInvoices(ctx, v, d.Choice)
	if err != nil {
		return err
	}
	for _, in := range invs {
		body.Rows = append(body.Rows, s.invoiceRow(ctx, v, d.Choice, in))
	}
	if trust, err := s.trust(ctx, v); err == nil {
		for _, t := range trust {
			body.Trust += t.BalanceCents
			body.held[t.MatterID] = t.BalanceCents
			for _, rq := range t.ReplenishmentRequests {
				if rq.Status == "active" && (d.Choice.Active == nil || d.Choice.Active.ID == t.MatterID) {
					body.Replenishments = append(body.Replenishments, rq)
				}
			}
		}
	}
	body.Entries, body.Signed = s.ledgerRows(ctx, v, d.Choice.All, body.held)
	if len(body.Entries) > zero {
		body.Updated = body.Entries[0].Date
	}
	d.Title, d.Body, d.Trail = "Account", body, []crumb{{Name: "Account"}}
	return nil
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request, v *viewer) {
	s.clientView(w, r, v, "account", "account", http.StatusOK, "", "", func(d *clientData) error {
		return s.accountData(r.Context(), v, d, r.URL.Query().Get("edit") != "")
	})
}

// saveContact saves the client's own contact details through the core (CORE-13), which
// keeps the old row with an end date and records the client as the actor. It answers
// the details as sent (the phone in +E.164 form) and the details saved before.
func (s *Server) saveContact(ctx context.Context, v *viewer, c MyContact) (MyContact, MyContact, error) {
	var current MyContact
	if err := s.api.Get(ctx, v.Token, "/api/v1/me/contact", &current); err != nil {
		return c, current, err
	}
	phone, err := accountPhone(c.Phone, s.firm(ctx, v))
	if err != nil {
		return c, current, err
	}
	c.Phone = phone
	// Absent optional fields must stay absent. An explicitly cleared saved
	// phone is sent as "", so a core that supports removal can version it.
	patch := struct {
		Email   string   `json:"email"`
		Phone   *string  `json:"phone,omitempty"`
		Address *Address `json:"address,omitempty"`
	}{Email: c.Email}
	if c.Phone != "" || current.Phone != "" {
		patch.Phone = &c.Phone
	}
	if c.MailingAddress != (Address{}) || current.MailingAddress != (Address{}) {
		patch.Address = &c.MailingAddress
	}
	return c, current, s.api.Patch(ctx, v.Token, "/api/v1/me/contact", patch, nil)
}

// contactRefused reports a save the client can fix (a field the module or the core
// turned down), as opposed to the core being unreachable.
func contactRefused(err error) bool {
	if st := coreapi.StatusOf(err); st == http.StatusBadRequest || st == http.StatusUnprocessableEntity {
		return true
	}
	_, ok := err.(*apiError)
	return ok
}

// accountPost saves the client's contact details from the Account form.
func (s *Server) accountPost(w http.ResponseWriter, r *http.Request, v *viewer) {
	c := MyContact{Email: strings.TrimSpace(r.PostFormValue("email")), Phone: strings.TrimSpace(r.PostFormValue("phone")),
		MailingAddress: Address{Line1: r.PostFormValue("line1"), Line2: r.PostFormValue("line2"), City: r.PostFormValue("city"),
			Region: r.PostFormValue("region"), PostalCode: r.PostFormValue("postal_code"), Country: r.PostFormValue("country")}}
	status, note, errText := http.StatusOK, "Saved.", ""
	sent, current, err := s.saveContact(r.Context(), v, c)
	if err != nil {
		if !contactRefused(err) {
			s.fail(w, r, false, err)
			return
		}
		status, note, errText = http.StatusBadRequest, "", accountError(err, sent.Phone == "" && current.Phone != "")
	}
	s.clientView(w, r, v, "account", "account", status, note, errText, func(d *clientData) error {
		if err := s.accountData(r.Context(), v, d, errText != ""); err != nil {
			return err
		}
		if errText != "" {
			d.Body.(*accountPageBody).Contact = sent
		}
		return nil
	})
}
