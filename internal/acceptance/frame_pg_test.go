package acceptance_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The core's sandbox uses a context credential without the parent session cookies.
// A cookie-authenticated /m/ write instead needs the module-bound frame CSRF token;
// the ordinary login CSRF token must never authorize that write.
func TestModuleFrameCredentials(t *testing.T) {
	e := newEnv(t)
	tok := e.tok(casey)
	path := "/m/" + ID + "/api/active-matter?context=" + url.QueryEscape(tok)
	body := map[string]string{"matter_id": e.m1}
	client := e.c.As(casey)
	for _, csrf := range []string{"", client.CSRF} {
		r := client.Do("POST", path, body, "X-CSRF-Token", csrf)
		if r.Code != http.StatusForbidden || !strings.Contains(r.Body, "csrf_required") {
			t.Fatalf("cookie frame write: %d %s", r.Code, r.Body)
		}
	}
	frame := e.c.NewClient()
	if r := frame.Do("POST", "/m/"+ID+"/api/active-matter", body); r.Code != http.StatusUnauthorized {
		t.Fatalf("frame without context: %d %s", r.Code, r.Body)
	}
	if r := frame.Do("POST", path, map[string]string{"matter_id": e.m2}); r.Code != http.StatusNotFound {
		t.Fatalf("frame selected another client's matter: %d %s", r.Code, r.Body)
	}
	if r := frame.Do("POST", path, body); r.Code != http.StatusOK {
		t.Fatalf("sandbox frame write: %d %s", r.Code, r.Body)
	}
	r := frame.Do("GET", "/m/"+ID+"/client/documents?context="+url.QueryEscape(tok), nil)
	if r.Code != http.StatusOK || !strings.Contains(r.Body, `data-matter="`+e.m1+`"`) || !strings.Contains(r.Body, "Engagement letter.pdf") {
		t.Fatalf("frame did not persist its matter choice: %d %s", r.Code, r.Body)
	}
}
