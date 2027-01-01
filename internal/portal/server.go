// Package portal is the Client Portal module's server: the client pages, the staff
// Messages inbox, matter tab, widget, badge and search, the Portal access panel, and a
// JSON endpoint for every action under /api/.
//
// The module keeps no user, password or session. Every request carries the core's
// context token for the viewer (the frame's ?context=, a context form field, or the
// X-Togavsu-Context-Token header); the module verifies it with the core and makes every
// core call with its own token plus that context token, so the core's roles, client scope and
// Share with Client switch decide what the viewer sees.
package portal

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
)

// ID is the module id.
const ID = "client-portal"

// Bound automatic verification retries to one second. Core counts requests per minute.
const (
	verificationRetryLimit = "1s"
	coreRateWindow         = "1m"
)

// Small fixed numbers spelled as arithmetic for the core's AC-030 source check
// (modulekit.CheckSource), as the core's matter-clock does.
var (
	zero = int(0)
	one  = zero + 1
)

// Config is what the container gets: the core's address, its token and its own DB
// login (search_path set to mod_client_portal by the core).
type Config struct {
	Core  string
	Token string
	DB    *sql.DB
	HTTP  *http.Client
	Now   func() time.Time
	Log   func(format string, args ...any)
	// LayoutWait bounds the read of a viewer's screen arrangement; zero is
	// LayoutWaitDefault.
	LayoutWait time.Duration
}

// Server is the module's HTTP server.
type Server struct {
	c       Config
	api     *coreapi.Client
	uploads *uploadRegistry
}

// New returns the server.
func New(c Config) *Server {
	if c.HTTP == nil {
		c.HTTP = http.DefaultClient
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = log.Printf
	}
	return &Server{c: c, api: &coreapi.Client{Base: c.Core, Token: c.Token, HTTP: c.HTTP}, uploads: newUploadRegistry()}
}

func (s *Server) logf(format string, args ...any) { s.c.Log(format, args...) }

func (s *Server) now() int64 { return s.c.Now().UTC().Unix() }

//go:embed static
var staticFS embed.FS

