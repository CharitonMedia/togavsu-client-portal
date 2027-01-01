package portal

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"
	"sort"
	"strings"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// Pages are server-rendered HTML with HTMX, phone width first. Every link and form in
// a page carries the viewer's context token (hx-vals on the body for HTMX requests,
// ?context= on links). The page script (static/portal.js) refreshes an expired token
// from the parent frame (togavsu:context.refresh, CORE-09) and retries once.

var funcs = template.FuncMap{
	"money": money,
	"link":  link,
	"vals": func(token string) string {
		b, _ := json.Marshal(map[string]string{"context": token})
		return string(b)
	},
	"css":     func(s string) template.CSS { return template.CSS(s) },
	"deposit": func(v *viewer, matter, ask string) string { return outside(v, depositLink(matter, ask), "pay") },
	"sign":    func(v *viewer, request string) string { return outside(v, signLink(request), "sign") },
	"portal": func(v *viewer, module, tab string) string {
		what := map[string]string{Intake: "questionnaire", "discovery": "discovery"}[module]
		return outside(v, portalPath(module, tab), what)
	},
	"outside":  outside,
	"download": downloadPath,
	// top opens a link over the whole portal. A preview stays inside its frame.
	"top": func(v *viewer) template.HTMLAttr {
		if v.Preview != nil {
			return ""
		}
		return ` target="_top"`
	},
	"previewList": func(v *viewer) string {
		staff := *v
		staff.Preview = nil
		return link(&staff, previewPath)
	},
	"card":        cardFor,
	"first":       firstName,
	"icon":        icon,
	"initials":    initials,
	"phone":       phoneText,
	"signed":      signedWords,
	"signedMoney": signedMoney,
	// clientLook is true for the client's pages, which have their own stylesheet.
	"clientLook": func(data any) bool { _, ok := data.(clientData); return ok },
	// Staff layout pages (layouts.go) link the core's stylesheet for the layout controls.
	"coreStyles":     usesCoreStyles,
	"coreStylesheet": func() string { return modulekit.CoreStylesheet },
}

const layouts = `
{{define "head"}}<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
{{if coreStyles .}}<link rel="stylesheet" href="{{coreStylesheet}}">{{end}}
<link rel="stylesheet" href="/m/client-portal/static/{{if clientLook .}}client{{else}}portal{{end}}.css">
<script src="/m/client-portal/static/htmx.min.js"></script>
<script src="/m/client-portal/static/portal.js"></script>
</head>{{end}}

{{define "staff-top"}}{{template "head" .}}
<body class="staff" data-context="{{.V.Token}}" hx-vals="{{vals .V.Token}}">
<main id="main">
{{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
{{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
{{end}}

{{define "bottom"}}</main></body></html>{{end}}

{{define "message"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Client Portal</title>
<link rel="stylesheet" href="/m/client-portal/static/portal.css"></head><body><main><p class="error" role="alert">{{.}}</p></main></body></html>{{end}}

{{define "expired"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Client Portal</title>
<link rel="stylesheet" href="/m/client-portal/static/portal.css">
<script src="/m/client-portal/static/portal.js"></script></head>
<body data-expired="1"><main><p id="expired-note">Refreshing your session...</p>
<p id="expired-signin" hidden>Your session ended. <a href="/login" target="_top">Sign in again</a>.</p></main></body></html>{{end}}

{{define "expired-form"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Client Portal</title>
<link rel="stylesheet" href="/m/client-portal/static/portal.css">
<script src="/m/client-portal/static/portal.js"></script></head>
<body data-expired="1"{{if .Retried}} data-signin="1"{{end}}><main><p id="expired-note">Refreshing your session...</p>
<p id="expired-signin" hidden>Your session ended. <a href="/login" target="_top">Sign in again</a>.</p>
{{if not .Retried}}<form id="expired-resubmit" method="post" action="{{.Action}}">{{range .Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="hidden" name="{{.RetriedField}}" value="1"></form>{{end}}
</main></body></html>{{end}}
`

var pages = template.Must(template.New("pages").Funcs(funcs).Parse(layouts + clientTemplates + staffTemplates + previewTemplates))

// render writes a page with the module's response headers.
func render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := pages.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, "the page could not be drawn", http.StatusInternalServerError)
		return
	}
	pageHeaders(w)
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func pageHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'self'; base-uri 'none'")
}

func renderMessage(w http.ResponseWriter, status int, msg string) {
	render(w, status, "message", msg)
}

// renderExpired answers a page request whose context token is missing, forged,
// expired or issued for another module: 401 with the script that asks the parent frame
// for a fresh token and reloads once.
func (s *Server) renderExpired(w http.ResponseWriter, _ *http.Request) {
	render(w, http.StatusUnauthorized, "expired", nil)
}

// retriedField marks a layout form sent again after its token expired, so a second
// refusal asks the person to sign in again instead of trying forever.
const retriedField = "_retried"

// isLayoutForm is a plain post of one of the setup bar's or Customize buttons' forms.
func isLayoutForm(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/layout/") &&
		strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
}

type formField struct{ Name, Value string }

// renderExpiredForm answers a layout form whose context token expired. Reloading the
// form's address would lose the change (the address takes only posts), so the page
// holds the form's fields: the page script asks the parent frame for a fresh token and
// sends the same form again once, with that token. A second refusal asks the person
// to sign in again.
func (s *Server) renderExpiredForm(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	d := struct {
		Action, RetriedField string
		Retried              bool
		Fields               []formField
	}{Action: "/m/" + ID + r.URL.Path, RetriedField: retriedField, Retried: r.PostForm.Get(retriedField) != ""}
	keys := make([]string, zero, len(r.PostForm))
	for k := range r.PostForm {
		if k != modulekit.ContextParam && k != retriedField {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, v := range r.PostForm[k] {
			d.Fields = append(d.Fields, formField{Name: k, Value: v})
		}
	}
	render(w, http.StatusUnauthorized, "expired-form", d)
}
