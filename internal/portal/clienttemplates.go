package portal

import (
	"html/template"
	"regexp"
	"strings"
	"time"
)

// The client's pages: one card on a warm page, a dark header with the matter, and plain
// sentences. The look is static/client.css; the staff screens keep static/portal.css.

const clientTemplates = `
{{define "client-top"}}{{template "head" .}}
<body class="client" data-context="{{.V.Token}}" hx-vals="{{vals .V.Token}}" style="{{css .HeaderStyle}}">
{{with .V.Preview}}<div class="preview" role="status" data-preview="{{.ContactID}}"><p><strong>Preview.</strong> This is what {{.Name}} sees. Nothing you press here is saved, sent, paid or marked as read.{{if not .SignIn}} They don't have a sign-in yet.{{end}}</p> <a href="{{previewList $.V}}">See another client</a></div>{{end}}
<div class="sheet">
<header class="top">
  <strong class="firm">{{.Firm.Short}}</strong>
  {{if gt (len .Choice.All) 1}}<form class="picker" method="post" action="{{link .V "/client/active-matter"}}">
    <input type="hidden" name="next" value="{{.Path}}">
    <label><span>Matter:</span> <select name="matter_id" data-go>
      {{if not .Choice.Active}}<option value="">Choose a matter</option>{{end}}
      {{range .Choice.All}}<option value="{{.ID}}"{{if $.Choice.Active}}{{if eq .ID $.Choice.Active.ID}} selected{{end}}{{end}}>{{.Title}}</option>{{end}}
    </select></label><button type="submit">Go</button></form>
  {{else}}{{with .Choice.Active}}<p class="picker"><b><span>Matter:</span> {{.Title}}</b></p>{{end}}{{end}}
  {{if .Firm.Email}}<a class="help" href="mailto:{{.Firm.Email}}?subject=Portal%20help%20request">{{icon "help"}}<span>Help</span></a>{{end}}
  <form method="post" action="{{outside .V "/portal/sign-out" "sign-out"}}"{{top .V}} class="signout"><button>{{icon "leave"}}<span>Sign out</span></button></form>
</header>
{{with .Ends}}<p class="countdown">{{icon "clock"}}<span>Your access to this matter ends in {{.}}. Please download anything you need.</span></p>{{end}}
<main id="main">
{{if .Trail}}<nav class="trail" aria-label="You are here"><a href="{{link .V "/client/home"}}">Dashboard</a>{{range .Trail}}{{icon "next"}}{{if .Path}}<a href="{{link $.V .Path}}">{{.Name}}</a>{{else}}<span aria-current="page">{{.Name}}</span>{{end}}{{end}}</nav>{{end}}
{{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
{{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
{{end}}

{{define "client-message"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Client Portal</title>
<link rel="stylesheet" href="/m/client-portal/static/client.css"></head><body class="client"><div class="sheet narrow"><main><p role="alert">{{.}}</p></main></div></body></html>{{end}}

{{define "client-bottom"}}</main></div></body></html>{{end}}

{{define "pay-firm"}}<p class="pay-firm">You can't pay online here right now. {{if or .Firm.Phone .Firm.Email}}To pay, {{if .Firm.Phone}}call us at <a href="tel:{{.Firm.Phone}}">{{phone .Firm.Phone}}</a>{{end}}{{if and .Firm.Phone .Firm.Email}} or {{end}}{{if .Firm.Email}}email <a href="mailto:{{.Firm.Email}}">{{.Firm.Email}}</a>{{end}}.{{else}}Please contact us to pay.{{end}}</p>{{end}}

{{define "deposit-asks"}}{{range .Body.Replenishments}}<div class="ask" data-replenishment="{{.ID}}">{{icon "alert"}}<div><p class="ask-title">Trust replenishment requested</p>
  <p>The firm has requested a {{money .AmountCents}} trust deposit to continue work on your matter.{{with $.Firm.DayOf .CreatedAt}} Sent {{.}}.{{end}}{{if .Message}} {{.Message}}{{end}}</p>{{if not $.Body.DepositOK}}{{template "pay-firm" $}}{{end}}</div>
  {{if $.Body.DepositOK}}<a class="button"{{top $.V}} href="{{deposit $.V .MatterID .ID}}">Deposit to trust{{icon "arrow"}}</a>{{end}}</div>{{end}}{{end}}

{{define "home"}}{{template "client-top" .}}
<h1 class="hello">{{.Body.Greeting}}</h1>
<p class="under">{{if .Body.Welcome}}{{.Body.Welcome}}{{else}}Welcome back.{{end}}</p>
{{template "deposit-asks" .}}
{{if .Body.IntakeFollowUps}}{{range .Body.IntakeFollowUps}}<div class="ask" data-intake-followups data-intake-request="{{.RequestID}}" data-matter="{{.MatterID}}"{{if .SendID}} data-send="{{.SendID}}"{{end}}>{{icon "info"}}<div><p class="ask-title">The firm asked for a few more details</p>
  <p>{{if .FormTitle}}<strong>{{.FormTitle}}</strong>{{if .Message}}: {{end}}{{end}}{{if .Message}}{{.Message}}{{else if not .FormTitle}}Please update your questionnaire.{{end}}</p></div>
  <a class="button"{{top $.V}} aria-label="Open {{if .FormTitle}}{{.FormTitle}}{{else}}questionnaire{{end}}" href="{{outside $.V .Link "questionnaire"}}">Open questionnaire{{icon "arrow"}}</a></div>{{end}}{{end}}
<section class="summary">
  <div class="summary-row"><div><p class="what">{{if .Choice.Active}}Matter{{else}}Your matters{{end}}</p>
    {{with .Choice.Active}}<p class="big">{{if .Number}}{{.Number}}{{else}}{{.Name}}{{end}}</p><p>{{.Standing}}</p>{{else}}{{range .Choice.All}}<p class="big">{{.Label}}</p>{{end}}<p>Choose one above to see just that matter.</p>{{end}}</div>
  {{with .Body.Next}}<div class="next" data-appointment="{{.Start}}"><p class="what">Next appointment</p><p class="big">{{$.Firm.AppointmentDay .}}</p><p>{{with $.Firm.AppointmentHour .}}{{.}} · {{end}}{{.Title}}{{if .Location}}<br>{{.Location}}{{end}}</p></div>{{end}}</div>
  {{range .Body.Awaiting}}<p class="sign"><span><strong>{{.Name}}:</strong> Waiting for your signature</span> <a class="button small" aria-label="Sign {{.Name}}"{{top $.V}} href="{{sign $.V .RequestID}}">Sign</a></p>{{end}}
</section>
<section class="cards">
  {{range .Nav}}{{if eq .ModuleID "intake"}}{{template "module-card" (card $.V .)}}{{end}}{{end}}
  <div class="card"><a class="card-link" href="{{link .V "/client/documents"}}"><h2>{{icon "folder"}}Documents{{if .Body.NewDocs}}<span class="dot" aria-hidden="true"></span>{{end}}</h2>
    <p>{{if .Body.NewDocs}}<span data-new-docs="{{.Body.NewDocs}}">{{if eq .Body.NewDocs 1}}A new document is{{else}}{{.Body.NewDocs}} new documents are{{end}} available for your review.</span>{{else}}View documents from the firm and upload your own.{{end}}</p></a>
    <p class="card-foot"><a class="quiet small" href="{{link .V "/client/documents"}}">{{icon "upload"}}Upload</a>{{icon "arrow"}}</p></div>
  <div class="card"><a class="card-link" href="{{link .V "/client/messages"}}"><h2>{{icon "message"}}Messages{{if .Body.Unread}}<span class="dot" aria-hidden="true"></span>{{end}}</h2>
    <p data-unread="{{.Body.Unread}}">{{if .Body.Unread}}You have {{.Body.Unread}} unread message{{if ne .Body.Unread 1}}s{{end}} from the firm.{{else}}Send and receive messages with the firm.{{end}}</p></a>
    <p class="card-foot"><span></span>{{icon "arrow"}}</p></div>
  <div class="card"><a class="card-link" href="{{link .V "/client/account"}}" data-balance="{{.Body.BalanceDue}}" data-trust="{{.Body.Trust}}"><h2>{{icon "wallet"}}Account{{if .Body.Replenishments}}<span class="dot" aria-hidden="true"></span>{{end}}</h2>
    <p>{{if .Body.Replenishments}}A trust replenishment has been requested.{{else}}View invoices, trust balance, and contact information.{{end}}</p></a>
    <p class="card-foot"><span></span>{{icon "arrow"}}</p></div>
  {{range .Nav}}{{if ne .ModuleID "intake"}}{{template "module-card" (card $.V .)}}{{end}}{{end}}
</section>
{{template "client-bottom"}}{{end}}

{{define "module-card"}}<div class="card"><a class="card-link"{{top .V}} href="{{portal .V .Tab.ModuleID .Tab.TabID}}"><h2>{{icon .Icon}}{{.Title}}</h2><p>{{.About}}</p></a><p class="card-foot"><span></span>{{icon "arrow"}}</p></div>{{end}}

{{define "access-ended"}}{{template "head" .}}<body class="client" style="{{css .HeaderStyle}}">
{{with .V.Preview}}<div class="preview" role="status" data-preview="{{.ContactID}}"><p><strong>Preview.</strong> This is what {{.Name}} sees.</p> <a href="{{previewList $.V}}">See another client</a></div>{{end}}
<div class="sheet narrow"><main id="main">
<h1>Your portal access has ended</h1>
<p>Your matter has closed and the portal access window for it has ended, so your documents and messages are no longer available here. We still keep your file on record. If you need access again, or a copy of anything, just reach out and we will help.</p>
<div class="box firm-contact"><p><strong>{{.Firm.Name}}</strong></p>{{if .Firm.Phone}}<p>Phone: <a href="tel:{{.Firm.Phone}}" data-phone>{{phone .Firm.Phone}}</a></p>{{end}}{{if .Firm.Email}}<p>Email: <a href="mailto:{{.Firm.Email}}" data-email>{{.Firm.Email}}</a></p>{{end}}</div>
<form method="post" action="{{outside .V "/portal/sign-out" "sign-out"}}"{{top .V}}><button class="quiet">Sign out</button></form>
{{template "client-bottom"}}{{end}}

{{define "pick"}}{{template "client-top" .}}
<h1>Which matter is this for?</h1>
<p class="under">You have more than one matter with us. Choose which one to continue with. You can switch later.</p>
<ul class="pick" data-picker>{{range .Choice.All}}<li><form method="post" action="{{link $.V "/client/active-matter"}}"><input type="hidden" name="next" value="{{$.Body.Next}}"><input type="hidden" name="matter_id" value="{{.ID}}"><button class="quiet"><strong>{{.Title}}</strong>{{if .Name}}<span>{{.Number}}</span>{{end}}</button></form></li>{{end}}</ul>
{{template "client-bottom"}}{{end}}

{{define "preview-stop"}}{{template "client-top" .}}
<h1>{{.Body.Title}}</h1>
<p class="under">{{.Body.Text}}</p>
<p><a class="button" href="{{link .V "/client/home"}}">Back to the dashboard</a></p>
{{template "client-bottom"}}{{end}}

{{define "documents"}}{{template "client-top" .}}
<div class="heading"><div><h1>Documents</h1>{{with .Choice.Active}}<p class="under matter">{{.Title}}</p>{{end}}</div>
{{if .Choice.Active}}<div class="heading-side">
{{if .Body.Docs}}<form method="post" action="{{link .V "/client/documents/archive"}}"><input type="hidden" name="matter_id" value="{{.Choice.Active.ID}}"><button class="quiet" data-download-all>{{icon "download"}}Download all</button></form>{{end}}
<form id="upload-form" data-matter="{{.Choice.Active.ID}}" data-upload="{{link .V "/client/upload"}}">
  <label class="drop"><input type="file" name="files" multiple required aria-label="Upload documents" aria-describedby="upload-results"><span>Drag files here or <b>browse</b></span><small>Multiple files allowed. PDF, Word, images, and more.</small></label> <button>Upload</button>
  <ul id="upload-results" aria-live="polite"></ul>
</form></div>{{end}}</div>
{{if .Choice.Active}}
{{if .Body.Docs}}<div class="table docs-table" role="table" aria-label="Documents"><div class="row head" role="row"><span></span><span role="columnheader">Name</span><span role="columnheader">Type</span><span role="columnheader">Date</span><span role="columnheader" class="end">Actions</span></div>
<ul class="docs">{{range .Body.Docs}}{{$name := .Name}}<li class="row" data-file="{{.ID}}"><span>{{if .New}}<span class="dot" role="img" aria-label="New"></span>{{end}}</span>
  <span class="main"><span class="name">{{.Name}}</span><span class="from">{{if .FromClient}}Uploaded by you{{else}}From the firm{{end}}</span>
  {{range .Signatures}}<span class="sig" data-signature="{{.Status}}">{{if eq .Status "awaiting_client"}}<a class="button small" aria-label="Sign {{$name}}"{{top $.V}} href="{{sign $.V .SigningRequestID}}">Sign</a>{{else}}{{signed .Status}}{{end}}</span>{{end}}</span>
  <span class="kind">{{.Kind}}</span><span class="day">{{$.Firm.Day .Added}}</span>
  <span class="end"><a class="quiet tool" aria-label="View {{.Name}}" title="View" target="_blank" rel="noopener" href="{{link $.V (print "/client/documents/" .ID "/view")}}">{{icon "eye"}}<span>View</span></a>
  {{with download .File "attachment"}}<a class="quiet tool" aria-label="Download {{$name}}" title="Download" target="_blank" rel="noopener" href="{{.}}">{{icon "download"}}<span>Download</span></a>{{end}}</span>
</li>{{end}}</ul></div>
{{else}}<p class="empty">No documents yet. Upload your first document above.</p>{{end}}
{{else}}<div class="empty"><p>You have more than one matter. Choose which one these documents are for.</p><a class="button" href="{{link .V "/client/pick-matter" "next" "/client/documents"}}">Choose a matter</a></div>{{end}}
{{template "client-bottom"}}{{end}}

{{define "invoice-rows"}}
{{if .Body.Rows}}<div class="table invoices" role="table" aria-label="Invoices"><div class="row head" role="row"><span role="columnheader">Invoice</span><span role="columnheader">Date</span><span role="columnheader">Amount</span><span role="columnheader">Status</span><span role="columnheader" class="end">Actions</span></div>
{{range .Body.Rows}}<div class="row" role="row" data-invoice="{{.Invoice.ID}}" data-due="{{.Invoice.BalanceDueCents}}"><span class="number">{{.Invoice.Number}}</span><span class="day">{{$.Firm.DayOf .Invoice.IssuedOn}}</span><span class="amount">{{money .Invoice.TotalCents}}</span><span>{{if eq .Invoice.Status "paid"}}<span class="pill paid">Paid</span>{{else}}<span class="pill">Unpaid</span>{{end}}</span>
<span class="end"><a class="quiet tool" aria-label="View invoice {{.Invoice.Number}}" title="View invoice" href="{{link $.V "/client/invoices" "invoice_id" .Invoice.ID "matter_id" .Invoice.MatterID}}">{{icon "eye"}}<span>View</span></a>
{{if .PayHref}}<a class="button pay"{{if not .Picker}}{{top $.V}}{{end}} href="{{.PayHref}}" aria-label="Pay invoice {{.Invoice.Number}}">Pay</a>{{end}}</span></div>{{end}}</div>{{if .Body.Rows.Ask}}{{template "pay-firm" .}}{{end}}
{{else}}<p class="empty">No invoices yet.</p>{{end}}{{end}}

{{define "invoices"}}{{template "client-top" .}}
{{with .Body.Detail}}<h1>Invoice #{{.Invoice.Number}}</h1>
<section class="paper" data-invoice="{{.Invoice.ID}}">
  <div class="letterhead"><div><p class="firm">{{$.Firm.Name}}</p>{{if $.Firm.Address}}<p>{{$.Firm.Address}}</p>{{end}}</div><p>Date: {{$.Firm.DayOf .Invoice.IssuedOn}}</p></div>
  {{with $.Body.Matter}}<p class="about">Matter: {{.Title}}{{if .Name}} ({{.Number}}){{end}}</p>{{end}}
  <dl class="totals"><div><dt>Total</dt><dd>{{money .Invoice.TotalCents}}</dd></div>{{if .Invoice.AmountPaidCents}}<div><dt>Amount paid</dt><dd>{{money .Invoice.AmountPaidCents}}</dd></div>{{end}}<div class="due"><dt>Balance due</dt><dd>{{money .Invoice.BalanceDueCents}}</dd></div></dl>
  {{if $.Body.HasTrust}}<div class="box"><p class="caps">Trust account</p><p class="line"><span>Current trust balance</span><span>{{money $.Body.Trust}}</span></p></div>{{end}}
  {{if .Invoice.ClientMessage}}<p><strong>Message from the firm:</strong> {{.Invoice.ClientMessage}}</p>{{end}}
  <p class="actions"><a class="quiet" target="_blank" rel="noopener" href="/api/v1/invoices/{{.Invoice.ID}}/pdf">{{icon "file"}}View the full invoice (PDF)</a>
  {{if .PayHref}}<a class="button pay"{{if not .Picker}}{{top $.V}}{{end}} href="{{.PayHref}}">Pay</a>{{end}}</p>
  {{if .Ask}}{{template "pay-firm" $}}{{end}}
</section>{{else}}<h1>Invoices</h1>{{with .Choice.Active}}<p class="under">{{.Title}}</p>{{end}}
{{template "invoice-rows" .}}{{end}}
{{template "client-bottom"}}{{end}}

{{define "attach"}}<div class="attach"><label class="quiet small js">{{icon "clip"}}Attach<input type="file" multiple data-attach data-matter="{{.Body.For}}" data-upload="{{link .V "/client/upload"}}"></label>
  {{if .Body.Files}}<details><summary class="quiet small">{{icon "file"}}Attach existing</summary><div class="existing">{{range .Body.Files}}<label><input type="checkbox" name="file_ids" value="{{.ID}}"> {{.Name}}</label>{{end}}</div></details>{{end}}
  <ul class="chosen" aria-live="polite"></ul></div>{{end}}

{{define "client-messages"}}{{template "client-top" .}}
{{if .Body.Compose}}<h1>New message</h1><p class="under matter">{{with .Choice.Active}}{{.Title}}{{end}}</p>
<form class="compose-new" method="post" action="{{link .V "/client/messages"}}" hx-post="{{link .V "/client/messages"}}" hx-target="body">
    <input type="hidden" name="matter_id" value="{{.Choice.Active.ID}}">
    <label>Subject (optional)<input type="text" name="subject" maxlength="200"></label>
    <label>Message<textarea name="body" rows="6" required maxlength="{{.Body.Max}}"></textarea></label>
    {{template "attach" .}}
    <button>Send{{icon "send"}}</button></form>
{{else}}
<div class="heading"><div><h1>Messages</h1>{{if not .Body.Thread}}{{with .Choice.Active}}<p class="under matter">{{.Title}}</p>{{end}}{{end}}</div>
{{if not .Body.Thread}}<a class="button" data-new-message href="{{if .Choice.Active}}{{link .V "/client/messages" "compose" "1" "matter_id" .Choice.Active.ID}}{{else}}{{link .V "/client/pick-matter" "next" "/client/messages?compose=1"}}{{end}}">{{icon "pencil"}}New message</a>{{end}}</div>
{{if not .Body.Threads}}<div class="empty"><p>No messages yet.</p></div>{{else}}
<div class="two{{if .Body.Thread}} reading{{end}}">
<ul class="threads" aria-label="Conversations">{{range .Body.Threads}}<li data-thread="{{.ID}}"{{if $.Body.Thread}}{{if eq .ID $.Body.Thread.ID}} class="open"{{end}}{{end}}><a href="{{link $.V "/client/messages" "thread_id" .ID "matter_id" .MatterID}}"><span class="subject">{{if .Subject}}{{.Subject}}{{else}}(no subject){{end}}{{if .Unread}} <span class="dot unread" role="img" aria-label="{{.Unread}} unread"></span>{{end}}</span>
  <span class="glimpse">{{.Glimpse}}</span><span class="last">{{.LastBy}} · {{$.Ago .LastMessageAt}}{{if eq .Status "closed"}} · Closed{{end}}{{if not $.Choice.Active}} · {{.MatterLabel}}{{end}}</span></a></li>{{end}}</ul>
{{with .Body.Thread}}<section class="thread" data-thread="{{.ID}}">
  <a class="back" href="{{link $.V "/client/messages"}}">{{icon "back"}}Back to threads</a>
  <div class="thread-head"><h2>{{if .Subject}}{{.Subject}}{{else}}(no subject){{end}}</h2><p>{{with $.Body.Starter}}Started by {{.}} · {{end}}{{$.DayAt .CreatedAt}}</p></div>
  <ol class="messages">{{range $.Body.Messages}}<li class="msg {{.AuthorKind}}" id="msg-{{.ID}}">
    <p class="meta"><span class="face" aria-hidden="true">{{initials .AuthorName}}</span><strong>{{if eq .AuthorKind "client"}}You{{else}}{{first .AuthorName "Firm"}}{{end}}</strong> <time>{{$.At .CreatedAt}}</time></p>
    {{if .Removed}}<p class="removed">Message removed</p>{{else}}{{if .Body}}<p class="body">{{.Body}}</p>{{end}}
    {{if .Attachments}}<ul class="attachments">{{range .Attachments}}<li data-file="{{.FileID}}">{{template "attachment" .}}</li>{{end}}</ul>{{end}}{{end}}
    {{if eq .AuthorKind "client"}}<p class="read">{{if .ReadAt}}Read by the firm{{else}}Sent{{end}}</p>{{end}}</li>{{end}}</ol>
  {{if eq .Status "closed"}}<p class="empty">This conversation is closed. Start a new message instead.</p>{{else}}
  <form class="composer" method="post" action="{{link $.V (print "/client/messages/" .ID)}}" hx-post="{{link $.V (print "/client/messages/" .ID)}}" hx-target="body">
    <textarea name="body" rows="3" aria-label="Your message" placeholder="Write a message to the firm..." maxlength="{{$.Body.Max}}"></textarea>
    <div class="composer-foot">{{template "attach" $}}<button>Send{{icon "send"}}</button></div></form>{{end}}
</section>{{else}}<p class="empty pick-thread">Select a thread on the left.</p>{{end}}
</div>{{end}}{{end}}
{{template "client-bottom"}}{{end}}

{{define "attachment"}}{{if .Download}}<a class="quiet" target="_blank" rel="noopener" href="{{.Download}}">{{icon "file"}}<span>{{.Name}}</span>{{icon "download"}}</a>{{else}}{{.Name}}{{end}}{{end}}

{{define "account"}}{{template "client-top" .}}
<h1>Account</h1>
<p class="under">Manage your contact information, invoices, and trust balance.</p>
{{template "deposit-asks" .}}
<div class="heading part"><h2>Contact information</h2>{{if not .Body.Editing}}<div class="heading-side"><a class="quiet small" href="{{outside .V "/portal/security" "password"}}"{{top .V}}>Change password</a> <a class="quiet small" href="{{link .V "/client/account" "edit" "1"}}">{{icon "pencil"}}Edit</a></div>{{end}}</div>
{{if .Body.Editing}}<form method="post" action="{{link .V "/client/account"}}" hx-post="{{link .V "/client/account"}}" hx-target="body" class="contact box plain">
  <label>Email<input type="email" name="email" value="{{.Body.Contact.Email}}"></label>
  <label>Phone<input type="tel" name="phone" value="{{.Body.Contact.Phone}}"></label>
  <label>Address<input type="text" name="line1" value="{{.Body.Contact.MailingAddress.Line1}}" placeholder="Street"></label>
  <label>Address line 2<input type="text" name="line2" value="{{.Body.Contact.MailingAddress.Line2}}" placeholder="Apt / Unit (optional)"></label>
  <div class="thirds"><label>City<input type="text" name="city" value="{{.Body.Contact.MailingAddress.City}}"></label>
  <label>State<input type="text" name="region" value="{{.Body.Contact.MailingAddress.Region}}"></label>
  <label>ZIP<input type="text" name="postal_code" value="{{.Body.Contact.MailingAddress.PostalCode}}"></label></div>
  <input type="hidden" name="country" value="{{.Body.Contact.MailingAddress.Country}}">
  <p class="actions"><a class="quiet" href="{{link .V "/client/account"}}">Cancel</a> <button>Save</button></p>
</form>
{{else}}<dl class="box plain details"><dt>Name</dt><dd>{{.Body.Name}}</dd><dt>Email</dt><dd>{{or .Body.Contact.Email "Not on file"}}</dd><dt>Phone</dt><dd>{{or (phone .Body.Contact.Phone) "Not on file"}}</dd>
  <dt>Address</dt><dd>{{with .Body.Contact.MailingAddress}}{{if .Line1}}{{.Line1}}{{if .Line2}}, {{.Line2}}{{end}}<br>{{.City}}{{if .Region}}, {{.Region}}{{end}} {{.PostalCode}}{{else}}Not on file{{end}}{{end}}</dd></dl>{{end}}
<div class="heading part"><h2>Invoices</h2><p>{{with .Choice.Active}}{{.Title}}{{end}}</p></div>
{{template "invoice-rows" .}}
<div class="heading part"><h2>Trust account</h2>{{if .Body.DepositOK}}{{if .Choice.Active}}<a class="outline small"{{top .V}} href="{{deposit .V .Choice.Active.ID ""}}">{{else}}<a class="outline small" href="{{link .V "/client/pick-matter" "next" "/client/account"}}">{{end}}{{icon "plus"}}Deposit to trust</a>{{end}}</div>
<div class="box plain balance" data-trust="{{.Body.Trust}}"><p class="caps">Current balance</p><p class="sum">{{money .Body.Trust}}</p>{{with .Body.Updated}}<p>Last updated {{$.Firm.DayOf .}}</p>{{end}}</div>
{{if .Body.Entries}}<div class="table ledger" role="table" aria-label="Trust account activity"><div class="row head" role="row"><span role="columnheader">Date</span><span role="columnheader">Description</span><span role="columnheader">Amount</span><span role="columnheader" class="end">{{if .Body.Signed}}Balance{{end}}</span></div>
{{range .Body.Entries}}<div class="row" role="row"><span class="day">{{$.Firm.DayOf .Date}}</span><span class="main">{{if .Description}}{{.Description}}{{else}}{{.TypeName}}{{end}}</span>{{if $.Body.Signed}}<span class="amount{{if lt .AmountCents 0}} out{{else}} in{{end}}">{{signedMoney .AmountCents}}</span><span class="end">{{money .Balance}}</span>{{else}}<span class="amount">{{money .AmountCents}}</span><span class="end"></span>{{end}}</div>{{end}}</div>
{{else}}<p class="empty">No trust activity yet.</p>{{end}}
{{template "client-bottom"}}{{end}}
`

