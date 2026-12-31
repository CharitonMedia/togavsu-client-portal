-- History brought over from the portal a firm used before (POST /api/history).
-- history_sources names the old record behind each thread and message, so the same
-- history sent again adds nothing. document_history keeps the day a document reached
-- the client and whether the client sent it, which the core's file record holds only
-- as the day it was loaded.
CREATE TABLE history_sources (
  kind TEXT NOT NULL CHECK (kind IN ('thread', 'message')),
  source_id TEXT NOT NULL,
  record_id TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  PRIMARY KEY (kind, source_id)
);

CREATE TABLE document_history (
  file_id TEXT PRIMARY KEY REFERENCES core.files (id) ON DELETE RESTRICT,
  added_at BIGINT NOT NULL,
  from_client BOOLEAN NOT NULL,
  created_at BIGINT NOT NULL
);
