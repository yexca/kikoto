-- Stores the sign-in of a remote source apart from its settings, so the
-- settings the API returns never carry a password. One row per source; a
-- source without a row signs in as a guest.

CREATE TABLE file_source_credential (
  file_source_id INTEGER PRIMARY KEY REFERENCES file_source(id) ON DELETE CASCADE,
  username TEXT NOT NULL DEFAULT '',
  password TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
