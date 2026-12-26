package portal_test

import (
	"testing"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// E04 · Connect portal follow-up actions to intake revisions. The intake stand-in
// (internal/acceptance/testdata/intake) pins the public contract between intake
// (E03) and client-portal (E04):
//   - client tab "questionnaire", titled "Your questionnaire", at /client/questionnaire,
//     taking [matter_id, send_id], and shown in portal navigation by default;
//   - published view "detail_requests" (record: matter, key: matter_id) exposing
//     pending staff detail requests so the client Dashboard renders the follow-up
//     alert without duplicating request storage in the portal.
//
// This contract test needs no database, so it runs everywhere the Postgres-backed
// acceptance suite does not.
func TestIntakeFixtureContract(t *testing.T) {
	files, err := modulekit.ReadDir("../acceptance/testdata/intake")
	if err != nil {
		t.Fatal(err)
	}
	if refs := modulekit.CheckAll(files); len(refs) > 0 {
		for _, r := range refs {
			t.Errorf("%s %s: %s", r.Code, r.File, r.Message)
		}
		t.FailNow()
	}
	pkg, ms, err := modulekit.Check(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 {
		t.Fatalf("fixture migrations = %d, want 1", len(ms))
	}
	if pkg.Manifest.ID != "intake" {
		t.Errorf("fixture module id %q, want intake", pkg.Manifest.ID)
	}
	tab, ok := pkg.Manifest.Tab("questionnaire")
	if !ok {
		t.Fatal("the fixture declares no questionnaire tab")
	}
	if tab.Placement != "client" {
		t.Errorf("the questionnaire tab placement is %q, want client", tab.Placement)
	}
	if tab.Path != "/client/questionnaire" {
		t.Errorf("the questionnaire tab path is %q", tab.Path)
	}
	if tab.Title != "Your questionnaire" {
		t.Errorf("the questionnaire tab title is %q", tab.Title)
	}
	if !tab.TabNav() {
		t.Error("the questionnaire tab is kept out of the portal navigation")
	}
	params := map[string]bool{}
	for _, p := range tab.Params {
		params[p] = true
	}
	for _, want := range []string{"matter_id", "send_id"} {
		if !params[want] {
			t.Errorf("the questionnaire tab params = %v, want %q", tab.Params, want)
		}
	}

	var foundView bool
	for _, v := range pkg.Manifest.Data.Views {
		if v.Name != "detail_requests" {
			continue
		}
		foundView = true
		if v.Record != "matter" || v.Key != "matter_id" {
			t.Errorf("detail_requests view record=%q key=%q, want matter/matter_id", v.Record, v.Key)
		}
		cols := map[string]bool{}
		for _, c := range v.Columns {
			cols[c.Name] = true
		}
		for _, want := range []string{"request_id", "send_id", "contact_id", "form_title", "message", "status", "requested_at"} {
			if !cols[want] {
				t.Errorf("detail_requests view missing column %q", want)
			}
		}
	}
	if !foundView {
		t.Fatal("the fixture declares no detail_requests view")
	}
}
