package portal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
)

// Payment plans and invoice autopay are the core's (batch 3 PRD 5.11). The core owns
// the plan pages (/portal/plans/{id} to review and authorize, /portal/plans/{id}/method
// to change the card), the autopay checkbox on its pay page, and every charge. The
// portal only shows what the core answers for the signed-in client, with the core's own
// portal links, and relays Turn off autopay to the core as that client. It never builds
// a plan address, decides an amount or keeps a plan or autopay record.
//
// Plans show only while the firm's processor is the one that holds them (PRD 5.8). The
// core lists a client's plans whatever processor is picked, so the portal compares each
// plan's processor with the processor the core reports for the pay page and leaves out
// a plan the current processor doesn't run. When any read fails the card stays hidden
// and the rest of the page draws.

// Plan statuses the card shows. A past due plan is still running: the client updates
// the card or bank account from it.
const (
	planOffered = "offered"
	planActive  = "active"
	planPastDue = "past_due"
)

// Installment statuses that are still to come.
const (
	installmentUpcoming = "upcoming"
	installmentPending  = "pending"
)

// Portal link kinds of GET /api/v1/portal/links (CORE-42).
const (
	linkPlan   = "plan"
	linkMethod = "payment_method"
)

// autopayOn is an autopay that still charges invoices.
const autopayOn = "active"

// autopayScheduled is an autopay charge LawPay still holds.
const autopayScheduled = "scheduled"

// PaymentPlan is a plan as GET /api/v1/payment-plans gives it to the client.
type PaymentPlan struct {
	ID               string            `json:"id"`
	MatterID         string            `json:"matter_id"`
	MatterNumber     string            `json:"matter_number"`
	MatterName       string            `json:"matter_name"`
	Status           string            `json:"status"`
	Processor        string            `json:"processor"`
	TotalCents       int64             `json:"total_cents"`
	DownPaymentCents int64             `json:"down_payment_cents"`
	InstallmentCents int64             `json:"installment_cents"`
	InstallmentCount int               `json:"installment_count"`
	Interval         string            `json:"interval"`
	PaidCents        int64             `json:"paid_cents"`
	Installments     []PlanInstallment `json:"installments"`
}

// PlanInstallment is one installment date of a plan.
type PlanInstallment struct {
	Number      int    `json:"number"`
	DueOn       string `json:"due_on"`
	AmountCents int64  `json:"amount_cents"`
	Status      string `json:"status"`
}

// Autopay is an invoice autopay as GET /api/v1/invoice-autopay gives it to the client.
type Autopay struct {
	ID         string          `json:"id"`
	MatterID   string          `json:"matter_id"`
	MatterName string          `json:"matter_name"`
	CapCents   int64           `json:"cap_cents"`
	Status     string          `json:"status"`
	Charges    []AutopayCharge `json:"charges"`
}

// AutopayCharge is one invoice charge of an autopay.
type AutopayCharge struct {
	InvoiceID     string `json:"invoice_id"`
	InvoiceNumber string `json:"invoice_number"`
	AmountCents   int64  `json:"amount_cents"`
	ScheduledFor  string `json:"scheduled_for"`
	Status        string `json:"status"`
}

// PlanCard is one plan on the Payment plans card and in GET /api/payment-plans.
type PlanCard struct {
	ID               string `json:"id"`
	MatterID         string `json:"matter_id"`
	Matter           string `json:"matter"`
	Status           string `json:"status"`
	TotalCents       int64  `json:"total_cents"`
	DownPaymentCents int64  `json:"down_payment_cents"`
	InstallmentCents int64  `json:"installment_cents"`
	InstallmentCount int    `json:"installment_count"`
	Interval         string `json:"interval"`
	NextOn           string `json:"next_on,omitempty"`
	NextCents        int64  `json:"next_amount_cents,omitempty"`
	Action           string `json:"action"`
	URL              string `json:"url,omitempty"`
}

// HowOften is the plan's schedule in words.
func (p PlanCard) HowOften() string {
	return map[string]string{"week": "weekly", "two_weeks": "every two weeks", "month": "monthly"}[p.Interval]
}

// StatusLabel is the plan's status in words.
func (p PlanCard) StatusLabel() string {
	return map[string]string{planOffered: "Waiting for you to authorize", planActive: "Active", planPastDue: "Past due"}[p.Status]
}

// AutopayCard is one autopay on the dashboard and in GET /api/autopay.
type AutopayCard struct {
	ID        string          `json:"id"`
	MatterID  string          `json:"matter_id"`
	Matter    string          `json:"matter"`
	CapCents  int64           `json:"cap_cents"`
	Scheduled []AutopayCharge `json:"scheduled"`
}

