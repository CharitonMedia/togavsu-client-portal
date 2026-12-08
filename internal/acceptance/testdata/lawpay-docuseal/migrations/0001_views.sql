-- The published view, over a table the test fills.
CREATE TABLE signature_requests_rows (
  signing_request_id TEXT PRIMARY KEY,
  file_id TEXT NOT NULL REFERENCES core.files (id) ON DELETE RESTRICT,
  matter_id TEXT NOT NULL REFERENCES core.matters (id) ON DELETE RESTRICT,
  signer_contact_id TEXT NOT NULL REFERENCES core.contacts (id) ON DELETE RESTRICT,
  status TEXT NOT NULL,
  sent_at BIGINT NOT NULL DEFAULT 0,
  expires_at BIGINT
);

CREATE VIEW signature_requests AS SELECT * FROM signature_requests_rows;
