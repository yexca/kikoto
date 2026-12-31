-- The DLsite genre id of each tag of a card, as a JSON array in the order of
-- tags_json with 0 for a tag without one, so a card names its tags in the
-- viewer's language and a source tab's search finds them by any known name.
-- NULL means the card was stored before cards kept ids. Such cards count as
-- not folded yet: the background fold after startup links their tag names to
-- the genre ids the library has learned.
ALTER TABLE code_card ADD COLUMN genre_ids_json TEXT;

UPDATE code_card SET search_title = NULL
WHERE status = 'found' AND tags_json <> '[]' AND search_title IS NOT NULL;
