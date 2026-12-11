-- What DLsite says about a catalog code, kept only to describe the code on a
-- card where no work does, such as a work folder an OpenList source lists. A
-- row never creates a work, never records source presence, and is not a
-- metadata snapshot: metadata sync ignores it, and an administrator may
-- delete every row at any time.
--
-- status is found, or not_found when DLsite lists no product for the code, so
-- the code is not requested again. cover_cached says the card fill saved the
-- product cover into the cover cache, which cleanup removes again for a code
-- that still has no work.
CREATE TABLE code_card (
  primary_code TEXT PRIMARY KEY,
  status TEXT NOT NULL CHECK (status IN ('found', 'not_found')),
  title TEXT NOT NULL DEFAULT '',
  circle TEXT NOT NULL DEFAULT '',
  release_date TEXT NOT NULL DEFAULT '',
  age_rating TEXT NOT NULL DEFAULT '',
  tags_json TEXT NOT NULL DEFAULT '[]',
  voice_actors_json TEXT NOT NULL DEFAULT '[]',
  rating REAL,
  rating_count INTEGER,
  sales INTEGER,
  price INTEGER,
  cover_cached INTEGER NOT NULL DEFAULT 0,
  fetched_at TEXT NOT NULL
);
