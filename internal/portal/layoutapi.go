package portal

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// Agent endpoints for staff screen layouts. Every Customize and setup action on a staff
// Messages screen is also a JSON call under /m/client-portal/api/layouts/{page}, for
// firm users only, like the staff pages. The module passes the call to the core's
// module layout API as the viewer the context token names and answers the core's JSON
// as is: the arrangement after the change, or {"acknowledged": true} when the core
// sends no panels. Only the pages under layout_pages in the manifest are accepted.

// layoutRoute is a layout agent endpoint: firm users only, and the module's "not
// available" answer when it has no core address or token to pass the call on with.
func (s *Server) layoutRoute(method, sub string) http.HandlerFunc {
	h := s.staffAPI(s.layoutAPI(method, sub))
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(s.c.Core) == "" || strings.TrimSpace(s.c.Token) == "" {
			writeJSONError(w, errLayoutsUnavailable)
			return
		}
		h(w, r)
	}
}

// layoutAPI passes one layout call for a declared page to the core. sub is the core
// path after the page, with each {name} filled from the request's path.
func (s *Server) layoutAPI(method, sub string) handler {
	return func(w http.ResponseWriter, r *http.Request, v *viewer) {
		page := r.PathValue("page")
		if _, ok := layoutPages[page]; !ok {
			writeJSONError(w, errNotFound)
			return
		}
		if r.PathValue("setup_id") == layoutStandardAlias {
			r.SetPathValue("setup_id", string(modulekit.LayoutStandard))
		}
		path := "/api/v1/modules/" + ID + "/layout-pages/" + url.PathEscape(page) + fillPath(sub, r)
		rq := coreapi.Request{Method: method, Path: path, Viewer: v.Token}
		if method != http.MethodGet && method != http.MethodDelete {
			body, e := layoutBody(r)
			if e != nil {
				writeJSONError(w, e)
				return
			}
			rq.Body = bytes.NewReader(body)
			rq.Headers = map[string]string{"Content-Type": "application/json"}
		}
		if key := r.Header.Get("Idempotency-Key"); key != "" {
			if rq.Headers == nil {
				rq.Headers = map[string]string{}
			}
			rq.Headers["Idempotency-Key"] = key
		}
		resp, err := s.api.Raw(r.Context(), rq)
		if err != nil {
			s.layoutFail(w, r, err)
			return
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBody))
		if err != nil {
			s.layoutFail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	}
}

// layoutStandardAlias is the setup id agents may send for the screen's standard
// layout. The core names it modulekit.LayoutStandard (all zeros), the id reset_options
// lists it under; the module passes either on as that id.
const layoutStandardAlias = "standard"

// fillPath fills each {name} in sub from r's path values.
func fillPath(sub string, r *http.Request) string {
	segs := strings.Split(sub, "/")
	for i, seg := range segs {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			segs[i] = url.PathEscape(r.PathValue(strings.Trim(seg, "{}")))
		}
	}
	return strings.Join(segs, "/")
}

// layoutBody is the call's JSON object, or {} when the agent sent no body or null.
func layoutBody(r *http.Request) ([]byte, *apiError) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBody))
	if err != nil {
		return nil, badRequest("The request body can't be read.")
	}
	if len(bytes.TrimSpace(raw)) == zero {
		return []byte("{}"), nil
	}
	var in map[string]any
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, badRequest("The request body isn't a JSON object.")
	}
	if in == nil {
		return []byte("{}"), nil
	}
	if id, ok := in["setup_id"].(string); ok && id == layoutStandardAlias {
		in["setup_id"] = string(modulekit.LayoutStandard)
	}
	out, err := json.Marshal(in)
	if err != nil {
		return nil, badRequest("The request body isn't a JSON object.")
	}
	return out, nil
}

// errLayoutsUnavailable answers a layout call when the module has no core address or
// token to pass it on with.
var errLayoutsUnavailable = &apiError{Status: http.StatusServiceUnavailable, Code: "core_unavailable",
	Message: "The portal can't reach the firm's system right now. Try again in a moment."}

// layoutFail maps the core's layout refusal to the module's error shape: validation
// 400, forbidden and scope_denied 403, not_found 404, a full set of saved setups, a
// setup name already in use and a reused Idempotency-Key 409. Anything else is
// the module's usual answer for that core status.
func (s *Server) layoutFail(w http.ResponseWriter, r *http.Request, err error) {
	var ce *coreapi.Error
	if !errors.As(err, &ce) {
		s.fail(w, r, true, err)
		return
	}
	msg := strings.TrimSpace(ce.Message)
	if msg == "" {
		msg = strings.TrimSpace(ce.Detail)
	}
	switch ce.Code {
	case "validation":
		if msg == "" {
			msg = "The layout change isn't valid."
		}
		writeJSONError(w, badRequest(msg))
	case "forbidden":
		if msg == "" {
			msg = "That isn't allowed."
		}
		writeJSONError(w, &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: msg})
	case "not_found":
		writeJSONError(w, errNotFound)
	case "layout_limit":
		if msg == "" {
			msg = "You have saved as many setups of this screen as you can. Delete one first."
		}
		writeJSONError(w, &apiError{Status: http.StatusConflict, Code: "layout_limit", Message: msg})
	case "conflict":
		if msg == "" {
			msg = "You already have a saved setup with that name. Pick another name."
		}
		writeJSONError(w, conflict(msg))
	case "idempotency_conflict":
		if msg == "" {
			msg = "That Idempotency-Key was already used for a different request. Send a new key."
		}
		writeJSONError(w, &apiError{Status: http.StatusConflict, Code: "idempotency_conflict", Message: msg})
	case "scope_denied":
		if msg == "" {
			msg = "The portal isn't allowed to change layouts. An admin can approve its layout permissions."
		}
		writeJSONError(w, &apiError{Status: http.StatusForbidden, Code: "scope_denied", Message: msg})
	default:
		s.fail(w, r, true, err)
	}
}