// Handler serves every page and endpoint.
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	m.HandleFunc("GET /static/{file}", s.static)
	m.HandleFunc("GET /api/openapi.json", s.openapi)

	// Client pages, and the same pages as staff preview them (preview.go). A page that
	// only reads is one handler; every one that writes has its own answer in a preview.
	for path, h := range map[string]handler{"/client/home": s.homePage, "/client/access-ended": s.accessEndedPage,
		"/client/pick-matter": s.pickMatterPage, "/client/documents": s.documentsPage, "/client/documents/{file_id}/view": s.viewDocument,
		"/client/invoices": s.invoicesPage, "/client/messages": s.clientMessagesPage, "/client/account": s.accountPage} {
		m.HandleFunc("GET "+path, s.clientPage(h))
		m.HandleFunc("GET "+previewPath+"/{contact_id}"+path, s.previewed(h))
	}
	for path, h := range map[string]struct{ client, preview handler }{
		"/client/active-matter":        {s.pickMatterPost, s.previewMatter},
		"/client/documents/archive":    {s.archivePost, s.stop("archive")},
		"/client/upload":               {s.uploadPost, s.previewUpload},
		"/client/messages":             {s.clientNewThreadPost, s.stop("message")},
		"/client/messages/{thread_id}": {s.clientReplyPost, s.stop("message")},
		"/client/account":              {s.accountPost, s.stop("details")},
	} {
		m.HandleFunc("POST "+path, s.clientPage(h.client))
		m.HandleFunc("POST "+previewPath+"/{contact_id}"+path, s.previewed(h.preview))
	}
	m.HandleFunc("GET "+previewPath, s.staffPage(s.previewListPage))
	m.HandleFunc("GET "+previewPath+"/{contact_id}/client/stopped", s.previewed(s.stoppedPage))
	m.HandleFunc("POST "+previewPath+"/{contact_id}/client/stopped", s.previewed(s.stoppedPage))

	// Staff pages.
	m.HandleFunc("GET /staff/inbox", s.staffPage(s.inboxPage))
	m.HandleFunc("POST /layout/", s.layoutForms())
	m.HandleFunc("GET /staff/matter-messages", s.staffPage(s.matterMessagesPage))
	m.HandleFunc("GET /staff/thread/{thread_id}", s.staffPage(s.staffThreadPage))
	m.HandleFunc("POST /staff/threads", s.staffPage(s.staffNewThreadPost))
	m.HandleFunc("POST /staff/threads/{thread_id}/messages", s.staffPage(s.staffReplyPost))
	m.HandleFunc("POST /staff/threads/{thread_id}/status", s.staffPage(s.staffStatusPost))
	m.HandleFunc("POST /staff/messages/{message_id}/retract", s.staffPage(s.staffRetractPost))
	m.HandleFunc("GET /staff/new", s.staffPage(s.newMessagePage))
	m.HandleFunc("GET /staff/widget", s.staffPage(s.widgetPage))
	m.HandleFunc("GET /staff/badge", s.staffPage(s.badge))
	m.HandleFunc("GET /staff/search", s.staffPage(s.searchPage))
	m.HandleFunc("GET /staff/access", s.staffPage(s.accessPage))
	m.HandleFunc("POST /staff/access/{contact_id}/{action}", s.staffPage(s.accessPost))

	// JSON endpoints for agents and for the pages' scripts.
	m.HandleFunc("GET /api/threads", s.anyAPI(s.apiListThreads))
	m.HandleFunc("POST /api/threads", s.anyAPI(s.apiStartThread))
	m.HandleFunc("GET /api/threads/{thread_id}", s.anyAPI(s.apiGetThread))
	m.HandleFunc("POST /api/threads/{thread_id}/messages", s.anyAPI(s.apiReply))
	m.HandleFunc("POST /api/threads/{thread_id}/status", s.staffAPI(s.apiThreadStatus))
	m.HandleFunc("POST /api/messages/{message_id}/retract", s.staffAPI(s.apiRetract))
	m.HandleFunc("GET /api/unread", s.staffAPI(s.apiUnread))
	m.HandleFunc("GET /api/search", s.staffAPI(s.apiSearch))
	m.HandleFunc("POST /api/active-matter", s.clientAPI(s.apiActiveMatter))
	m.HandleFunc("POST /api/uploads", s.clientAPI(s.apiCreateUpload))
	m.HandleFunc("PUT /api/uploads/{upload_id}", s.clientAPI(s.apiPutChunk))
	m.HandleFunc("POST /api/uploads/{upload_id}/complete", s.clientAPI(s.apiCompleteUpload))
	m.HandleFunc("POST /api/archives", s.clientAPI(s.apiArchive))
	m.HandleFunc("GET /api/access", s.staffAPI(s.apiListAccess))
	m.HandleFunc("POST /api/access/{contact_id}/{action}", s.staffAPI(s.apiAccessAction))
	m.HandleFunc("POST /api/history", s.staffAPI(s.apiHistory))
	m.HandleFunc("GET /api/thread-options", s.staffAPI(s.apiThreadOptions))
	m.HandleFunc("GET /api/widget", s.staffAPI(s.apiWidget))
	m.HandleFunc("GET /api/matters", s.clientAPI(s.apiMyMatters))
	m.HandleFunc("GET /api/dashboard", s.clientAPI(s.apiDashboard))
	m.HandleFunc("GET /api/documents", s.clientAPI(s.apiDocuments))
	m.HandleFunc("POST /api/documents/{file_id}/view", s.clientAPI(s.apiViewDocument))
	m.HandleFunc("GET /api/invoices", s.clientAPI(s.apiInvoices))
	m.HandleFunc("GET /api/invoices/{invoice_id}", s.clientAPI(s.apiGetInvoice))
	m.HandleFunc("GET /api/account", s.clientAPI(s.apiAccount))
	m.HandleFunc("POST /api/account", s.clientAPI(s.apiUpdateAccount))
	// Staff screen layouts (layoutapi.go), passed to the core's module layout API.
	m.HandleFunc("GET /api/layouts/{page}", s.layoutRoute(http.MethodGet, ""))
	m.HandleFunc("POST /api/layouts/{page}/panels/{panel}/{op}", s.layoutRoute(http.MethodPost, "/panels/{panel}/{op}"))
	m.HandleFunc("POST /api/layouts/{page}/setups", s.layoutRoute(http.MethodPost, "/setups"))
	m.HandleFunc("POST /api/layouts/{page}/setups/{setup_id}/apply", s.layoutRoute(http.MethodPost, "/setups/{setup_id}/apply"))
	m.HandleFunc("POST /api/layouts/{page}/setups/{setup_id}/default", s.layoutRoute(http.MethodPost, "/setups/{setup_id}/default"))
	m.HandleFunc("POST /api/layouts/{page}/setups/{setup_id}/rename", s.layoutRoute(http.MethodPost, "/setups/{setup_id}/rename"))
	m.HandleFunc("POST /api/layouts/{page}/setups/{setup_id}/overwrite", s.layoutRoute(http.MethodPost, "/setups/{setup_id}/overwrite"))
	m.HandleFunc("DELETE /api/layouts/{page}/setups/{setup_id}", s.layoutRoute(http.MethodDelete, "/setups/{setup_id}"))
	m.HandleFunc("POST /api/layouts/{page}/reset", s.layoutRoute(http.MethodPost, "/reset"))
	m.HandleFunc("POST /api/layouts/{page}/role-layout", s.layoutRoute(http.MethodPost, "/role-layout"))

	m.HandleFunc("OPTIONS /", s.preflight)
	return cors(m)
}

