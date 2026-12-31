package portal

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// JSON endpoints for what the client pages show and do, and for the staff new-message
// form and widget. Each reads or acts through the same code as its page, so an agent
// sees and changes exactly what the person would.

// activeMatterID is the active matter's id, or nil when none is chosen.
func activeMatterID(c Choice) *string {
	if c.Active == nil {
		return nil
	}
	id := c.Active.ID
	return &id
}

// chooseFrom resolves the matter_id query parameter as the client pages do: a matter
// the client can't read is 404.
func (s *Server) chooseFrom(r *http.Request, v *viewer) (Choice, error) {
	return s.choose(r.Context(), v, r.URL.Query().Get("matter_id"))
}

// --- matters ---

func (s *Server) apiMyMatters(w http.ResponseWriter, r *http.Request, v *viewer) {
	c, err := s.choose(r.Context(), v, "")
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	all := c.All
	if all == nil {
		all = []Matter{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": all, "active_matter_id": activeMatterID(c)})
}

// --- dashboard ---

// firmContact is how the access-ended page tells the client to reach the firm.
type firmContact struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Email string `json:"email"`
}

type replenishmentJSON struct {
	Replenishment
	DepositLink string `json:"deposit_link,omitempty"`
}

type dashboardJSON struct {
	AccessEnded    bool                `json:"access_ended"`
	Firm           *firmContact        `json:"firm,omitempty"`
	ActiveMatterID *string             `json:"active_matter_id"`
	Replenishments []replenishmentJSON `json:"replenishment_requests"`
	DepositLink    string              `json:"deposit_link,omitempty"`
	homeBody
}

func (s *Server) apiDashboard(w http.ResponseWriter, r *http.Request, v *viewer) {
	ctx := r.Context()
	c, err := s.chooseFrom(r, v)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	if len(c.All) == zero {
		f := s.firm(ctx, v)
		writeJSON(w, http.StatusOK, dashboardJSON{AccessEnded: true, Firm: &firmContact{Name: f.Name, Phone: f.Phone, Email: f.Email},
			Replenishments: []replenishmentJSON{}})
		return
	}
	b, err := s.dashboard(ctx, v, c)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	out := dashboardJSON{ActiveMatterID: activeMatterID(c), Replenishments: []replenishmentJSON{}, homeBody: b}
	for _, rq := range b.Replenishments {
		rj := replenishmentJSON{Replenishment: rq}
		if b.DepositOK && c.Active != nil {
			rj.DepositLink = depositLink(c.Active.ID, rq.ID)
		}
		out.Replenishments = append(out.Replenishments, rj)
	}
	if b.DepositOK && c.Active != nil {
		out.DepositLink = depositLink(c.Active.ID, "")
	}
	if out.Awaiting == nil {
		out.Awaiting = []awaiting{}
	}
	if out.IntakeFollowUps == nil {
		out.IntakeFollowUps = []intakeFollowUp{}
	}
	writeJSON(w, http.StatusOK, out)
}

// --- documents ---

type signatureJSON struct {
	SignatureRequest
	SignLink string `json:"sign_link,omitempty"`
}

type documentJSON struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Extension    string          `json:"extension"`
	MatterID     string          `json:"matter_id"`
	CreatedAt    string          `json:"created_at"`
	AddedAt      string          `json:"added_at,omitempty"`
	FromClient   bool            `json:"from_client"`
	New          bool            `json:"new"`
	Signatures   []signatureJSON `json:"signatures"`
	ViewPath     string          `json:"view_path,omitempty"`
	DownloadPath string          `json:"download_path,omitempty"`
}

func docJSON(f File, isNew bool, sigs []SignatureRequest) documentJSON {
	d := documentJSON{ID: f.ID, Name: f.Name, Extension: f.Extension, CreatedAt: f.CreatedAt, New: isNew,
		Signatures: []signatureJSON{}, ViewPath: downloadPath(f, "inline"), DownloadPath: downloadPath(f, "attachment")}
	if f.MatterID != nil {
		d.MatterID = *f.MatterID
	}
	for _, sg := range sigs {
		sj := signatureJSON{SignatureRequest: sg}
		if sg.Status == "awaiting_client" {
			sj.SignLink = signLink(sg.SigningRequestID)
		}
		d.Signatures = append(d.Signatures, sj)
	}
	return d
}

func (s *Server) apiDocuments(w http.ResponseWriter, r *http.Request, v *viewer) {
	c, err := s.chooseFrom(r, v)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	if c.Active == nil {
		writeJSONError(w, &apiError{Status: http.StatusBadRequest, Code: "matter_required", Message: "Choose a matter first."})
		return
	}
	docs, err := s.signedDocuments(r.Context(), v, c.Active.ID)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	out := make([]documentJSON, 0, len(docs))
	for _, d := range docs {
		j := docJSON(d.File, d.New, d.Signatures)
		j.FromClient = d.FromClient
		if !d.Added.IsZero() {
			j.AddedAt = d.Added.UTC().Format(time.RFC3339)
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"matter_id": c.Active.ID, "data": out})
}