// firmProcessor is the processor the core reports for its pay page: "lawpay" for the
// built-in LawPay connection, else the payment module's id. ok is false when the core
// didn't say.
func (s *Server) firmProcessor(ctx context.Context, v *viewer) (string, bool) {
	var out struct {
		Processor string `json:"processor"`
	}
	if err := s.api.Get(ctx, v.Token, "/api/v1/payments/hosted-fields", &out); err != nil {
		if st := coreapi.StatusOf(err); st != http.StatusForbidden && st != http.StatusNotFound && st != http.StatusConflict && st != http.StatusBadRequest {
			s.logf("client-portal: payment processor: %v", err)
		}
		return "", false
	}
	return out.Processor, out.Processor != ""
}

// portalLink is the core's portal address for a plan or its payment method page
// (CORE-42). The core hands these to firm staff and modules, not to a client, so the
// module asks with its own token, and only for a plan the client's own read returned.
func (s *Server) portalLink(ctx context.Context, kind, plan string) string {
	var out struct {
		URL string `json:"url"`
	}
	q := url.Values{"kind": {kind}, "id": {plan}}
	if err := s.api.Get(ctx, "", "/api/v1/portal/links?"+q.Encode(), &out); err != nil {
		s.logf("client-portal: portal link for plan %s: %v", plan, err)
		return ""
	}
	u, err := url.Parse(out.URL)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || !strings.HasPrefix(u.Path, "/portal/plans/") {
		return ""
	}
	return out.URL
}

// planCards lists the offered and running plans the core shows the client on the given
// matters, each with its next date and amount and the core's link. ok is false when
// plans aren't available to this client at all.
func (s *Server) planCards(ctx context.Context, v *viewer, matters []Matter) ([]PlanCard, bool) {
	if len(matters) == 0 {
		return nil, true
	}
	processor, ok := s.firmProcessor(ctx, v)
	if !ok {
		return nil, false
	}
	var cards []PlanCard
	for _, m := range matters {
		var page struct {
			Data []PaymentPlan `json:"data"`
		}
		if err := s.api.Get(ctx, v.Token, "/api/v1/payment-plans?limit=100&matter_id="+url.QueryEscape(m.ID), &page); err != nil {
			if st := coreapi.StatusOf(err); st != http.StatusForbidden && st != http.StatusNotFound && st != http.StatusConflict {
				s.logf("client-portal: payment plans on %s: %v", m.ID, err)
			}
			return nil, false
		}
		for _, p := range page.Data {
			if p.MatterID != m.ID || p.Processor != processor {
				continue
			}
			c := PlanCard{ID: p.ID, MatterID: p.MatterID, Matter: m.Label(), Status: p.Status, TotalCents: p.TotalCents,
				DownPaymentCents: p.DownPaymentCents, InstallmentCents: p.InstallmentCents, InstallmentCount: p.InstallmentCount, Interval: p.Interval}
			switch p.Status {
			case planOffered:
				c.Action, c.URL = "Review and authorize", s.portalLink(ctx, linkPlan, p.ID)
			case planActive, planPastDue:
				c.Action, c.URL = "Update card", s.portalLink(ctx, linkMethod, p.ID)
			default:
				continue
			}
			for _, in := range p.Installments {
				if in.Status == installmentUpcoming || in.Status == installmentPending {
					c.NextOn, c.NextCents = in.DueOn, in.AmountCents
					break
				}
			}
			cards = append(cards, c)
		}
	}
	return cards, true
}

// autopays lists the client's autopays that are on for the given matters.
func (s *Server) autopays(ctx context.Context, v *viewer, matters []Matter) []AutopayCard {
	if len(matters) == 0 {
		return nil
	}
	var page struct {
		Data []Autopay `json:"data"`
	}
	if err := s.api.Get(ctx, v.Token, "/api/v1/invoice-autopay?status="+autopayOn, &page); err != nil {
		if st := coreapi.StatusOf(err); st != http.StatusForbidden && st != http.StatusNotFound && st != http.StatusConflict {
			s.logf("client-portal: invoice autopay: %v", err)
		}
		return nil
	}
	labels := map[string]string{}
	for _, m := range matters {
		labels[m.ID] = m.Label()
	}
	var out []AutopayCard
	for _, a := range page.Data {
		label, ok := labels[a.MatterID]
		if !ok || a.Status != autopayOn {
			continue
		}
		c := AutopayCard{ID: a.ID, MatterID: a.MatterID, Matter: label, CapCents: a.CapCents, Scheduled: []AutopayCharge{}}
		for _, ch := range a.Charges {
			if ch.Status == autopayScheduled {
				c.Scheduled = append(c.Scheduled, ch)
			}
		}
		out = append(out, c)
	}
	return out
}

// autopayCancelFailed is the core's code when LawPay didn't confirm a cancel.
const autopayCancelFailed = "autopay_cancel_failed"

