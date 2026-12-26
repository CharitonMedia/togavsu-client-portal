package portal

import (
	"bytes"
	"strings"
	"testing"
)

func TestIntakeQuestionnaireLink(t *testing.T) {
	if got := intakeQuestionnaireLink("m-1", "send-1"); got != "/portal/intake/questionnaire?matter_id=m-1&send_id=send-1" {
		t.Errorf("with matter and send = %q", got)
	}
	if got := intakeQuestionnaireLink("m-1", ""); got != "/portal/intake/questionnaire?matter_id=m-1" {
		t.Errorf("with matter only = %q", got)
	}
}

func TestHomeTemplateRendersIntakeFollowUpAlert(t *testing.T) {
	base := clientData{
		Title: "Dashboard",
		Tab:   "home",
		Path:  "/client/home",
		V:     &viewer{Token: "tok-1"},
		Firm:  FirmProfile{Name: "Test Firm"},
		Choice: Choice{
			All: []Matter{{ID: "m-1", Name: "Matter One"}},
		},
		Body: homeBody{},
	}

	var before bytes.Buffer
	if err := pages.ExecuteTemplate(&before, "home", base); err != nil {
		t.Fatalf("render before: %v", err)
	}
	if strings.Contains(before.String(), "data-intake-followups") || strings.Contains(before.String(), "Action needed: staff requested more details") {
		t.Fatalf("before HTML unexpectedly rendered intake banner: %s", before.String())
	}

	afterData := base
	afterData.Body = homeBody{
		IntakeFollowUps: []intakeFollowUp{
			{
				RequestID: "dr-1",
				MatterID:  "m-1",
				SendID:    "send-1",
				FormTitle: "General intake",
				Message:   "ATLAS-307 Please confirm filing county",
				Link:      intakeQuestionnaireLink("m-1", "send-1"),
			},
			{
				RequestID: "dr-2",
				MatterID:  "m-2",
				SendID:    "send-2",
				FormTitle: "Asset schedule",
				Message:   "Please confirm parcel number",
				Link:      intakeQuestionnaireLink("m-2", "send-2"),
			},
		},
	}
	var after bytes.Buffer
	if err := pages.ExecuteTemplate(&after, "home", afterData); err != nil {
		t.Fatalf("render after: %v", err)
	}
	html := after.String()
	for _, want := range []string{
		`data-intake-followups`,
		`Action needed: staff requested more details`,
		`<strong>General intake</strong>: ATLAS-307 Please confirm filing county`,
		`href="/portal/intake/questionnaire?matter_id=m-1&amp;send_id=send-1"`,
		`<strong>Asset schedule</strong>: Please confirm parcel number`,
		`href="/portal/intake/questionnaire?matter_id=m-2&amp;send_id=send-2"`,
		`>Open questionnaire<`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("after HTML missing %q\n%s", want, html)
		}
	}
}
