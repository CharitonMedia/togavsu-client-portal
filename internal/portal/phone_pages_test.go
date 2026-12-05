package portal_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/CharitonMedia/togavsu-client-portal/internal/fakecore"
)

// PORTAL_PHONE_FIXTURES writes these handler responses for the real-browser check:
// node testdata/phone.cjs <fixtures.json> <chrome-headless-shell>
// The normal suite checks the same pages without requiring a browser installation.
func TestClientPhonePages(t *testing.T) {
	e := newEnv(t)
	e.setActive(e.casey, e.m1.ID)
	fixtures := map[string]string{}
	for _, content := range []string{"ordinary", "long"} {
		if content == "long" {
			long := strings.Repeat("LongUnbrokenName", 20)
			e.fc.Lock(func() {
				e.m1.Name = long
				e.f1Shared.Name = long + ".pdf"
				e.i1.Number = long
				e.cCasey.Name = long
				e.casey.Name = long
				e.fc.Appointments = append(e.fc.Appointments, fakecore.Appointment{Title: long, Kind: "client_meeting", Start: "2026-11-09T16:00:00Z", Location: long, MatterID: e.m1.ID})
			})
			e.startThread(e.sam, e.m1.ID, e.cCasey.ID, long[:200], long, e.f1Shared.ID)
		}
		for _, page := range []string{"home", "documents", "invoices", "messages", "account", "pick-matter"} {
			r := e.get("/client/"+page, e.tok(e.casey))
			want(t, r, http.StatusOK)
			has(t, r.Body, `<meta name="viewport" content="width=device-width, initial-scale=1">`)
			sandboxHTML(t, r.Body)
			fixtures[content+"-"+page] = r.Body
		}
	}
	for _, file := range []string{"portal.css", "portal.js", "htmx.min.js"} {
		r := e.get("/static/"+file, "")
		want(t, r, http.StatusOK)
		fixtures[file] = r.Body
	}
	if path := os.Getenv("PORTAL_PHONE_FIXTURES"); path != "" {
		b, err := json.Marshal(fixtures)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
