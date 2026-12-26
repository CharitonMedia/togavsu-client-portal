package portal_test

import (
	"testing"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// E04 · Connect portal follow-up actions to intake revisions. The intake stand-in
// (internal/acceptance/testdata/intake) mirrors the tab the real intake module
// publishes (package/togavsu-module.yaml in CharitonMedia/togavsu-intake): client
// tab "questionnaire", titled "Your questionnaire", at /client/questionnaire,
// taking matter_id, and kept in the portal navigation by default. The portal's
// handoff contract is exactly that tab and the core's /portal/intake/questionnaire
// deep link, so this test keeps the stand-in honest. It needs no database, so it
// runs everywhere the acceptance suite itself does not (that package's coretest
// imports are unix-only and its suite needs Postgres).

func TestIntakeFixtureContract(t *testing.T) {
	files, err := modulekit.ReadDir("../acceptance/testdata/intake")
	if err != nil {
		t.Fatal(err)
	}
	// The package passes the same checks CI runs on the shipping package.
	if refs := modulekit.CheckAll(files); len(refs) > 0 {
		for _, r := range refs {
			t.Errorf("%s %s: %s", r.Code, r.File, r.Message)
		}
		t.FailNow()
	}
	pkg, _, err := modulekit.Check(files)
	if err != nil {
		t.Fatal(err)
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
	withMatter := false
	for _, p := range tab.Params {
		if p == "matter_id" {
			withMatter = true
		}
	}
	if !withMatter {
		t.Errorf("the questionnaire tab takes %v, want matter_id", tab.Params)
	}
}
