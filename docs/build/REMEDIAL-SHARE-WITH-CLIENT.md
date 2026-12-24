# Client Portal single document-share control

Task ID: `b3-remedial-client-portal-share`. Criteria: MOD-CPT-04 to MOD-CPT-08 in `docs/SPEC.md` section 8.

## What changed

The core's per-document Share with Client switch (`shared_with_client`) is the portal's one sharing control. The core change is togavsu #408; `go.mod` pins a core main commit that has it.

- The portal no longer reads `attorney_only`. It was a second veto in four places: the client's document list, the document view, the attachment check, and the staff attachment picker.
- A staff attachment is the explicit share: it turns the core's switch on with `PATCH /api/v1/files/{id}`, for an attorney-only file too, and leaves `attorney_only` alone.
- Turning the switch off in the core takes the file out of the client's documents and zip, and the view and direct download answer 404. The message stays readable; the attachment drops out of the client's view of it. The `message_attachments` row is kept and the firm still sees it.
- The fake core follows the core's rule: a client reads a file by `shared_with_client` alone.

## Tests

- `internal/acceptance/share_pg_test.go`: send, read, revoke, wrong client and direct URL on the real composed core.
- `internal/portal/share_test.go`: the same cases on the fake core.
- The attorney-only fixture file is now unshared, so the older criteria that expect it hidden from the client still hold.

## Not in this work

No portal conversation redesign, portal credential migration, live client data, release publication or deployment. `.github/workflows/release.yml` still names a core commit from before togavsu #408; it has to move before the next release is cut.

## Before release

A file already marked both attorney-only and shared becomes visible to its matter's client, as togavsu #408 states. No data migration is part of this work.
