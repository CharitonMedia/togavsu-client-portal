# Togavsu Client Portal

A client signs in at the same Togavsu sign-in page your staff use and sees only the matters where they're a client party, newest first. Their sign-in is an ordinary Togavsu client account that staff create from the matter. Nothing in the module connects to the internet.

## The client's pages

- **Dashboard**: a hello, their matter and next appointment, anything waiting for a signature or a trust deposit, and a card for each part of the portal that says what's new. Admins can add welcome text.
- **Documents**: files staff shared with the client, newest first, each with its date and whether the firm or the client sent it. A client downloads one at a time, or all of them as a zip with **Download all**, and uploads files to a matter.
- **Account**: contact details, invoices (sent, viewed, and paid only), trust balance and activity, and a link to change the password. Opening an invoice marks it viewed. Togavsu keeps the history of every contact change.
- **Messages**: conversations with the firm, one matter each, with files attached from the client's computer or from Documents.

A client with several matters picks one before an upload, a new message, a payment, or a deposit, and the portal remembers the pick.

A closed matter stays visible for 14 days by default. After that the client sees "access ended" with the firm's phone and email. Change the days at **Administrative > Security > Client Access After a Matter Closes**; reopening the matter restores access.

Discovery, questionnaires, and Zoom meetings come from their own modules, which add their own cards to the Dashboard.

### See what a client sees

Firm staff open **See the client portal** in the sidebar, or **See what they see** in a matter's Portal access panel, to look at the portal as one client. It works before the client has a sign-in. The preview draws the client's own pages from what the staff member can read, kept to what that client would see, and writes nothing: no message, upload, payment, signature, read mark, timeline row or email. Paying, signing and other modules' pages stay closed in it.

### Pay and Deposit to trust

**Pay** on an invoice with a balance due, and **Deposit to trust** on the Account page (and on the Dashboard when the firm has asked for money) open Togavsu's own LawPay page (`/portal/pay`) for the matter, with the invoice or the trust replenishment request when there is one. Togavsu fills in the amount from it: the link carries ids, never an amount. The page sends the client back to the portal when they're done. The money goes into the client's trust on that matter, and staff apply it to the invoice from the matter's billing.

Both buttons show only when the core says the matter can take a deposit (`GET /api/v1/matters/{id}/payability`), which needs **Administrative > Payments** set up, with both trust accounts. Until then an invoice that's due, and a request for a deposit, tell the client to pay by phone or email, with the firm's own number and address. Listing invoices never calls the core's per-invoice payability check, because that check marks a sent invoice viewed.

### Sign needs the LawPay and DocuSeal module

