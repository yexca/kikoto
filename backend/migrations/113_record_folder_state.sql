-- A viewer's marks on a record folder, as record_asset_state keeps them for a
-- file. A forgotten folder drops its rows, and the index on the folder keeps
-- that check from scanning the table once per folder.
CREATE TABLE record_folder_state (
  user_id INTEGER NOT NULL REFERENCES user_account(id) ON DELETE CASCADE,
  folder_id INTEGER NOT NULL REFERENCES record_folder(id) ON DELETE CASCADE,
  favorite INTEGER NOT NULL DEFAULT 0 CHECK(favorite IN (0, 1)),
  updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY(user_id, folder_id)
);

CREATE INDEX idx_record_folder_state_folder ON record_folder_state(folder_id);
