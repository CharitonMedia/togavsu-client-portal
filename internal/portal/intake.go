package portal

import (
	"context"
	"sort"
)

// Intake is the module that publishes detail_requests and serves the questionnaire
// client tab. When intake is absent or disabled, the view read answers 404; when the
// admin declined the optional views:intake.detail_requests:read scope, 403. Either
// way the portal hides the dashboard alert and every page still works.
const Intake = "intake"

// IntakeDetailRequest is a row of intake's published detail_requests view, keyed to
// core matters (record: matter, key: matter_id).
type IntakeDetailRequest struct {
	RequestID   string `json:"request_id"`
	MatterID    string `json:"matter_id"`
	SendID      string `json:"send_id"`
	ContactID   string `json:"contact_id"`
	FormTitle   string `json:"form_title"`
	Message     string `json:"message"`
	Status      string `json:"status"`
	RequestedAt int64  `json:"requested_at"`
}

// intakeFollowUp is one pending staff request for more intake details shown on the
// client's Dashboard.
type intakeFollowUp struct {
	RequestID   string `json:"request_id"`
	MatterID    string `json:"matter_id"`
	MatterLabel string `json:"matter_label,omitempty"`
	SendID      string `json:"send_id,omitempty"`
	FormTitle   string `json:"form_title,omitempty"`
	Message     string `json:"message,omitempty"`
	RequestedAt int64  `json:"requested_at,omitempty"`
	Link        string `json:"questionnaire_link"`
}

// intakeFollowUps reads pending staff detail requests for the viewer's own contact
// across the given matters. Rows belonging to another contact or no longer pending
// are omitted; missing intake or declined view scope returns nil gracefully.
func (s *Server) intakeFollowUps(ctx context.Context, v *viewer, contact string, matters []Matter) []intakeFollowUp {
	if contact == "" || len(matters) == zero {
		return nil
	}
	ids := make([]string, zero, len(matters))
	labels := make(map[string]string, len(matters))
	for _, m := range matters {
		ids = append(ids, m.ID)
		labels[m.ID] = m.Label()
	}
	rows, ok := readModuleView[IntakeDetailRequest](ctx, s, v, Intake, "detail_requests", ids)
	if !ok || len(rows) == zero {
		return nil
	}
	var out []intakeFollowUp
	for _, r := range rows {
		if r.Status != "pending" || r.ContactID != contact {
			continue
		}
		label, inScope := labels[r.MatterID]
		if !inScope {
			continue
		}
		out = append(out, intakeFollowUp{
			RequestID:   r.RequestID,
			MatterID:    r.MatterID,
			MatterLabel: label,
			SendID:      r.SendID,
			FormTitle:   r.FormTitle,
			Message:     r.Message,
			RequestedAt: r.RequestedAt,
			Link:        intakeQuestionnaireLink(r.MatterID, r.SendID),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RequestedAt != out[j].RequestedAt {
			return out[i].RequestedAt < out[j].RequestedAt
		}
		return out[i].RequestID < out[j].RequestID
	})
	return out
}

// intakeQuestionnaireLink opens intake's questionnaire client tab for the requested
// matter and (when provided) specific questionnaire send.
func intakeQuestionnaireLink(matterID, sendID string) string {
	return portalPath(Intake, "questionnaire", "matter_id", matterID, "send_id", sendID)
}
