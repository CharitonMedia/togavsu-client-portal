-- The published view, over a table the acceptance test fills.
CREATE TABLE detail_requests_rows (
  request_id TEXT PRIMARY KEY,
  matter_id TEXT NOT NULL REFERENCES core.matters (id) ON DELETE RESTRICT,
  send_id TEXT NOT NULL DEFAULT '',
  contact_id TEXT NOT NULL REFERENCES core.contacts (id) ON DELETE RESTRICT,
  form_title TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  requested_at BIGINT NOT NULL DEFAULT 0
);

CREATE VIEW detail_requests AS SELECT * FROM detail_requests_rows;