// stopAutopay turns the client's autopay off through the core, which cancels every
// charge LawPay still holds for it. It returns the autopay as it was before and how
// many scheduled charges were cancelled.
func (s *Server) stopAutopay(ctx context.Context, v *viewer, id string) (Autopay, int, error) {
	if !validID(id) {
		return Autopay{}, 0, errNotFound
	}
	var before Autopay
	if err := s.api.Get(ctx, v.Token, "/api/v1/invoice-autopay/"+id, &before); err != nil {
		return Autopay{}, 0, autopayError(err)
	}
	var after Autopay
	if err := s.api.Post(ctx, v.Token, "/api/v1/invoice-autopay/"+id+"/stop", nil, &after); err != nil {
		return Autopay{}, 0, autopayError(err)
	}
	cancelled := zero
	if before.Status == autopayOn {
		for _, ch := range before.Charges {
			if ch.Status == autopayScheduled {
				cancelled++
			}
		}
	}
	return before, cancelled, nil
}

// autopayError says what went wrong turning autopay off.
func autopayError(err error) error {
	if coreapi.CodeOf(err) == autopayCancelFailed {
		return &apiError{Status: http.StatusBadGateway, Code: autopayCancelFailed, Message: "LawPay didn't confirm the cancel, so autopay is still on. Try again in a few minutes, or call the firm."}
	}
	switch coreapi.StatusOf(err) {
	case http.StatusForbidden:
		return &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "The portal isn't allowed to turn off autopay. Call the firm to turn it off."}
	}
	return err
}

// dollars is an amount for reading: $5,000 for whole dollars, $750.50 otherwise.
func dollars(cents int64) string {
	sign := ""
	if cents < int64(zero) {
		sign, cents = "-", -cents
	}
	whole := fmt.Sprint(cents / 100)
	group := len("000")
	for i := len(whole) - group; i > zero; i -= group {
		whole = whole[:i] + "," + whole[i:]
	}
	if cents%100 == int64(zero) {
		return sign + "$" + whole
	}
	return fmt.Sprintf("%s$%s.%02d", sign, whole, cents%100)
}

// day is a core date or time as a calendar day, "Jan 15, 2027". Anything else is shown
// as the core sent it.
func day(s string) string {
	for _, layout := range []string{"2006-01-02", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("Jan 2, 2006")
		}
	}
	return s
}

// autopayOffBody is the result page after Turn off autopay.
type autopayOffBody struct {
	Matter    string
	Cancelled int
}

// stopAutopayPost turns an autopay off for the signed-in client and shows the result.
// A cancel LawPay didn't confirm, or a refusal, shows the dashboard with the reason.
func (s *Server) stopAutopayPost(w http.ResponseWriter, r *http.Request, v *viewer) {
	before, cancelled, err := s.stopAutopay(r.Context(), v, r.PathValue("autopay_id"))
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.Status != http.StatusNotFound {
			s.homeView(w, r, v, ae.Status, ae.Message)
			return
		}
		s.fail(w, r, false, err)
		return
	}
	s.clientView(w, r, v, "home", "autopay-off", http.StatusOK, "", "", func(d *clientData) error {
		label := before.MatterName
		if m, ok := d.Choice.has(before.MatterID); ok {
			label = m.Label()
		}
		d.Title, d.Body = "Autopay is off", autopayOffBody{Matter: label, Cancelled: cancelled}
		return nil
	})
}

// apiPaymentPlans is GET /api/payment-plans: the Payment plans card as JSON.
// available is false when plans aren't offered to this client right now.
func (s *Server) apiPaymentPlans(w http.ResponseWriter, r *http.Request, v *viewer) {
	c, err := s.choose(r.Context(), v, r.URL.Query().Get("matter_id"))
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	cards, ok := s.planCards(r.Context(), v, c.Scope())
	if cards == nil {
		cards = []PlanCard{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": cards, "available": ok})
}

// apiAutopay is GET /api/autopay: the client's autopays that are on.
func (s *Server) apiAutopay(w http.ResponseWriter, r *http.Request, v *viewer) {
	c, err := s.choose(r.Context(), v, r.URL.Query().Get("matter_id"))
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	out := s.autopays(r.Context(), v, c.Scope())
	if out == nil {
		out = []AutopayCard{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": out})
}

// apiStopAutopay is POST /api/autopay/{autopay_id}/stop: Turn off autopay.
func (s *Server) apiStopAutopay(w http.ResponseWriter, r *http.Request, v *viewer) {
	before, cancelled, err := s.stopAutopay(r.Context(), v, r.PathValue("autopay_id"))
	if err != nil {
		s.fail(w, r, true, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": before.ID, "matter_id": before.MatterID, "status": "stopped", "cancelled_charges": cancelled})
}