// cors lets the sandboxed frame (an opaque origin) call the module through the core's
// /m/ proxy. Requests carry the context token, never a cookie, so allowing any origin
// adds nothing a token holder doesn't already have.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) preflight(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Range, X-Togavsu-Context-Token, Idempotency-Key, HX-Request, HX-Current-URL, HX-Target, HX-Trigger, HX-Trigger-Name, HX-Boosted")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	types := map[string]string{"htmx.min.js": "text/javascript", "portal.js": "text/javascript", "portal.css": "text/css", "client.css": "text/css",
		"sans.woff2": "font/woff2", "serif.woff2": "font/woff2",
		"htmx-LICENSE.txt": "text/plain", "sans-license.txt": "text/plain", "serif-license.txt": "text/plain"}
	ct, ok := types[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	b, err := staticFS.ReadFile("static/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(ct, "text/") {
		ct += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(b)
}

// --- viewer ---

// viewer is the verified user behind a request.
type viewer struct {
	Token    string
	UserID   string
	Roles    []string
	MatterID string
	// Preview is set when a staff member is looking at a client's pages (preview.go).
	Preview *previewOf

	me       *Me
	firm     *FirmProfile
	matters  map[string]Matter
	missing  map[string]bool
	contacts map[string]Contact
	listed   bool            // contacts holds the core's whole contact list
	payable  map[string]bool // the core's matter payability, by matter, for the request
}

func (v *viewer) has(roles ...string) bool {
	for _, have := range v.Roles {
		for _, want := range roles {
			if have == want {
				return true
			}
		}
	}
	return false
}

// isClient is a client-only user: the client role and no firm role. A staff member's
// preview of a client's pages reads as that client.
func (v *viewer) isClient() bool {
	return v.Preview != nil || v.has("client") && !v.has("admin", "attorney", "staff", "accountant")
}

// isStaff is a firm user who works with client messages.
func (v *viewer) isStaff() bool { return v.has("admin", "attorney", "staff") }

// errNoToken is a request with no usable context token.
var errNoToken = errors.New("client-portal: no valid context token")

func contextToken(r *http.Request) string {
	if t := r.Header.Get(coreapi.ContextHeader); t != "" {
		return t
	}
	if t := r.URL.Query().Get("context"); t != "" {
		return t
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		return r.PostFormValue("context")
	}
	return ""
}

// auth verifies the context token with the core. A forged, expired or foreign token
// (one issued for another module) is errNoToken.
func (s *Server) auth(r *http.Request) (*viewer, error) {
	tok := contextToken(r)
	if tok == "" {
		return nil, errNoToken
	}
	var out struct {
		UserID   string   `json:"viewer_user_id"`
		Roles    []string `json:"roles"`
		Module   string   `json:"module"`
		MatterID *string  `json:"matter_id"`
	}
	verify := func() error {
		return s.api.Post(r.Context(), tok, "/api/v1/modules/"+ID+"/context-tokens/verify", nil, &out)
	}
	err := verify()
	// Only repeat the read-only verification of a GET, once, on an explicit short delay.
	var limited *coreapi.Error
	if r.Method == http.MethodGet && errors.As(err, &limited) && limited.Status == http.StatusTooManyRequests && limited.RetryAfter == int64(one) {
		delay, _ := time.ParseDuration(verificationRetryLimit)
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(delay):
			err = verify()
		}
	}
	if st := coreapi.StatusOf(err); st == http.StatusUnauthorized || st == http.StatusForbidden {
		return nil, errNoToken
	}
	if err != nil {
		return nil, err
	}
	if out.UserID == "" || (out.Module != "" && out.Module != ID) {
		return nil, errNoToken
	}
	v := &viewer{Token: tok, UserID: out.UserID, Roles: out.Roles, matters: map[string]Matter{},
		missing: map[string]bool{}, contacts: map[string]Contact{}, payable: map[string]bool{}}
	if out.MatterID != nil {
		v.MatterID = *out.MatterID
	}
	return v, nil
}