The **Sign** button comes from the [LawPay and DocuSeal module](https://github.com/CharitonMedia/togavsu-lawpay-docuseal)'s `signature_requests` view. Without that module, or with its optional permission under **Install it** turned down, Sign stays hidden and the rest of the portal works.

## Install it

Get system mail working first. Every access email goes out as Togavsu system mail. Set up SMTP under **Administrative > Notifications and mail**, or route system mail through the Email module.

From an admin sign-in, find **Client Portal** under **Administrative > Modules and marketplace** and install it. The other route is this repository's release page: download `client-portal.signed.json` and upload it with **Install from a file**. Togavsu runs a package only when its signature matches a key the firm trusts.

Sixteen permissions are required, each with its reason on the install screen. Two are optional: `views:lawpay-docuseal.signature_requests:read` (hides documents waiting for the client's signature when turned down) and `views:intake.detail_requests:read` (hides pending intake follow-up alerts on the Dashboard when turned down).

The card's settings, with their defaults:

| Setting | Default |
| --- | --- |
| Largest client upload in MB | 250 |
| Client upload MB per matter per 24 hours | 2048 |
| Client uploads per matter per 24 hours | 100 |
| Client uploads per client per 5 minutes | 90 |
| Longest message in characters | 10000 |
| Email the client when staff send a message | on |
| Dashboard welcome text for clients | empty |

Every nightly backup holds the messages, read receipts, and each client's chosen matter.

### If you remove it

To remove the portal, type `client-portal` under **Remove** on its card. Its records stay, locked for a reinstall, unless you pick **Delete data**; then Togavsu makes a fresh backup and erases them. Shared documents and client uploads belong to the matters and stay put.

## Give a client access

Open the matter's **Portal access** panel. Each client party is listed with their portal status.

- **Send portal access** creates the client's sign-in if they have none and emails a one-time temporary password with the sign-in address. The panel then reads "Sent to" with the address, or "Not sent" when the email failed.
- **Temporary password** sets a new one and shows it to you once, to read to the client by phone. Their old sessions end.
- **Turn off** blocks the client from signing in until someone presses **Turn on**. The contact and the matters stay as they were.

After **Send portal access** or **Temporary password**, the client has to set a new password at the next sign-in. A person who also has a staff sign-in can't get portal access here.

A client who can see a matter they aren't a party on, or another client's files, has found a security hole. Report it privately through Togavsu's [SECURITY.md](https://github.com/CharitonMedia/togavsu/blob/main/SECURITY.md). Other bugs go on the [issue tracker](https://github.com/CharitonMedia/togavsu-client-portal/issues), with client names and message text taken out.

## Message clients

**Communications > Messages** is the firm-wide inbox. The count beside it is unread client messages on matters you can see. A conversation can start only on an open matter, with one client contact. There are no text messages, and the portal's emails to clients go out as Togavsu system mail.

- **Attach** shares a document already on the matter with the client and writes a "sent to client" line on the timeline.
- When staff write, the client gets an email saying a message is waiting, with a portal link and none of the message text. A setting turns that email off.
- A client message or upload sends the matter team a notification.
- "Read" shows under your message once the client opens the conversation.
- **Retract** pulls back your own message; the client sees "Message removed" in its place.

### Bring over messages from an old portal

An admin can bring over what clients had in the portal the firm used before, through `importHistory` in the module's API (`POST /api/history`): each conversation with its real dates, authors, read marks and attachments, and the day each shared document reached the client. Give each client portal access first, because a message belongs to a person's sign-in. Nobody is emailed or notified, no document's sharing changes, and the same history sent twice adds nothing.

Sent messages can't be edited; staff can't remove a client's message either.

**Archive** drops a conversation out of the inbox and leaves it readable. After **Close**, neither side can add to it.

Staff also get a **Client messages** home-screen widget and **Quick create > New message**.

## Uploads

The portal reads each file to learn its real type. An executable renamed to `.pdf` is refused. Accepted types: PDF, JPEG, PNG, HEIC, Word (DOC and DOCX), Excel (XLS and XLSX), TXT, and CSV. A refused upload leaves no file behind. The size and count limits are settings; the table under **Install it** has the defaults.

## Phone numbers

Clients can enter international numbers with a leading `+`. When the firm's mailing address is in the United States, a US number such as `(202) 555-0105` is saved as `+12025550105`. Elsewhere the client types the country code. A seven-digit number needs its area code.

## Working on the code

[docs/SPEC.md](docs/SPEC.md) is the full specification. An agent holding a user's context token calls the same actions the pages use, under `/m/client-portal/api/`, and gets that user's access. `/m/client-portal/api/openapi.json` lists the calls.

```sh
gofmt -l .
go vet ./...
TOGAVSU_TEST_DATABASE_URL=postgres://postgres:pg@127.0.0.1:5432/postgres?sslmode=disable go test -race ./...
docker build -t togavsu-client-portal .
```

`internal/dbtest` builds a `togavsu_client_portal` database and a module login the way the core provisions one; `internal/acceptance` runs against the real core through coretest. The [module kit's testing section](https://github.com/CharitonMedia/togavsu/blob/main/docs/modules/MODULE-KIT.md#testing-with-coretest) covers the database URL. The upload tests also run the served upload script under Node.js.

To check the client pages at phone and desktop widths in headless Chrome:

```sh
PORTAL_PHONE_FIXTURES=/tmp/portal-phone.json go test -timeout 0 ./internal/portal -run '^TestClientPhonePages$' -count=1
node internal/portal/testdata/phone.cjs /tmp/portal-phone.json /path/to/chrome-headless-shell
```

`go run ./cmd/client-portal package -key signing.key -out client-portal.signed.json` prints the key id beside the public key it signed with. Seed files are covered in the [module kit](https://github.com/CharitonMedia/togavsu/blob/main/docs/modules/MODULE-KIT.md#cmdtogavsu-module).
