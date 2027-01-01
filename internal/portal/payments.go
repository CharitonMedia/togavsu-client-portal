package portal

import (
	"context"
	"net/http"
	"net/url"

	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
)

// Payments are the core's (core PRD section 8.23, decision of Dec 3, 2026): LawPay is
// the core's default card processor, and a client pays through the core's own pay
// page, /portal/pay, which owns the Hosted Fields card form, the signed session and
// the charge. As in Unified, a client payment is always a trust deposit on one
// matter: Pay on an invoice opens a deposit on that invoice's matter, and staff apply
// trust to the invoice. The portal reads the core's matter payability with the
// client's context token, so the core decides whether deposits are set up and the
// client may pay on the matter; on any failure the portal shows no Pay or Make a
// deposit control and every page still works. The portal never decides an amount or
// a destination and never names a guessed matter: it links with explicit ids only.
//
// Signing still comes from the lawpay-docuseal module's published signature_requests
// view (SPEC section 7), keyed to the core file record. When that module is missing
// or disabled the view read answers 404; when the admin declined the optional scope,
// 403. Either way the portal shows no Sign control.

// Provider is the module that publishes signature_requests and serves the sign tab.
const Provider = "lawpay-docuseal"

// corePayPath is the core's client pay page.
const corePayPath = "/portal/pay"

// MatterPayability is GET /api/v1/matters/{matter_id}/payability.
type MatterPayability struct {
	MatterID             string `json:"matter_id"`
	TrustDepositsEnabled bool   `json:"trust_deposits_enabled"`
	MinimumDepositCents  int64  `json:"minimum_deposit_cents"`
}

// SignatureRequest is a row of signature_requests.
type SignatureRequest struct {
	FileID           string `json:"file_id"`
	SigningRequestID string `json:"signing_request_id"`
	MatterID         string `json:"matter_id"`
	SignerContactID  string `json:"signer_contact_id"`
	Status           string `json:"status"`
	SentAt           int64  `json:"sent_at"`
	ExpiresAt        *int64 `json:"expires_at"`
}

// readModuleView reads one published view from module for the given core record ids.
// ok is false when the view isn't available to this viewer for any reason (missing or
// disabled module, declined optional scope, or core error).
func readModuleView[T any](ctx context.Context, s *Server, v *viewer, module, view string, ids []string) ([]T, bool) {
	if len(ids) == zero {
		return nil, true
	}
	q := url.Values{}
	for _, id := range ids {
		q.Add("record_id", id)
	}
	var out struct {
		Data []T `json:"data"`
	}
	if err := s.api.Get(ctx, v.Token, "/api/v1/modules/"+module+"/views/"+view+"?"+q.Encode(), &out); err != nil {
		if st := coreapi.StatusOf(err); st != http.StatusNotFound && st != http.StatusForbidden {
			s.logf("client-portal: %s view %s: %v", module, view, err)
		}
		return nil, false
	}
	return out.Data, true
}

// readView reads one of the provider's views for the record ids. ok is false when the
// view isn't available to this viewer for any reason.
func readView[T any](ctx context.Context, s *Server, v *viewer, view string, ids []string) ([]T, bool) {
	return readModuleView[T](ctx, s, v, Provider, view, ids)
}

// depositsEnabled reports whether the core lets the client make a trust deposit on
// the matter: payments set up in Admin > Payments and the client a client party on
// it. Answers are kept for the request.
func (s *Server) depositsEnabled(ctx context.Context, v *viewer, matter string) bool {
	if matter == "" || !validID(matter) {
		return false
	}
	if ok, seen := v.payable[matter]; seen {
		return ok
	}
	var out MatterPayability
	err := s.api.Get(ctx, v.Token, "/api/v1/matters/"+url.PathEscape(matter)+"/payability", &out)
	if err != nil {
		if st := coreapi.StatusOf(err); st != http.StatusNotFound && st != http.StatusForbidden && st != http.StatusConflict {
			s.logf("client-portal: matter payability %s: %v", matter, err)
		}
	}
	ok := err == nil && out.MatterID == matter && out.TrustDepositsEnabled
	v.payable[matter] = ok
	return ok
}

// invoicePayable is the core's rule for an invoice a client may fund (billing
// Invoice.Open): sent or viewed with a balance due. It is read from the invoice the
// list already holds, because the core's per-invoice payability read marks a sent
// invoice viewed when a client calls it, and listing must not.
func invoicePayable(in Invoice) bool {
	return (in.Status == "sent" || in.Status == "viewed") && in.BalanceDueCents > int64(zero)
}

// signatures lists, per file, the signature requests whose signer is the viewer's own
// contact. Another signer's row on the same file shows nothing.
func (s *Server) signatures(ctx context.Context, v *viewer, contact string, fileIDs []string) map[string][]SignatureRequest {
	rows, _ := readView[SignatureRequest](ctx, s, v, "signature_requests", fileIDs)
	out := map[string][]SignatureRequest{}
	for _, r := range rows {
		if r.SignerContactID == contact {
			out[r.FileID] = append(out[r.FileID], r)
		}
	}
	return out
}

// payLink opens the core's pay page for a trust deposit on the invoice's own matter,
// top level, returning to Account, where the deposit shows in their trust activity: the
// invoice itself stays due until staff apply the money. The invoice's id lets the core fill in the balance
// due and name the invoice; the link itself never carries an amount. A core that doesn't
// know invoice_id ignores it and opens a plain deposit.
func payLink(in Invoice) string {
	return corePay("matter_id", in.MatterID, "invoice_id", in.ID, "return_to", portalPath(ID, "account"))
}

// depositLink opens the core's pay page for a trust deposit on one matter; an active
// replenishment request makes the core start from that request's amount.
func depositLink(matterID, replenishmentID string) string {
	return corePay("matter_id", matterID, "replenishment_request_id", replenishmentID, "return_to", portalPath(ID, "home"))
}

func corePay(params ...string) string {
	return corePayPath + "?" + pairs(params).Encode()
}

// signLink opens the provider's sign tab for one signing request.
func signLink(requestID string) string {
	return portalPath(Provider, "sign", "signing_request_id", requestID, "return_to", portalPath(ID, "documents"))
}