// icons are the client pages' line drawings, on a 24 by 24 grid.
var icons = map[string]string{
	"alert":    `<circle cx="12" cy="12" r="9"/><path d="M12 7.5v5.5M12 16.4v.1"/>`,
	"arrow":    `<path d="M5 12h14M13 6l6 6-6 6"/>`,
	"back":     `<path d="M19 12H5M11 6l-6 6 6 6"/>`,
	"clip":     `<path d="M8 12.5l6.2-6.2a2.9 2.9 0 0 1 4.1 4.1l-7.9 7.9a4.6 4.6 0 0 1-6.5-6.5l7.4-7.4"/>`,
	"clock":    `<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.2 2"/>`,
	"download": `<path d="M12 4v11M7.5 10.5L12 15l4.5-4.5M5 19.5h14"/>`,
	"eye":      `<path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z"/><circle cx="12" cy="12" r="2.6"/>`,
	"file":     `<path d="M14 3H7.5A1.5 1.5 0 0 0 6 4.5v15A1.5 1.5 0 0 0 7.5 21h9a1.5 1.5 0 0 0 1.5-1.5V7zM14 3v4h4M9 12h6M9 16h6"/>`,
	"folder":   `<path d="M3.5 18V6A1.5 1.5 0 0 1 5 4.5h4.3l2.2 2.4H19A1.5 1.5 0 0 1 20.5 8.4V18a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 18z"/>`,
	"form":     `<rect x="5" y="4.5" width="14" height="16.5" rx="1.6"/><path d="M9 3h6v3.2H9zM8.5 11h7M8.5 15.5h5"/>`,
	"help":     `<circle cx="12" cy="12" r="9"/><path d="M9.5 9.4a2.5 2.5 0 1 1 3.7 2.2c-.8.5-1.2 1-1.2 1.9M12 16.7v.1"/>`,
	"info":     `<circle cx="12" cy="12" r="9"/><path d="M12 11v5.5M12 7.6v.1"/>`,
	"leave":    `<path d="M14 4.5H6A1.5 1.5 0 0 0 4.5 6v12A1.5 1.5 0 0 0 6 19.5h8M10 12h10.5M17 8.5l3.5 3.5-3.5 3.5"/>`,
	"message":  `<path d="M4.5 5h15A1.5 1.5 0 0 1 21 6.5v9a1.5 1.5 0 0 1-1.5 1.5H12l-4.5 3.5V17h-3A1.5 1.5 0 0 1 3 15.5v-9A1.5 1.5 0 0 1 4.5 5zM7.5 9.5h9M7.5 12.9h6"/>`,
	"next":     `<path d="M9 6l6 6-6 6"/>`,
	"pencil":   `<path d="M4 20l1-4L16 5a2.1 2.1 0 0 1 3 3L8 19zM14 7l3 3"/>`,
	"plus":     `<path d="M12 5v14M5 12h14"/>`,
	"scale":    `<path d="M12 4v16M7.5 20h9M5 7l7-1.5L19 7M5 7l-2.5 6.5a2.8 2.8 0 0 0 5 0zM19 7l-2.5 6.5a2.8 2.8 0 0 0 5 0z"/>`,
	"send":     `<path d="M20.5 3.5L10 14M20.5 3.5l-6.5 17L10 14l-6.5-4z"/>`,
	"upload":   `<path d="M12 15V4M7.5 8.5L12 4l4.5 4.5M5 19.5h14"/>`,
	"wallet":   `<path d="M18 7.5V6a1.5 1.5 0 0 0-1.5-1.5h-11a2 2 0 0 0 0 4h13A1.5 1.5 0 0 1 20 10v8a1.5 1.5 0 0 1-1.5 1.5h-13a2 2 0 0 1-2-2v-11M16 14v.1"/>`,
}

