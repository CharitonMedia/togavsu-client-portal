package portal

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
)

// The preview lets firm staff open a client's side of the portal from Togavsu, for a
// client with or without a sign-in. It draws the client's own pages from the same code.
// Every read is made as the staff member and kept to what the core would show that
// client: their client matters, shared documents, sent invoices, their own conversations
// and trust entries. It writes nothing: no message, upload, payment, sign-off, "viewed"
// mark, timeline row or email, and every button that would leads to a page saying so.
// The client is never signed in and no sign-in is made.

// previewPath is where the client's pages live in a preview: previewPath/{contact}/client/...
const previewPath = "/staff/preview"

// previewOf is the client a staff member is looking at the portal as.
type previewOf struct {
	ContactID string
	Name      string
	SignIn    bool
	// Matter is the matter chosen in the preview. It rides on the links: a preview never
	// changes the matter the client's own portal opens on.
	Matter string
	listed bool
	all    []Matter
}

// previewed serves a client page to staff as one client.
func (s *Server) previewed(h handler) http.HandlerFunc {
	return s.staffPage(func(w http.ResponseWriter, r *http.Request, v *viewer) {
		pv, err := s.previewViewer(r.Context(), v, r.PathValue("contact_id"))
		if err != nil {
			s.fail(w, r, false, err)
			return
		}
		pv.Preview.Matter = r.URL.Query().Get("matter_id")
		h(w, r, pv)
	})
}

// previewViewer is the viewer behind a preview's pages: the staff member's token, the
// client's contact. A contact who is no matter's client is 404.
func (s *Server) previewViewer(ctx context.Context, v *viewer, contact string) (*viewer, error) {
	if !validID(contact) {
		return nil, errNotFound
	}
	c, err := s.contact(ctx, v, contact)
	if err != nil {
		return nil, err
	}
	ps, err := coreapi.List[Party](ctx, s.api, v.Token, "/api/v1/matter-parties?limit=100&contact_id="+url.QueryEscape(contact))
	if err != nil {
		return nil, err
	}
	client := false
	for _, p := range ps {
		client = client || (p.Role == "client" && p.ContactID == contact)
	}
	if !client {
		return nil, errNotFound
	}
	pv := *v
	pv.Preview = &previewOf{ContactID: contact, Name: c.Name()}
	pv.UserID, pv.matters, pv.missing = "", map[string]Matter{}, map[string]bool{}
	// With a sign-in, the client's own "new" marks and chosen matter show.
	var acc ClientAccess
	if err := s.api.Get(ctx, v.Token, "/api/v1/client-access?contact_id="+url.QueryEscape(contact), &acc); err == nil {
		pv.UserID, pv.Preview.SignIn = acc.UserID, acc.Active
	} else if !coreapi.IsNotFound(err) {
		return nil, err
	}
	return &pv, nil
}

// previewMatters are the matters the previewed client reads, in the core's client order.
func (s *Server) previewMatters(ctx context.Context, v *viewer) ([]Matter, error) {
	if v.Preview.listed {
		return v.Preview.all, nil
	}
	ps, err := coreapi.List[Party](ctx, s.api, v.Token, "/api/v1/matter-parties?limit=100&contact_id="+url.QueryEscape(v.Preview.ContactID))
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if _, seen := v.matters[p.MatterID]; seen || p.Role != "client" || p.ContactID != v.Preview.ContactID {
			continue
		}
		var m Matter
		if err := s.api.Get(ctx, v.Token, "/api/v1/matters/"+url.PathEscape(p.MatterID), &m); err != nil {
			return nil, err
		}
		if m.shows(s.c.Now().In(s.firm(ctx, v).Zone())) {
			v.matters[m.ID] = m
			v.Preview.all = append(v.Preview.all, m)
		}
	}
	sortForClient(v.Preview.all)
	v.Preview.listed = true
	return v.Preview.all, nil
}

// shows reports whether a client still reads the matter: any that isn't closed, and a
// closed one through its last day, in the firm's own time zone.
func (m Matter) shows(now time.Time) bool {
	if m.Status != "closed" {
		return true
	}
	last, ok := m.lastDay()
	return ok && now.Format(time.DateOnly) <= last.Format(time.DateOnly)
}

// sortForClient is the core's order of a client's matters: newest opened first.
func sortForClient(ms []Matter) {
	sort.SliceStable(ms, func(i, j int) bool {
		if ms[i].OpenedOn != ms[j].OpenedOn {
			return ms[i].OpenedOn > ms[j].OpenedOn
		}
		if ms[i].Number != ms[j].Number {
			return ms[i].Number > ms[j].Number
		}
		return ms[i].ID < ms[j].ID
	})
}

// --- the client's own records: the core's /me reads, or the same rows read as staff ---

