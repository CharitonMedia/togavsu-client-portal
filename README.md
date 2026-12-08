# Togavsu Client Portal

This module connects only to the Togavsu core and makes no direct connections to outside services.

The Client Portal module gives a firm's clients their own screens in Togavsu, and gives
staff a Messages inbox and a Portal access panel. Author Chariton Media, listed free,
license "Same as Togavsu" (see LICENSE). The full specification is in
[docs/SPEC.md](docs/SPEC.md), copied from the core repository.

## What it does

- **Client pages** (tabs with `placement: client`, home tab `home`): Dashboard (new
  documents, unread messages, balance due, trust balance, an active replenishment
  request, the next appointment), Documents (shared files, view, download, Download all
  as a zip, uploads), Invoices (sent, viewed and paid only), Messages and Account
  (contact details with history kept by the core, trust activity, a Change password
  link). A client with several matters picks one before any upload, new message, Pay or
  deposit, and the choice is remembered.
- **Staff**: the Messages inbox and sidebar badge, the matter screen's Messages tab,
  the dashboard widget, a quick-create New message, message search, and the Portal
  access matter item (send portal access, temporary password, turn off and on).
- **Messages**: threads scoped to one matter and one client contact; attachments that
  share the file with the client and write a "sent to client" timeline row; read
  receipts; archive and close; staff can retract their own messages. A staff message
  emails the client a portal link (never the body); a client message notifies the
  matter team.
- **Uploads**: content-sniffed types (PDF, Word, Excel, text, images, HEIC), at most
  `upload_max_file_mb` per file, 100 files or 2 GB per matter in 24 hours, 90 uploads
  per client in 5 minutes. A refused upload leaves no file record.
- **Payments** go through Togavsu's own LawPay page (`/portal/pay`). Pay on an open
  invoice and Make a deposit open it for the active matter, with the trust replenishment
  request when there is one, and it sends the client back to the portal. Money goes to
  trust and staff apply it from the matter's billing. The controls show only when the
  core says the matter can take a deposit (`GET /api/v1/matters/{id}/payability`, set
  up in Administrative > Payments). Listing invoices never calls the core's invoice
  payability, which would mark a sent invoice viewed.
- **Signing** comes from the lawpay-docuseal module's `signature_requests` view. When
  that module is missing or its scope is declined, no Sign control shows and every page
  still works.
- **Agents**: every page action has a JSON endpoint under `/api/`, listed at
  `/api/openapi.json`.

The module keeps no user, password or session. Every request carries the core's
context token (the frame's `?context=`, a `context` form field, or the
`X-Togavsu-Context-Token` header), which the module verifies with the core; every core
call goes out with the module's token plus that context token, so the core's walls,
roles and attorney-only rules decide what each viewer sees. Its own tables live in
`mod_client_portal` and reach core records only through `ON DELETE RESTRICT` keys.

The header matter picker has a visible Go button. Retract in a staff thread opens an
in-page confirmation; Confirm removes the message, and Cancel returns to the thread.
Both flows work without scripts or browser modals inside the core's sandbox.

Account accepts international phone numbers with a leading `+`. For a firm whose
mailing address ends in US/USA/United States or a US state and ZIP, common US phone
formats (including `202-555-0105` and `(202) 555-0105`) become `+12025550105`.
Otherwise, enter the country code explicitly. Seven-digit numbers need an area code.
Validation errors name the affected contact field and keep the submitted values.
The self-contact API uses `address` for mailing details. Empty optional fields that
were already absent are omitted from the PATCH. Clearing an existing phone sends
`phone: ""`; cores that still reject empty phones need a self-contact service change
to end-date the old primary phone and audit the removal. Until then, the form reports
that the phone could not be removed.

## Layout

```
cmd/client-portal/          serve and package subcommands
package.go                  embedded package files; Pending, Installable, Archive, Build, SignFile (pkg/modulekit)
package/togavsu-module.yaml the manifest
package/migrations/         0001_messages.sql, 0002_portal_state.sql
package/pending.yaml        the parts that wait on a core change, each with its CORE item; never ships
internal/portal/            the server: pages, JSON endpoints, templates, static files
internal/coreapi/           the core API client
internal/acceptance/        the acceptance suite on the real core (pkg/modulekit/coretest)
internal/fakecore/          an in-memory fake core for the fast suite
internal/dbtest/            test database setup for the fake-core suite
```

The module requires the core module (`github.com/CharitonMedia/togavsu`) for the public
module kit, and no dependency the core's go.mod doesn't pin.

## Build, test and package

```sh
gofmt -l .
go vet ./...
TOGAVSU_TEST_DATABASE_URL=postgres://postgres:pg@127.0.0.1:5432/postgres?sslmode=disable go test -race ./...
docker build -t togavsu-client-portal .
```

