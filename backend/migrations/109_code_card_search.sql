-- The folded search text of a card, so a source tab's search can match a
-- card's title, circle, tags, and voice actors the way the library's search
-- matches a work's: search_title and search_circle hold the folded value,
-- search_tags and search_voices every folded name joined by a newline, which
-- folding removes from a needle, so a needle never matches across two names.
-- NULL means the card is not folded yet: the server folds such cards in the
-- background after it starts, and every card it stores afterwards is folded.
ALTER TABLE code_card ADD COLUMN search_title TEXT;
ALTER TABLE code_card ADD COLUMN search_circle TEXT;
ALTER TABLE code_card ADD COLUMN search_tags TEXT;
ALTER TABLE code_card ADD COLUMN search_voices TEXT;

CREATE INDEX code_card_unfolded ON code_card(primary_code) WHERE search_title IS NULL;
