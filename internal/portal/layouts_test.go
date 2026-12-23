package portal

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every panel a staff layout page declares has a body template, and each page has its
// heading template.
func TestLayoutPagesHaveTemplates(t *testing.T) {
	for _, id := range []string{"inbox", "thread", "matter"} {
		p, ok := layoutPages[id]
		if !ok {
			t.Fatalf("the manifest has no layout page %s", id)
		}
		if pages.Lookup(id+".top") == nil {
			t.Fatalf("no template %s.top", id)
		}
		for _, panel := range p.Panels {
			if pages.Lookup(id+"."+panel.ID) == nil {
				t.Fatalf("no template %s.%s", id, panel.ID)
			}
		}
	}
	if len(layoutPages) != len([]string{"inbox", "thread", "matter"}) {
		t.Fatalf("layout pages: %d", len(layoutPages))
	}
}

// With no core to ask, a staff screen draws its panels in the declared order with no
// setup bar, so the screen still works.
func TestLayoutFallback(t *testing.T) {
	core := httptest.NewServer(http.NotFoundHandler())
	core.Close()
	s := New(Config{Core: core.URL, Token: runtimeToken(t)})
	r := httptest.NewRequest(http.MethodPost, "/staff/threads/x/messages", nil)
	d := staffData{Title: "Messages", V: &viewer{Token: runtimeToken(t)}, Body: map[string]any{"List": listData{}, "Matters": nil, "Filter": ThreadFilter{}}}
	sc, err := s.arrange(s.layoutView(r, "inbox", "/staff/inbox", nil, d.V), d)
	if err != nil {
		t.Fatal(err)
	}
	if sc.Arranged || sc.Bar != "" || len(sc.Side) != 0 || len(sc.Main) != len(layoutPages["inbox"].Panels) {
		t.Fatalf("fallback: %+v", sc)
	}
	for i, p := range layoutPages["inbox"].Panels {
		if sc.Main[i].ID != p.ID || sc.Main[i].Buttons != "" {
			t.Fatalf("panel %d: %s, want %s", i, sc.Main[i].ID, p.ID)
		}
	}
	if !strings.Contains(string(sc.Top), "<h1>Messages</h1>") || !strings.Contains(string(sc.Main[len(sc.Main)-1].Body), "No conversations.") {
		t.Fatalf("drawn: %s %s", sc.Top, sc.Main[len(sc.Main)-1].Body)
	}
}

// runtimeToken is a fake token made for one test run, never a fixed string.
func runtimeToken(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}
