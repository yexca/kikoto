-- The directory tree an OpenList source's index has read. A row says only
-- what one listing of the source found: it never creates a work, never
-- records source presence, and is deleted with its source.

-- A folder in scope that is not a work folder, the root (depth 0) included.
-- status is pending (not listed yet, or needs listing again), listed, or
-- failed with an error_kind. dir_count and work_count are the folder's direct
-- child folders in scope and direct work folders as last listed.
CREATE TABLE openlist_index_dir (
  file_source_id INTEGER NOT NULL REFERENCES file_source(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  parent_path TEXT,
  depth INTEGER NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  error_kind TEXT,
  listed_at TEXT,
  attempted_at TEXT,
  dir_count INTEGER NOT NULL DEFAULT 0,
  work_count INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (file_source_id, path)
);

CREATE INDEX openlist_index_dir_parent ON openlist_index_dir(file_source_id, parent_path);
CREATE INDEX openlist_index_dir_status ON openlist_index_dir(file_source_id, status, depth);

-- A work folder: a folder whose name carries a catalog code. It is a leaf;
-- nothing below it is listed. remote_id is the id the source's works are
-- addressed by, derived from the code.
CREATE TABLE openlist_index_work (
  file_source_id INTEGER NOT NULL REFERENCES file_source(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  parent_path TEXT NOT NULL,
  code TEXT NOT NULL,
  name TEXT NOT NULL,
  modified_at TEXT,
  remote_id INTEGER NOT NULL,
  PRIMARY KEY (file_source_id, path)
);

CREATE INDEX openlist_index_work_code ON openlist_index_work(file_source_id, code, path);
CREATE INDEX openlist_index_work_remote_id ON openlist_index_work(file_source_id, remote_id);
CREATE INDEX openlist_index_work_parent ON openlist_index_work(file_source_id, parent_path, name);

-- One row per indexed source. scope_key fingerprints the address, username,
-- and root folder the rows were read under; scan_depth is the folder depth
-- they were read to. run_* describe a run that started and has not ended, so
-- one cut short by a shutdown resumes on the next start. pending_check_reason
-- holds the source change whose work check waits for the index to be complete.
CREATE TABLE openlist_index_state (
  file_source_id INTEGER PRIMARY KEY REFERENCES file_source(id) ON DELETE CASCADE,
  scope_key TEXT NOT NULL,
  scan_depth INTEGER NOT NULL,
  last_complete_at TEXT,
  last_attempt_at TEXT,
  last_status TEXT NOT NULL DEFAULT 'never',
  stop_reason TEXT,
  refresh_accepted INTEGER,
  pending_check_reason TEXT,
  run_kind TEXT,
  run_path TEXT,
  run_recursive INTEGER NOT NULL DEFAULT 0,
  run_started_at TEXT
);
