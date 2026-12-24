# Proposed module assignment: Client Portal single document-share control

Task ID: `b3-remedial-client-portal-share`.

Planning only. No product code until the exact task contract is locked and approved.

## Scope

Align portal attachment handling with the core per-document Share with Client switch. An explicit staff send/attach action is a share action; no second `AttorneyOnly` veto.

## Acceptance

1. A staff user selecting a matter document to send as a portal attachment explicitly sets/uses `shared_with_client=true` on that document; the same single switch is shown in core.
2. Portal reads only files whose core Share with Client state is ON for the correct client; `AttorneyOnly` cannot veto an explicit share.
3. Turning the core switch OFF removes the document from portal listings and denies direct retrieval; existing conversation messages remain readable, but a revoked attachment is no longer downloadable.
4. A wrong-client, unshared or revoked file is refused. No matter-wide wall and no second staff-facing sharing control.
5. Synthetic integration tests cover send, read, revoke, wrong-client and direct URL cases against the real core file API.

## Non-goals

No portal conversation redesign, portal credential migration, live client data, release publication or deployment.
