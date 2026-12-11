# Togavsu Client Portal

A client signs in at the same Togavsu sign-in page your staff use and sees only the matters where they're a client party, newest first. Their sign-in is an ordinary Togavsu client account that staff create from the matter. Nothing in the module connects to the internet.

## The client's five tabs

- **Dashboard**: new documents, unread messages, the balance due on sent invoices, their own trust balance with any replenishment request, their next appointment, their payment plans, and autopay when it's on. Admins can add welcome text.
- **Documents**: files staff shared with the client. A client downloads one at a time, or all of them as a zip with **Download all**, and uploads files to a matter.
- **Invoices**: only sent, viewed, and paid invoices. Opening one marks it viewed.
- **Messages**: conversations with the firm, one matter each.
- **Account**: contact details, trust activity, and a link to change the password. Togavsu keeps the history of every contact change.

A client with several matters picks one before an upload, a new message, a payment, or a deposit, and the portal remembers the pick.

A closed matter stays visible for 14 days by default. After that the client sees "access ended" with the firm's phone and email. Change the days at **Administrative > Security > Client Access After a Matter Closes**; reopening the matter restores access.

Discovery, questionnaires, and Zoom meetings come from their own modules, which add their own client tabs.

### Pay and Make a deposit

**Pay** on an invoice with a balance due, and **Make a deposit** on the Dashboard and Account tabs, open Togavsu's own LawPay page (`/portal/pay`) for the active matter, with the trust replenishment request when there is one. The page sends the client back to the portal when they're done. The money goes into the client's trust on that matter, and staff apply it to the invoice from the matter's billing.

Both buttons show only when the core says the matter can take a deposit (`GET /api/v1/matters/{id}/payability`), which needs **Administrative > Payments** set up. Listing invoices never calls the core's per-invoice payability check, because that check marks a sent invoice viewed.

### Payment plans and autopay

The Dashboard's **Payment plans** card lists the client's offered and running plans on the active matter, or on every matter when none is picked, each with its schedule and the next date and amount. An offered plan links **Review and authorize** to Togavsu's plan page (`/portal/plans/{id}`), and a running plan links **Update card or bank account** to its payment method page (`/portal/plans/{id}/method`). The portal asks the core for both addresses and keeps no plan of its own. The card shows every plan the core lists for the client, whichever processor runs it. A plan stays on the processor it was made with, so a LawPay plan keeps running, and keeps showing, after the firm picks another processor. When the core gives the portal no plan list (for example, when `payments:read` is turned down), the card is hidden and every other page works.

When a client ticked the autopay box on Togavsu's pay page, the Dashboard says, for example, "Autopay is on, up to $5,000 per invoice", with the cap the client agreed to and the invoice charges still scheduled. **Turn off autopay** asks the core to stop it as that client, and the core cancels the charges still scheduled with the processor that holds them (LawPay or a payment module). The autopay charges the card or bank account the client paid with. If the processor doesn't confirm the cancel, autopay stays on and the page says so, naming the processor. The portal has no autopay form of its own: the box is on the pay page.

### Sign needs the LawPay and DocuSeal module

The **Sign** button comes from the [LawPay and DocuSeal module](https://github.com/CharitonMedia/togavsu-lawpay-docuseal)'s `signature_requests` view. Without that module, or with its optional permission under **Install it** turned down, Sign stays hidden and the rest of the portal works.

## Install it

Get system mail working first. Every access email goes out as Togavsu system mail. Set up SMTP under **Administrative > Notifications and mail**, or route system mail through the Email module.

From an admin sign-in, find **Client Portal** under **Administrative > Modules and marketplace** and install it. The other route is this repository's release page: download `client-portal.signed.json` and upload it with **Install from a file**. Togavsu runs a package only when its signature matches a key the firm trusts.

Sixteen permissions are required, each with its reason on the install screen. Three are optional. Without `views:lawpay-docuseal.signature_requests:read`, the portal hides documents waiting for the client's signature. Without `payments:read`, the Dashboard shows no payment plans or autopay. Without `payments:write`, **Turn off autopay** tells the client to call the firm.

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

**Communications > Messages** is the firm-wide inbox. The count beside it is unread client messages on matters you can see. A conversation can start only on an open matter, with one client contact. Texting is a separate module. Portal messages stay the secure channel, and the portal's emails to clients go out as Togavsu system mail.

- **Attach** shares a document already on the matter with the client and writes a "sent to client" line on the timeline.
- When staff write, the client gets an email saying a message is waiting, with a portal link and none of the message text. A setting turns that email off.
- A client message or upload sends the matter team a notification.
- "Read" shows under your message once the client opens the conversation.
- **Retract** pulls back your own message; the client sees "Message removed" in its place.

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
