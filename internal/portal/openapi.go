package portal

import (
	"net/http"
	"sort"
	"strings"

	"github.com/CharitonMedia/togavsu/pkg/modulekit"
)

// param is a query parameter of a JSON endpoint.
type param struct {
	Name, Desc string
	Required   bool
}

// endpoint is one JSON endpoint listed in the module's OpenAPI document.
type endpoint struct {
	Method, Path, ID, Who, Summary string
	// Query lists the query parameters.
	Query []param
	// Body is the JSON request body's properties, as JSON Schema; Required names the
	// ones that must be sent. A nil Body means the call takes no JSON body.
	Body     map[string]any
	Required []string
	// Created is true when success answers 201 instead of 200.
	Created bool
	// Raw is a request body's media type when it isn't JSON (an upload chunk).
	Raw string
	// More lists answers beyond the shared 400, 401 and 404, by status.
	More map[string]string
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func strEnum(desc string, vals ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": vals}
}

func idList(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": desc}
}

var (
	qMatter        = param{Name: "matter_id", Desc: "Only this matter."}
	qMatterChooses = param{Name: "matter_id", Desc: "The matter to show. Left out, the client's active matter, or every matter when none is chosen."}
)

// Endpoints is every JSON endpoint under /m/client-portal/api/. Each page action has
// one, so an agent can do anything a person can do on the module's screens.
var Endpoints = []endpoint{
	{Method: "get", Path: "/api/threads", ID: "listThreads", Who: "staff, client",
		Summary: "Threads the viewer may see, newest message first.",
		Query: []param{qMatter, {Name: "contact_id", Desc: "Only threads with this client contact (staff)."},
			{Name: "status", Desc: "active, archived, closed or all. Left out, staff see active and closed threads, and a client sees all."}}},
	{Method: "post", Path: "/api/threads", ID: "startThread", Who: "staff, client", Created: true,
		Summary: "Start a thread. A client's contact_id is always their own, and a client's matter_id defaults to their active matter.",
		Body: map[string]any{"matter_id": str("The matter. Staff start threads only on open matters."),
			"contact_id": str("The client contact the thread is with (staff)."), "subject": str("Subject, up to 200 characters."),
			"body": str("The first message."), "file_ids": idList("Documents on the matter to attach. A staff attachment shares the document with the client.")},
		Required: []string{"body"}},
	{Method: "get", Path: "/api/threads/{thread_id}", ID: "getThread", Who: "staff, client",
		Summary: "A thread with its messages. Marks the other side's messages read."},
	{Method: "post", Path: "/api/threads/{thread_id}/messages", ID: "replyThread", Who: "staff, client", Created: true,
		Summary: "Reply in a thread. A closed thread answers 409.",
		Body:    map[string]any{"body": str("The message."), "file_ids": idList("Documents on the matter to attach.")}, Required: []string{"body"}},
	{Method: "post", Path: "/api/threads/{thread_id}/status", ID: "setThreadStatus", Who: "staff",
		Summary: "Set a thread's status. Archived leaves the inbox; closed takes no new messages.",
		Body:    map[string]any{"status": strEnum("The new status.", "active", "archived", "closed")}, Required: []string{"status"}},
	{Method: "post", Path: "/api/messages/{message_id}/retract", ID: "retractMessage", Who: "staff author",
		Summary: "Retract your message. The client sees \"Message removed\" in its place."},
	{Method: "get", Path: "/api/unread", ID: "unreadCount", Who: "staff",
		Summary: "The count of unread client messages on matters the viewer sees."},
	{Method: "get", Path: "/api/search", ID: "searchThreads", Who: "staff",
		Summary: "Threads whose subject or messages contain the search words.",
		Query:   []param{{Name: "q", Desc: "Search words.", Required: true}}},
	{Method: "get", Path: "/api/widget", ID: "unreadWidget", Who: "staff",
		Summary: "The dashboard widget: the unread client message count and the first conversations with unread messages.",
		Query:   []param{qMatter}},
	{Method: "post", Path: "/api/history", ID: "importHistory", Who: "admin",
		Summary: "Bring over what clients had in the portal the firm used before: conversations with their real dates, authors and read marks, and the day each shared document reached the client. Nobody is emailed or notified, and no document's sharing changes. A record whose source_id is already here is skipped. The answer counts what was added.",
		Body: map[string]any{
			"threads": map[string]any{"type": "array", "description": "Old conversations.", "items": map[string]any{"type": "object", "required": []string{"source_id", "matter_id", "contact_id", "created_at", "messages"}, "properties": map[string]any{
				"source_id": str("The conversation's id in the old portal."), "matter_id": str("The matter."),
				"contact_id": str("The client. They need a portal sign-in first."), "subject": str("Subject, up to 200 characters."),
				"status": strEnum("Left out, active.", "active", "archived", "closed"), "created_at": str("When it began, RFC 3339."),
				"messages": map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []string{"source_id", "author", "body", "created_at"}, "properties": map[string]any{
					"source_id": str("The message's id in the old portal."), "author": strEnum("Who wrote it.", "client", "staff"),
					"author_user_id": str("The firm user who wrote a staff message."), "body": str("The message."), "created_at": str("When it was sent, RFC 3339."),
					"read_at": str("When the other side read it, RFC 3339. Left out, it is unread."), "file_ids": idList("Documents on the matter that were attached.")}}}}}},
			"documents": map[string]any{"type": "array", "description": "Documents already on a matter.", "items": map[string]any{"type": "object", "required": []string{"file_id", "added_at"}, "properties": map[string]any{
				"file_id": str("The document."), "added_at": str("When it reached the client, RFC 3339."),
				"from_client": map[string]any{"type": "boolean", "description": "The client sent it."},
				"viewed_by": map[string]any{"type": "array", "description": "Clients who have opened it.", "items": map[string]any{"type": "object", "properties": map[string]any{
					"contact_id": str("The client."), "at": str("When they first opened it, RFC 3339.")}}}}}}},
		More: map[string]string{"403": "Only an admin can bring over portal history.", "409": "A source_id was already brought over for another client or matter."}},
	{Method: "get", Path: "/api/thread-options", ID: "newThreadOptions", Who: "staff",
		Summary: "What the new message form offers. Without matter_id, the open matters to choose from; with it, the matter's client contacts and the documents that can be attached.",
		Query:   []param{{Name: "matter_id", Desc: "The matter the message is about."}}},
	{Method: "get", Path: "/api/matters", ID: "listMyMatters", Who: "client",
		Summary: "The client's matters and the active one. An empty list means the client's portal access has ended."},
	{Method: "post", Path: "/api/active-matter", ID: "setActiveMatter", Who: "client",
		Summary: "Choose the active matter. It is kept for the next sign-in.",
		Body:    map[string]any{"matter_id": str("One of the client's matters.")}, Required: []string{"matter_id"}},
	{Method: "get", Path: "/api/dashboard", ID: "getDashboard", Who: "client",
		Summary: "The client's Dashboard: new documents, unread messages, balance due, trust balance, replenishment requests, next appointment, documents waiting for their signature, and pending intake detail requests. access_ended is true when the client has no matter left; firm then gives the firm's phone and email.",
		Query:   []param{qMatterChooses}},
	{Method: "get", Path: "/api/documents", ID: "listDocuments", Who: "client",
		Summary: "The documents the firm shared with the client on a matter, newest first, with which ones are new and the client's signature requests.",
		Query:   []param{qMatterChooses}},
	{Method: "post", Path: "/api/documents/{file_id}/view", ID: "viewDocument", Who: "client",
		Summary: "Open a document. It is marked viewed, which clears its new mark, and the answer gives the core paths to view and download it."},
	{Method: "post", Path: "/api/uploads", ID: "createUpload", Who: "client", Created: true,
		Summary: "Start an upload to a matter. Send the file in chunks with putUploadChunk, then call completeUpload.",
		Body: map[string]any{"matter_id": str("The matter."), "file_name": str("The file's name."),
			"size_bytes": map[string]any{"type": "integer", "description": "The file's size in bytes."}},
		Required: []string{"matter_id", "file_name", "size_bytes"}},
	{Method: "put", Path: "/api/uploads/{upload_id}", ID: "putUploadChunk", Who: "client", Raw: "application/octet-stream",
		Summary: "Send one chunk of an upload, in order, with the header Content-Range: bytes start-end/total."},
	{Method: "post", Path: "/api/uploads/{upload_id}/complete", ID: "completeUpload", Who: "client", Created: true,
		Summary: "Finish an upload. The file becomes a document on the matter, shared with the client."},
	{Method: "post", Path: "/api/archives", ID: "downloadArchive", Who: "client",
		Summary: "A zip file of every document the client sees on the matter.",
		Body:    map[string]any{"matter_id": str("The matter.")}, Required: []string{"matter_id"}},
	{Method: "get", Path: "/api/invoices", ID: "listInvoices", Who: "client",
		Summary: "The client's sent, viewed, and paid invoices, with a pay link on each one the client can pay.",
		Query:   []param{qMatterChooses}},
	{Method: "get", Path: "/api/invoices/{invoice_id}", ID: "getInvoice", Who: "client",
		Summary: "One invoice. Opening an invoice marks it viewed."},
	{Method: "get", Path: "/api/account", ID: "getAccount", Who: "client",
		Summary: "The client's contact details and, for the active matter, their trust account activity and whether they can make a deposit.",
		Query:   []param{qMatterChooses}},
	{Method: "post", Path: "/api/account", ID: "updateAccount", Who: "client",
		Summary: "Change the client's contact details. A field left out keeps its saved value; an address that is sent replaces the whole saved address.",
		Body: map[string]any{"email": str("Email."), "phone": str("Phone with area code, such as +12025550105. Outside the US, include the country code."),
			"address": map[string]any{"type": "object", "description": "Mailing address.", "properties": map[string]any{
				"line1": str("Address."), "line2": str("Address line 2."), "city": str("City."), "region": str("State."),
				"postal_code": str("ZIP."), "country": str("Country.")}}}},
	{Method: "get", Path: "/api/access", ID: "listPortalAccess", Who: "staff",
		Summary: "The portal status of each client party on a matter.",
		Query:   []param{{Name: "matter_id", Desc: "The matter. Left out, the matter in view."}}},
	{Method: "post", Path: "/api/access/{contact_id}/{action}", ID: "portalAccessAction", Who: "staff",
		Summary: "Change a client's portal access. action is grant (send portal access), temporary-password (the answer shows it once), deactivate, or reactivate.",
		Body:    map[string]any{"matter_id": str("The matter. Left out, the matter in view.")}},
	{Method: "get", Path: "/api/layouts/{page}", ID: "getLayout", Who: "staff", More: layoutAnswers,
		Summary: "Your arrangement of a staff Messages screen: its panels in order, with column and hidden, your saved setups, and the Reset choices. page is inbox, thread, or matter."},
	{Method: "post", Path: "/api/layouts/{page}/panels/{panel}/{op}", ID: "moveLayoutPanel", Who: "staff", More: layoutAnswers,
		Summary: "Hide, show, or move one panel on a staff Messages screen. op is hide, show, up, down, side, or main. The answer is your arrangement after the change, or {\"acknowledged\": true}.",
		Body:    map[string]any{"past": str("For up and down: the shown panel to move past. Left out, the next shown panel in that column.")}},
	{Method: "post", Path: "/api/layouts/{page}/setups", ID: "saveLayoutSetup", Who: "staff", More: layoutAnswers,
		Summary: "Save your current arrangement of a staff Messages screen under a name.",
		Body: map[string]any{"name": str("The setup's name."),
			"default": map[string]any{"type": "boolean", "description": "Open this setup when you open the screen."}},
		Required: []string{"name"}},
	{Method: "post", Path: "/api/layouts/{page}/setups/{setup_id}/apply", ID: "applyLayoutSetup", Who: "staff", More: layoutAnswers,
		Summary: "Open one of your saved setups, or the standard layout: setup_id standard, or 00000000-0000-0000-0000-000000000000 as reset_options lists it."},
	{Method: "post", Path: "/api/layouts/{page}/setups/{setup_id}/default", ID: "defaultLayoutSetup", Who: "staff", More: layoutAnswers,
		Summary: "Make a saved setup the one that opens with the screen, and open it."},
	{Method: "post", Path: "/api/layouts/{page}/setups/{setup_id}/rename", ID: "renameLayoutSetup", Who: "staff", More: layoutAnswers,
		Summary: "Rename one of your saved setups.",
		Body:    map[string]any{"name": str("The new name.")}, Required: []string{"name"}},
	{Method: "post", Path: "/api/layouts/{page}/setups/{setup_id}/overwrite", ID: "overwriteLayoutSetup", Who: "staff", More: layoutAnswers,
		Summary: "Replace a saved setup with your current arrangement."},
	{Method: "delete", Path: "/api/layouts/{page}/setups/{setup_id}", ID: "deleteLayoutSetup", Who: "staff", More: layoutAnswers,
		Summary: "Delete one of your saved setups."},
	{Method: "post", Path: "/api/layouts/{page}/reset", ID: "resetLayout", Who: "staff", More: layoutAnswers,
		Summary: "Reset a staff Messages screen to a saved setup. Left out, your default setup, or the standard layout when you have none.",
		Body:    map[string]any{"setup_id": str("The saved setup to open, or standard (also 00000000-0000-0000-0000-000000000000, as reset_options lists it) for the standard layout.")}},
	{Method: "post", Path: "/api/layouts/{page}/role-layout", ID: "setRoleLayout", Who: "staff", More: layoutAnswers,
		Summary: "Make your current arrangement the starting layout for everyone with a role. The firm's system decides who may; today that is admins.",
		Body:    map[string]any{"role": str("The role, such as staff or attorney.")}, Required: []string{"role"}},
}