func (s *Server) apiViewDocument(w http.ResponseWriter, r *http.Request, v *viewer) {
	f, err := s.openDocument(r.Context(), v, r.PathValue("file_id"))
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	past, err := s.documentHistory(r.Context(), []File{f})
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	j := docJSON(f, false, nil)
	j.FromClient = f.Source == clientUpload
	if p, ok := past[f.ID]; ok {
		j.FromClient, j.AddedAt = p.fromClient, p.added.Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, j)
}

// --- invoices ---

type invoiceJSON struct {
	Invoice
	PDFPath string `json:"pdf_path"`
	PayLink string `json:"pay_link,omitempty"`
}

func (s *Server) invoiceOut(ctx context.Context, v *viewer, in Invoice) invoiceJSON {
	out := invoiceJSON{Invoice: in, PDFPath: "/api/v1/invoices/" + in.ID + "/pdf"}
	if invoicePayable(in) && s.depositsEnabled(ctx, v, in.MatterID) {
		out.PayLink = payLink(in)
	}
	return out
}

func (s *Server) apiInvoices(w http.ResponseWriter, r *http.Request, v *viewer) {
	c, err := s.chooseFrom(r, v)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	all, err := s.scopeInvoices(r.Context(), v, c)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	out := make([]invoiceJSON, 0, len(all))
	for _, in := range all {
		out = append(out, s.invoiceOut(r.Context(), v, in))
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (s *Server) apiGetInvoice(w http.ResponseWriter, r *http.Request, v *viewer) {
	c, err := s.choose(r.Context(), v, "")
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	in, err := s.openInvoice(r.Context(), v, c, r.PathValue("invoice_id"))
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	writeJSON(w, http.StatusOK, s.invoiceOut(r.Context(), v, in))
}

// --- account ---

type accountJSON struct {
	*accountBody
	ActiveMatterID *string `json:"active_matter_id"`
	DepositLink    string  `json:"deposit_link,omitempty"`
}

func (s *Server) apiAccount(w http.ResponseWriter, r *http.Request, v *viewer) {
	c, err := s.chooseFrom(r, v)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	b, err := s.account(r.Context(), v, c.Active)
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	if b.Ledger == nil {
		b.Ledger = []TrustEntry{}
	}
	out := accountJSON{accountBody: b, ActiveMatterID: activeMatterID(c)}
	if b.DepositOK && c.Active != nil {
		out.DepositLink = depositLink(c.Active.ID, "")
	}
	writeJSON(w, http.StatusOK, out)
}

// apiUpdateAccount saves the client's contact details. A field left out keeps its saved
// value; an address that is sent replaces the whole saved address, as the form does.
func (s *Server) apiUpdateAccount(w http.ResponseWriter, r *http.Request, v *viewer) {
	var in struct {
		Email   *string  `json:"email"`
		Phone   *string  `json:"phone"`
		Address *Address `json:"address"`
	}
	if e := decodeJSON(r, &in); e != nil {
		writeJSONError(w, e)
		return
	}
	ctx := r.Context()
	var c MyContact
	if err := s.api.Get(ctx, v.Token, "/api/v1/me/contact", &c); err != nil {
		s.fail(w, r, true, err)
		return
	}
	if in.Email != nil {
		c.Email = strings.TrimSpace(*in.Email)
	}
	if in.Phone != nil {
		c.Phone = strings.TrimSpace(*in.Phone)
	}
	if in.Address != nil {
		c.MailingAddress = *in.Address
	}
	sent, current, err := s.saveContact(ctx, v, c)
	if err != nil {
		if !contactRefused(err) {
			s.fail(w, r, true, err)
			return
		}
		writeJSONError(w, badRequest(accountError(err, sent.Phone == "" && current.Phone != "")))
		return
	}
	var saved MyContact
	if err := s.api.Get(ctx, v.Token, "/api/v1/me/contact", &saved); err != nil {
		s.fail(w, r, true, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"contact": saved})
}

// --- staff: new-message form and widget ---

func (s *Server) apiThreadOptions(w http.ResponseWriter, r *http.Request, v *viewer) {
	body, err := s.newThreadBody(r.Context(), v, r.URL.Query().Get("matter_id"))
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	out := map[string]any{"max_chars": body["Max"]}
	if m, ok := body["Matter"]; ok {
		clients, _ := body["Clients"].([]clientOption)
		files, _ := body["Files"].([]File)
		if clients == nil {
			clients = []clientOption{}
		}
		if files == nil {
			files = []File{}
		}
		out["matter"], out["clients"], out["files"] = m, clients, files
	} else {
		ms, _ := body["Matters"].([]Matter)
		if ms == nil {
			ms = []Matter{}
		}
		out["matters"] = ms
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) apiWidget(w http.ResponseWriter, r *http.Request, v *viewer) {
	unread, ts, err := s.widget(r.Context(), v, r.URL.Query().Get("matter_id"))
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	if ts == nil {
		ts = []Thread{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"unread": unread, "data": ts})
}
