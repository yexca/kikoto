-- Mirrors the work codes a DLTree index source lists. A row says only that
-- the source lists the code: it never creates a work, never records source
-- presence, and is keyed by the source and the normalized catalog code.

CREATE TABLE dltree_entry (
  file_source_id INTEGER NOT NULL REFERENCES file_source(id) ON DELETE CASCADE,
  code TEXT NOT NULL,
  title TEXT,
  circle TEXT,
  size_bytes INTEGER,
  changed_revision INTEGER NOT NULL,
  synced_at TEXT NOT NULL,
  PRIMARY KEY (file_source_id, code)
);

CREATE INDEX dltree_entry_code ON dltree_entry(code);

-- The last complete sync of each DLTree source. A failed sync updates only the
-- attempt fields, so the mirror keeps the last complete state.
CREATE TABLE dltree_sync_state (
  file_source_id INTEGER PRIMARY KEY REFERENCES file_source(id) ON DELETE CASCADE,
  revision INTEGER,
  last_success_at TEXT,
  last_attempt_at TEXT,
  last_status TEXT NOT NULL DEFAULT 'never',
  entry_count INTEGER NOT NULL DEFAULT 0,
  skipped_count INTEGER NOT NULL DEFAULT 0
);