// layoutAnswers are the layout endpoints' answers beyond the shared ones.
var layoutAnswers = map[string]string{
	"403": "That change isn't allowed for you.",
	"409": "You have saved as many setups of this screen as you can (layout_limit), you already have a setup with that name (conflict), or the Idempotency-Key was used for a different request (idempotency_conflict).",
	"503": "The portal can't reach the firm's system right now.",
}

func (s *Server) openapi(w http.ResponseWriter, _ *http.Request) {
	paths := map[string]map[string]any{}
	for _, e := range Endpoints {
		if paths[e.Path] == nil {
			paths[e.Path] = map[string]any{}
		}
		var params []map[string]any
		for _, seg := range strings.Split(e.Path, "/") {
			if strings.HasPrefix(seg, "{") {
				name := strings.Trim(seg, "{}")
				p := map[string]any{"name": name, "in": "path", "required": true, "schema": map[string]string{"type": "string"}}
				switch name {
				case "action":
					p["schema"] = map[string]any{"type": "string", "enum": []string{"grant", "temporary-password", "deactivate", "reactivate"}}
				case "page":
					p["schema"] = map[string]any{"type": "string", "enum": layoutPageIDs()}
				case "op":
					p["schema"] = map[string]any{"type": "string", "enum": []string{modulekit.PanelHide, modulekit.PanelShow,
						modulekit.PanelUp, modulekit.PanelDown, modulekit.PanelSide, modulekit.PanelMain}}
				}
				params = append(params, p)
			}
		}
		if strings.HasPrefix(e.Path, "/api/layouts/") && e.Method != "get" {
			params = append(params, map[string]any{"name": "Idempotency-Key", "in": "header", "required": false,
				"description": "Optional. Sent again with the same request, the firm's system makes the change once.",
				"schema":      map[string]string{"type": "string"}})
		}
		for _, q := range e.Query {
			params = append(params, map[string]any{"name": q.Name, "in": "query", "required": q.Required, "description": q.Desc,
				"schema": map[string]string{"type": "string"}})
		}
		ok := "200"
		if e.Created {
			ok = "201"
		}
		op := map[string]any{"operationId": e.ID, "summary": e.Summary, "x-togavsu-viewers": e.Who,
			"security": []map[string][]string{{"contextToken": {}}},
			"responses": map[string]any{ok: map[string]string{"description": "OK"},
				"400": map[string]string{"description": "The request isn't valid; message says what to fix."},
				"401": map[string]string{"description": "The context token is invalid or expired."},
				"404": map[string]string{"description": "Not found, or not for this viewer."}}}
		for st, desc := range e.More {
			op["responses"].(map[string]any)[st] = map[string]string{"description": desc}
		}
		if params != nil {
			op["parameters"] = params
		}
		if e.Body != nil {
			schema := map[string]any{"type": "object", "properties": e.Body}
			if len(e.Required) > zero {
				schema["required"] = e.Required
			}
			op["requestBody"] = map[string]any{"required": len(e.Required) > zero,
				"content": map[string]any{"application/json": map[string]any{"schema": schema}}}
		}
		if e.Raw != "" {
			op["requestBody"] = map[string]any{"required": true,
				"content": map[string]any{e.Raw: map[string]any{"schema": map[string]string{"type": "string", "format": "binary"}}}}
		}
		paths[e.Path][e.Method] = op
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]string{"title": "Client Portal module API", "version": "1.0.6"},
		"servers": []map[string]string{{"url": "/m/" + ID}},
		"paths":   paths,
		"components": map[string]any{"securitySchemes": map[string]any{"contextToken": map[string]string{
			"type": "apiKey", "in": "header", "name": "X-Togavsu-Context-Token",
			"description": "A context token from POST /api/v1/modules/client-portal/context-tokens. It may also be sent as the context query parameter."}}},
	})
}

// layoutPageIDs are the staff pages the layout endpoints take, sorted.
func layoutPageIDs() []string {
	ids := make([]string, zero, len(layoutPages))
	for id := range layoutPages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