// trust is each of the client's matters with their balance and active deposit requests.
func (s *Server) trust(ctx context.Context, v *viewer) ([]TrustMatter, error) {
	if v.Preview == nil {
		var page struct {
			Data []TrustMatter `json:"data"`
		}
		err := s.api.Get(ctx, v.Token, "/api/v1/me/trust", &page)
		return page.Data, err
	}
	ms, err := s.previewMatters(ctx, v)
	if err != nil {
		return nil, err
	}
	var out []TrustMatter
	for _, m := range ms {
		row := TrustMatter{MatterID: m.ID}
		of := "limit=100&matter_id=" + url.QueryEscape(m.ID)
		sums, err := coreapi.List[struct {
			Scope    string `json:"scope"`
			ClientID string `json:"client_id"`
			MatterID string `json:"matter_id"`
			Cents    int64  `json:"balance_cents"`
		}](ctx, s.api, v.Token, "/api/v1/trust/balances?"+of+"&client_id="+url.QueryEscape(v.Preview.ContactID))
		if err != nil {
			return nil, err
		}
		for _, b := range sums {
			if b.Scope == "matter" && b.ClientID == v.Preview.ContactID && b.MatterID == m.ID {
				row.BalanceCents += b.Cents
			}
		}
		asks, err := coreapi.List[struct {
			Replenishment
			ClientID string `json:"client_id"`
			Asked    int64  `json:"amount_requested_cents"`
		}](ctx, s.api, v.Token, "/api/v1/trust-replenishment-requests?status=active&"+of)
		if err != nil {
			return nil, err
		}
		for _, a := range asks {
			if a.ClientID == v.Preview.ContactID {
				a.AmountCents = a.Asked
				row.ReplenishmentRequests = append(row.ReplenishmentRequests, a.Replenishment)
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// trustLedger is the client's entries on one matter, in the core's posting order.
func (s *Server) trustLedger(ctx context.Context, v *viewer, matter string) ([]TrustEntry, error) {
	if v.Preview == nil {
		return coreapi.List[TrustEntry](ctx, s.api, v.Token, "/api/v1/me/trust-ledger?matter_id="+url.QueryEscape(matter))
	}
	rows, err := coreapi.List[struct {
		ClientID    string    `json:"client_id"`
		MatterID    string    `json:"matter_id"`
		CreatedAt   time.Time `json:"created_at"`
		EffectiveOn string    `json:"effective_on"`
		Type        string    `json:"entry_type"`
		AmountCents int64     `json:"amount_cents"`
		Description string    `json:"description"`
	}](ctx, s.api, v.Token, "/api/v1/trust-ledger?limit=100&matter_id="+url.QueryEscape(matter)+"&client_id="+url.QueryEscape(v.Preview.ContactID))
	if err != nil {
		return nil, err
	}
	zone := s.firm(ctx, v).Zone()
	var out []TrustEntry
	for _, e := range rows {
		if e.ClientID != v.Preview.ContactID || e.MatterID != matter {
			continue
		}
		day := e.EffectiveOn
		if day == "" {
			day = e.CreatedAt.In(zone).Format(time.DateOnly)
		}
		out = append(out, TrustEntry{Date: day, Type: e.Type, AmountCents: e.AmountCents, Description: e.Description})
	}
	return out, nil
}

// clientKinds are the calendar entries a client sees as appointments.
var clientKinds = map[string]bool{"client_meeting": true, "court_date": true}

// appointments are the client's coming meetings and court dates.
func (s *Server) appointments(ctx context.Context, v *viewer) ([]Appointment, error) {
	if v.Preview == nil {
		var page struct {
			Data []Appointment `json:"data"`
		}
		err := s.api.Get(ctx, v.Token, "/api/v1/me/appointments", &page)
		return page.Data, err
	}
	ms, err := s.previewMatters(ctx, v)
	if err != nil {
		return nil, err
	}
	now := s.c.Now().UTC()
	var out []Appointment
	for _, m := range ms {
		rows, err := coreapi.List[struct {
			Title    string    `json:"title"`
			Kind     string    `json:"kind"`
			StartsAt time.Time `json:"starts_at"`
			EndsAt   time.Time `json:"ends_at"`
			AllDay   bool      `json:"all_day"`
			Location string    `json:"location"`
			MatterID string    `json:"matter_id"`
		}](ctx, s.api, v.Token, "/api/v1/calendar-events?limit=100&matter_id="+url.QueryEscape(m.ID)+"&from_time="+url.QueryEscape(now.Format(time.RFC3339)))
		if err != nil {
			return nil, err
		}
		for _, e := range rows {
			if clientKinds[e.Kind] && e.MatterID == m.ID && !e.EndsAt.Before(now) {
				out = append(out, Appointment{Title: e.Title, Kind: e.Kind, Start: e.StartsAt.UTC().Format(time.RFC3339),
					End: e.EndsAt.UTC().Format(time.RFC3339), AllDay: e.AllDay, Location: e.Location, MatterID: e.MatterID})
			}
		}
	}
	return out, nil
}

// details are the client's email, phone and mailing address.
func (s *Server) details(ctx context.Context, v *viewer) (MyContact, error) {
	var c MyContact
	if v.Preview == nil {
		return c, s.api.Get(ctx, v.Token, "/api/v1/me/contact", &c)
	}
	today := s.c.Now().In(s.firm(ctx, v).Zone()).Format(time.DateOnly)
	of := "?limit=100&contact_id=" + url.QueryEscape(v.Preview.ContactID)
	type term struct {
		Primary bool   `json:"primary"`
		From    string `json:"effective_from"`
		To      string `json:"effective_to"`
	}
	current := func(t term) bool {
		return t.Primary && (t.From == "" || t.From <= today) && (t.To == "" || t.To > today)
	}
	emails, err := coreapi.List[struct {
		term
		Email string `json:"email"`
	}](ctx, s.api, v.Token, "/api/v1/contact-emails"+of)
	if err != nil {
		return c, err
	}
	for _, e := range emails {
		if c.Email == "" && current(e.term) {
			c.Email = e.Email
		}
	}
	phones, err := coreapi.List[struct {
		term
		Phone string `json:"e164"`
	}](ctx, s.api, v.Token, "/api/v1/contact-phones"+of)
	if err != nil {
		return c, err
	}
	for _, p := range phones {
		if c.Phone == "" && current(p.term) {
			c.Phone = p.Phone
		}
	}
	places, err := coreapi.List[struct {
		term
		Address
	}](ctx, s.api, v.Token, "/api/v1/contact-addresses"+of)
	if err != nil {
		return c, err
	}
	for _, a := range places {
		if c.MailingAddress.Line1 == "" && current(a.term) {
			c.MailingAddress = a.Address
		}
	}
	return c, nil
}

// previewTabs are the client tabs of the modules that come with Togavsu, each with views
// it publishes, which show whether the module is on: the core lists client tabs only to a
// client.
var previewTabs = []struct {
	NavTab
	views []string
}{
	{NavTab{ModuleID: Intake, TabID: "questionnaire", Title: "Your questionnaire"}, []string{"intake_summary", "detail_requests"}},
	{NavTab{ModuleID: "discovery", TabID: "answers", Title: "Discovery questions"}, []string{"privilege_log"}},
}

// nav lists the client tabs other modules add. A failed read adds none.
func (s *Server) nav(ctx context.Context, v *viewer, matters []Matter) []NavTab {
	if v.Preview == nil {
		var page struct {
			Data []NavTab `json:"data"`
		}
		_ = s.api.Get(ctx, v.Token, "/api/v1/nav/client-context", &page)
		return page.Data
	}
	var out []NavTab
	for _, t := range previewTabs {
		if len(matters) == zero {
			break
		}
		// A module that is off answers 404. One that is on answers, or refuses this
		// module the view.
		if slices.ContainsFunc(t.views, func(view string) bool {
			err := s.api.Get(ctx, v.Token, "/api/v1/modules/"+t.ModuleID+"/views/"+view+"?record_id="+url.QueryEscape(matters[0].ID), nil)
			return err == nil || coreapi.StatusOf(err) == http.StatusForbidden
		}) {
			out = append(out, t.NavTab)
		}
	}
	return out
}

// --- where a preview's buttons go ---

// outside is an address outside the client's pages (paying, signing, another module). In a
// preview it is the page that says what would open.
func outside(v *viewer, href, what string) string {
	if v.Preview == nil {
		return href
	}
	return link(v, "/client/stopped", "what", what)
}

var stops = map[string]struct{ Title, Text string }{
	"pay":           {"The payment page opens here", "The client pays by card or bank account on the firm's secure payment page. This is a preview, so nothing was opened or charged."},
	"sign":          {"The signing page opens here", "The client reads and signs the document there. This is a preview, so nothing was signed."},
	"questionnaire": {"The client's questionnaire opens here", "The client answers the firm's questions there, one part at a time. To read or fill in this client's answers yourself, open Intake on their matter."},
	"discovery":     {"The client's discovery requests open here", "The client answers each request there. To see this client's answers, open Discovery on their matter."},
	"module":        {"Another page opens here", "This part of the portal has its own page. This is a preview, so it stays closed."},
	"password":      {"The password page opens here", "The client changes their own password there. This is a preview, so nothing was changed."},
	"sign-out":      {"The client signs out here", "You're looking at a preview, and you're still signed in as yourself."},
	"archive":       {"The download starts here", "The client gets every document on this page in one zip file. In the preview, use Download beside a document."},
	"message":       {"The message is sent here", "This is a preview, so nothing was sent and nobody was told. To write to this client, use Messages on their matter."},
	"details":       {"The client's changes are saved here", "This is a preview, so nothing was changed. To change these details yourself, open the client's contact."},
}

// stoppedPage says what a button does for the client, in place of doing it.
func (s *Server) stoppedPage(w http.ResponseWriter, r *http.Request, v *viewer) {
	s.stopped(w, r, v, r.URL.Query().Get("what"))
}

func (s *Server) stopped(w http.ResponseWriter, r *http.Request, v *viewer, what string) {
	stop, ok := stops[what]
	if !ok {
		stop = stops["module"]
	}
	s.clientView(w, r, v, "home", "preview-stop", http.StatusOK, "", "", func(d *clientData) error {
		d.Title, d.Body, d.Trail = stop.Title, stop, []crumb{{Name: "Preview"}}
		return nil
	})
}

// stop answers a preview's form with its page, having done nothing.
func (s *Server) stop(what string) handler {
	return func(w http.ResponseWriter, r *http.Request, v *viewer) { s.stopped(w, r, v, what) }
}

// previewUpload answers the page script's upload without reading the file.
func (s *Server) previewUpload(w http.ResponseWriter, _ *http.Request, _ *viewer) {
	writeJSONError(w, conflict("This is a preview, so the file wasn't uploaded."))
}

// previewMatter switches the preview to another of the client's matters.
func (s *Server) previewMatter(w http.ResponseWriter, r *http.Request, v *viewer) {
	matter := r.PostFormValue("matter_id")
	if _, err := s.choose(r.Context(), v, matter); err != nil {
		s.fail(w, r, false, err)
		return
	}
	u, _ := url.Parse(safeNext(r.PostFormValue("next")))
	v.Preview.Matter = matter
	params := []string{}
	for k := range u.Query() {
		if k != "context" && k != "matter_id" {
			params = append(params, k, u.Query().Get(k))
		}
	}
	http.Redirect(w, r, link(v, u.Path, params...), http.StatusSeeOther)
}

// --- choosing a client ---

// previewRow is one client a staff member can look at the portal as.
type previewRow struct {
	ContactID string
	Name      string
	Matters   []Matter
}

const previewTemplates = `
{{define "preview-list"}}{{template "staff-top" .}}
<h1>See what a client sees</h1>
<p>Pick a client to open their side of the portal. Nothing you press in there is saved, sent, paid or marked as read, and the client doesn't know you looked.</p>
<ul class="access" data-preview-list>{{range .Body}}<li data-contact="{{.ContactID}}"><a class="button" href="{{link $.V (print "/staff/preview/" .ContactID "/client/home")}}">{{.Name}}</a> {{range $i, $m := .Matters}}{{if $i}}, {{end}}<span class="matter">{{$m.Label}}</span>{{end}}</li>{{else}}<li>No client has a matter in the portal yet.</li>{{end}}</ul>
{{template "bottom"}}{{end}}
`

// previewListPage lists the clients with a matter in the portal. Named with contact_id,
// it opens that client's Dashboard.
func (s *Server) previewListPage(w http.ResponseWriter, r *http.Request, v *viewer) {
	ctx := r.Context()
	if id := r.URL.Query().Get("contact_id"); id != "" {
		http.Redirect(w, r, link(v, previewPath+"/"+url.PathEscape(id)+"/client/home", "matter_id", r.URL.Query().Get("matter_id")), http.StatusSeeOther)
		return
	}
	ms, err := s.listMatters(ctx, v, "")
	if err != nil {
		s.fail(w, r, false, err)
		return
	}
	ps, err := coreapi.List[Party](ctx, s.api, v.Token, "/api/v1/matter-parties?limit=100")
	if err != nil {
		s.fail(w, r, false, err)
		return
	}
	shown := map[string]Matter{}
	for _, m := range ms {
		if m.shows(s.c.Now().In(s.firm(ctx, v).Zone())) {
			shown[m.ID] = m
		}
	}
	of := map[string][]Matter{}
	for _, p := range ps {
		if m, ok := shown[p.MatterID]; ok && p.Role == "client" {
			of[p.ContactID] = append(of[p.ContactID], m)
		}
	}
	var rows []previewRow
	for id, mine := range of {
		c, err := s.contact(ctx, v, id)
		if err != nil {
			continue
		}
		sortForClient(mine)
		rows = append(rows, previewRow{ContactID: id, Name: c.Name(), Matters: mine})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := strings.ToLower(rows[i].Name), strings.ToLower(rows[j].Name)
		return a < b || (a == b && rows[i].ContactID < rows[j].ContactID)
	})
	s.staffRender(w, http.StatusOK, "preview-list", staffData{Title: "See what a client sees", V: v, Body: rows})
}