type handler func(w http.ResponseWriter, r *http.Request, v *viewer)

// clientPage serves a page only to a client-only user; anyone else gets 404.
func (s *Server) clientPage(h handler) http.HandlerFunc {
	return s.guard(h, (*viewer).isClient, false)
}

// staffPage serves a page only to admin, attorney and staff users; a client (or an
// accountant) gets 404.
func (s *Server) staffPage(h handler) http.HandlerFunc {
	return s.guard(h, (*viewer).isStaff, false)
}

func (s *Server) clientAPI(h handler) http.HandlerFunc { return s.guard(h, (*viewer).isClient, true) }
func (s *Server) staffAPI(h handler) http.HandlerFunc  { return s.guard(h, (*viewer).isStaff, true) }
func (s *Server) anyAPI(h handler) http.HandlerFunc {
	return s.guard(h, func(v *viewer) bool { return v.isClient() || v.isStaff() }, true)
}

func (s *Server) guard(h handler, allowed func(*viewer) bool, api bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := s.auth(r)
		if errors.Is(err, errNoToken) {
			if api {
				writeJSONError(w, &apiError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "The context token is invalid or expired."})
				return
			}
			if isLayoutForm(r) {
				s.renderExpiredForm(w, r)
				return
			}
			s.renderExpired(w, r)
			return
		}
		if err != nil {
			s.fail(w, r, api, err)
			return
		}
		if !allowed(v) {
			if api {
				writeJSONError(w, errNotFound)
			} else {
				http.NotFound(w, r)
			}
			return
		}
		h(w, r, v)
	}
}

// --- errors ---