`TOGAVSU_TEST_DATABASE_URL` is a Postgres superuser URL. Without it the database tests
skip, except under CI, where they fail. Two suites use it:

- `internal/acceptance` installs the signed package on the real composed core
  (`pkg/modulekit/coretest`: trusted key, install, approval of every permission), serves
  the module in process with the token and database login the core handed over, and
  drives MOD-POR-01 to 35 through the core's API, frames, access rules and database.
  coretest makes and removes its own database and roles per test. A criterion that needs
  a module-core item the core main lacks is written in full and skips naming the item
  (`needs CORE-NN`), so the suite turns green criterion by criterion as module-core
  lands. The suite installs the package the package command builds: the pending parts
  the pinned core refuses held back (see Packaging and signing). Its lawpay-docuseal
  fixture publishes only the `signature_requests` view and the sign tab.
- `internal/portal` runs every criterion against `internal/fakecore`, which serves the
  core API operations the module calls, including the module-core items, with the
  core's access rules. It creates a database named `togavsu_client_portal` and a role
  `togavsu_client_portal_mod`, and drops both when each test ends.

The portal tests also use Node.js (standard library only) to execute the served upload
script, checking empty selection feedback, recovery and per-file success and failure.
To check the rendered client pages in a sandboxed frame at 360 and 960 pixels, with
ordinary and long content, provide a Chrome or Chromium headless executable:

```sh
PORTAL_PHONE_FIXTURES=/tmp/portal-phone.json go test -timeout 0 ./internal/portal -run '^TestClientPhonePages$' -count=1
node internal/portal/testdata/phone.cjs /tmp/portal-phone.json /path/to/chrome-headless-shell
```

This browser check also uses real click and Enter input to check empty uploads. It
serves synthetic handler responses on a temporary loopback port; it uses no install.

The root package's tests run the core's checks on the package and the source; see
Packaging and signing for the package tests. `TestSourcePassesCoreSettingsCheck` runs
`modulekit.CheckSource`, the core's settings source check (no environment reads, no
numeric configuration literals outside settings). Fixed numbers in the source are
spelled as arithmetic, as the core's matter-clock does, so the check can tell them from
tunables.

## Packaging and signing

The package directory is the full package: the manifest and migrations as the SPEC
defines them, including the fields and scopes that wait on core items, plus
`package/pending.yaml`. Each pending entry names one part (a manifest field path or a
scope), the CORE item it waits on and one line on what it does. The pinned core accepts
every part today, so the list is empty. Pending paths name the manifest as written; an
entry `tabs[placement=client]` would select every client tab wherever it sits in `tabs`.

```sh
go run ./cmd/client-portal package -key signing.key -out client-portal.signed.json
# or, with the core's command:
go run github.com/CharitonMedia/togavsu/cmd/togavsu-module package -installable -dir package -key signing.key -out client-portal.signed.json
```

The key file holds a base64 Ed25519 seed; keep the release key out of the repository.
`package` builds with `modulekit.BuildInstallable`: it holds back each pending part the
pinned core refuses, keeps each one the core accepts, prints one stderr line per held
part with its CORE item (and one per entry that held nothing back), refuses to sign
when the core refuses anything `pending.yaml` doesn't cover, writes the signed package
file and prints the public key for the admin to add as a trusted signing key. When a
CORE item lands its parts ship without any edit; delete its entries then.
`go run github.com/CharitonMedia/togavsu/cmd/togavsu-module check -installable package`
runs the same check without signing, as CI does. The manifest's image digest is a
placeholder that the release workflow pins.

`TestBuildSignsWhatThePinnedCoreInstalls` builds and signs with a key made at test time,
verifies the signed file and runs `modulekit.CheckAll` and `modulekit.Check` on the
files it carries, which must show no refusals and no `pending.yaml`. It fails when Build
errors with that key, when an entry holds nothing back (the core accepts that part now:
delete the entry) and, through Build, when the core refuses a part no entry covers.
`TestFullPackageRefusedOnlyForPendingParts` checks every refusal of the full package is
answered by a held part, and `TestBuildRefusesWhatPendingDoesNotName` that an unlisted
refusal stops the build.

## Core requirements

The manifest and the server use items of the core's module API update
(docs/modules/CORE-CHANGES.md in the core repository): CORE-01 service calls, CORE-03
module notifications, CORE-04 module mail, CORE-05 system mail routing, CORE-08 sidebar
badges, CORE-09 the frame bridge, CORE-10 client tabs and `client_home`, CORE-11 to
CORE-16 client reads and writes, CORE-18 firm profile and CORE-19 user directory. The
module installs on a core that has them.