func icon(name string) template.HTML {
	return template.HTML(`<svg class="icon" viewBox="0 0 24 24" aria-hidden="true">` + icons[name] + `</svg>`)
}

// crumb is one step of the trail above a page's heading. The last has no path.
type crumb struct{ Name, Path string }

// moduleCard is another module's client tab on the Dashboard.
type moduleCard struct {
	V                  *viewer
	Tab                NavTab
	Title, Icon, About string
}

func cardFor(v *viewer, t NavTab) moduleCard {
	switch t.ModuleID {
	case Intake:
		return moduleCard{V: v, Tab: t, Title: "Questionnaire", Icon: "form", About: "Tell us about your matter, pick up where you left off, or review your answers."}
	case "discovery":
		return moduleCard{V: v, Tab: t, Title: "Discovery", Icon: "scale", About: "When the firm sends you discovery questions, you answer them here."}
	}
	return moduleCard{V: v, Tab: t, Title: t.Title, Icon: "file", About: "Open " + t.Title + "."}
}

// initials are the letters in a message's circle: first and last name.
func initials(name string) string {
	words := strings.Fields(name)
	if len(words) == 0 {
		return "?"
	}
	out := initial(words[0])
	if len(words) > one {
		out += initial(words[len(words)-one])
	}
	return out
}

func initial(word string) string { return strings.ToUpper(string([]rune(word)[:one])) }

// firstName is a person's first name, or other when there is none.
func firstName(name, other string) string {
	if f := strings.Fields(name); len(f) > 0 {
		return f[0]
	}
	return other
}

// greeting is the Dashboard's hello in the firm's time zone.
func greeting(name string, now time.Time) string {
	word := "Good evening"
	switch at := now.Format("15:04"); {
	case at >= "05:00" && at < "12:00":
		word = "Good morning"
	case at >= "12:00" && at < "17:00":
		word = "Good afternoon"
	}
	if f := firstName(name, ""); f != "" {
		return word + ", " + f + "."
	}
	return word + "."
}

var usNumber = regexp.MustCompile(`^\+1([0-9]{3})([0-9]{3})([0-9]{4})$`)

// phoneText writes a US number the way people do; any other stays as it is.
func phoneText(p string) string { return usNumber.ReplaceAllString(p, "($1) $2-$3") }

// signedWords are a signature request's status in the client's words.
func signedWords(status string) string {
	switch status {
	case "completed":
		return "Signed"
	case "client_signed":
		return "You signed. Waiting for the firm."
	case "void":
		return "Withdrawn by the firm"
	}
	return status
}