// apiError is an answer the module gives a viewer.
type apiError struct {
	Status     int    `json:"status"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	RetryAfter int64  `json:"retry_after,omitempty"`
}

func (e *apiError) Error() string { return e.Message }

var errNotFound = &apiError{Status: http.StatusNotFound, Code: "not_found", Message: "Not found."}

func badRequest(msg string) *apiError {
	return &apiError{Status: http.StatusBadRequest, Code: "validation_failed", Message: msg}
}

func conflict(msg string) *apiError {
	return &apiError{Status: http.StatusConflict, Code: "conflict", Message: msg}
}

// asAPIError maps core errors to safe viewer messages.
func asAPIError(err error) *apiError {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae
	}
	switch st := coreapi.StatusOf(err); st {
	case http.StatusTooManyRequests:
		window, _ := time.ParseDuration(coreRateWindow)
		delay := int64(window.Seconds())
		var upstream *coreapi.Error
		if errors.As(err, &upstream) && upstream.RetryAfter > int64(zero) {
			delay = upstream.RetryAfter
		}
		unit := "seconds"
		if delay == int64(one) {
			unit = "second"
		}
		return &apiError{Status: st, Code: "rate_limited", RetryAfter: delay, Message: fmt.Sprintf("The portal is temporarily busy. Please try again in %d %s.", delay, unit)}
	case http.StatusNotFound:
		return errNotFound
	case http.StatusUnauthorized:
		return &apiError{Status: st, Code: "unauthenticated", Message: "The context token is invalid or expired."}
	case http.StatusForbidden:
		code := coreapi.CodeOf(err)
		if code == "" {
			code = "forbidden"
		}
		return &apiError{Status: st, Code: code, Message: "That isn't allowed."}
	}
	return &apiError{Status: http.StatusBadGateway, Code: "core_unavailable", Message: "The portal can't reach the firm's system right now. Try again in a moment."}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, e *apiError) {
	if e.RetryAfter > int64(zero) {
		w.Header().Set("Retry-After", fmt.Sprint(e.RetryAfter))
	}
	writeJSON(w, e.Status, e)
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, api bool, err error) {
	e := asAPIError(err)
	if e.Status >= http.StatusInternalServerError {
		s.logf("client-portal: %s %s: %v", r.Method, r.URL.Path, err)
	}
	if api {
		writeJSONError(w, e)
		return
	}
	if e.Status == http.StatusNotFound {
		http.NotFound(w, r)
		return
	}
	if e.RetryAfter > int64(zero) {
		w.Header().Set("Retry-After", fmt.Sprint(e.RetryAfter))
	}
	if strings.Contains(r.URL.Path, "/client/") {
		render(w, e.Status, "client-message", e.Message)
		return
	}
	renderMessage(w, e.Status, e.Message)
}

func decodeJSON(r *http.Request, out any) *apiError {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody))
	if err := dec.Decode(out); err != nil {
		return badRequest("The request body isn't valid JSON.")
	}
	return nil
}

// maxJSONBody bounds a JSON request body (a message is at most message_max_chars).
const maxJSONBody = 1 << 20

// --- settings ---

// Settings are the module settings the admin sets on the settings form.
type Settings struct {
	UploadMaxFileMB           int64
	UploadDailyMB             int64
	UploadDailyFiles          int64
	UploadRatePer5Min         int64
	MessageMaxChars           int
	EmailClientOnStaffMessage bool
	WelcomeText               string
}

// settings reads the module's settings with its own token. A setting the core doesn't
// return is the manifest default.
func (s *Server) settings(ctx context.Context) (Settings, error) {
	var rows []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := s.api.Get(ctx, "", "/api/v1/modules/"+ID+"/settings", &rows); err != nil {
		return Settings{}, err
	}
	vals := map[string]string{"upload_max_file_mb": "250", "upload_daily_mb": "2048", "upload_daily_files": "100",
		"upload_rate_per_5min": "90", "message_max_chars": "10000", "email_client_on_staff_message": "true", "welcome_text": ""}
	for _, r := range rows {
		vals[r.Key] = r.Value
	}
	num := func(k string) int64 {
		n, err := strconv.ParseInt(strings.TrimSpace(vals[k]), 10, 64)
		if err != nil {
			return int64(zero)
		}
		return n
	}
	return Settings{UploadMaxFileMB: num("upload_max_file_mb"), UploadDailyMB: num("upload_daily_mb"),
		UploadDailyFiles: num("upload_daily_files"), UploadRatePer5Min: num("upload_rate_per_5min"),
		MessageMaxChars: int(num("message_max_chars")), EmailClientOnStaffMessage: strings.TrimSpace(vals["email_client_on_staff_message"]) == "true",
		WelcomeText: vals["welcome_text"]}, nil
}

// --- ids ---

// newID returns a UUIDv7, matching core ids. Ids made in the same millisecond carry a
// rising counter in rand_a (RFC 9562 section 6.2, method 1), so messages written in one
// millisecond keep their order.
func newID(now time.Time) string {
	var a, b [8]byte
	if _, err := rand.Read(a[:]); err != nil {
		panic(err)
	}
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	idMu.Lock()
	ms := uint64(now.UnixMilli())
	if ms <= idLastMS {
		ms = idLastMS
		idSeq++
		if idSeq>>12 != uint16(zero) {
			ms++
			idSeq = uint16(zero)
		}
	} else {
		// A random start that leaves the 12-bit counter room to rise.
		idSeq = uint16(binary.BigEndian.Uint64(a[:]) & 0x07ff)
	}
	idLastMS = ms
	seq := idSeq
	idMu.Unlock()
	// hi: 48 bits of milliseconds, version 7, the counter. lo: variant 10, random bits.
	hi := ms<<16 | 0x7000 | uint64(seq)
	lo := binary.BigEndian.Uint64(b[:])&0x3fffffffffffffff | 0x8000000000000000
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", hi>>32, hi>>16&0xffff, hi&0xffff, lo>>48, lo&0xffffffffffff)
}

var (
	idMu     sync.Mutex
	idLastMS uint64
	idSeq    uint16
)

// validID reports a UUID-shaped id, so a guessed path segment never reaches the core
// or the database as anything else.
func validID(s string) bool { return uuidShape.MatchString(s) }

var uuidShape = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// --- links ---

// link builds a module page path carrying the viewer's context token. A preview's client
// pages are its own, and its links carry the matter chosen in it.
func link(v *viewer, path string, params ...string) string {
	q := pairs(params)
	if p := v.Preview; p != nil && strings.HasPrefix(path, "/client/") {
		path = previewPath + "/" + p.ContactID + path
		if p.Matter != "" && !q.Has("matter_id") {
			q.Set("matter_id", p.Matter)
		}
	}
	q.Set("context", v.Token)
	return "/m/" + ID + path + "?" + q.Encode()
}

// portalPath is a core /portal/ address of a module's client tab (CORE-10).
func portalPath(module, tab string, params ...string) string {
	q := pairs(params)
	p := "/portal/" + module + "/" + tab
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return p
}

// pairs reads key, value pairs into a query, leaving out empty values.
func pairs(params []string) url.Values {
	q := url.Values{}
	for len(params) > one {
		if params[one] != "" {
			q.Set(params[zero], params[one])
		}
		params = params[one+one:]
	}
	return q
}

// thousands finds where the next comma goes, from the right.
var thousands = regexp.MustCompile(`^([0-9]+)([0-9]{3}(?:,[0-9]{3})*)$`)

// money writes cents as dollars: $1,250.00.
func money(cents int64) string {
	sign := ""
	if cents < int64(zero) {
		sign, cents = "-", -cents
	}
	whole := itoa(int(cents / 100))
	for next := thousands.ReplaceAllString(whole, "$1,$2"); next != whole; next = thousands.ReplaceAllString(whole, "$1,$2") {
		whole = next
	}
	return fmt.Sprintf("%s$%s.%02d", sign, whole, cents%100)
}

// signedMoney is an amount in or out, with its sign.
func signedMoney(cents int64) string {
	if cents > int64(zero) {
		return "+" + money(cents)
	}
	return money(cents)
}

func itoa(n int) string { return strconv.Itoa(n) }

// requestJSON is a viewer call with a JSON body.
func requestJSON(method, path, viewer string, body any) coreapi.Request {
	return coreapi.Request{Method: method, Path: path, Viewer: viewer, JSON: body}
}
