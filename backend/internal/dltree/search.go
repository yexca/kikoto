package dltree

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/yexca/kikoto/backend/internal/panicguard"
	"github.com/yexca/kikoto/backend/internal/searchtext"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// foldedEntry is an entry's search text in the form a code card keeps it
// (see searchtext.Fold): the folded title and circle, and every folded voice
// actor joined by a newline, which folding removes from a needle, so a needle
// never matches across two names. Unlike a card's, the voice actors also
// start and end with a newline, so a whole name is found by one instr of the
// name between newlines (see voiceNeedle).
type foldedEntry struct {
	title, circle, voices string
}

func foldEntry(title, circle string, voices []string) foldedEntry {
	folded := make([]string, 0, len(voices))
	for _, name := range voices {
		if value := searchtext.Fold(name); value != "" {
			folded = append(folded, value)
		}
	}
	joined := ""
	if len(folded) > 0 {
		joined = "\n" + strings.Join(folded, "\n") + "\n"
	}
	return foldedEntry{title: searchtext.Fold(title), circle: searchtext.Fold(circle), voices: joined}
}

// voiceNeedle is what instr finds in an entry's folded voice actors when one
// of them is the folded name.
func voiceNeedle(name string) string {
	return "\n" + name + "\n"
}

// foldBatch bounds the entries one FoldPending transaction folds, so the one
// database writer is never held for long.
const foldBatch = 500

// FoldPending folds the search text of every entry stored before entries
// kept one, in batches, and returns how many it folded. An entry not folded
// yet matches no circle or voice actor search and joins no circle group. It
// runs ahead of the search index worker, so a panic is an error.
func FoldPending(ctx context.Context, db *sqlutil.DB) (total int, err error) {
	defer panicguard.Recover("fold dltree search text", &err)
	for {
		folded, err := foldPendingEntries(ctx, db)
		total += folded
		if err != nil || folded < foldBatch {
			return total, err
		}
	}
}

// foldPendingEntries folds one batch of mirror rows, as codecard folds its
// cards.
func foldPendingEntries(ctx context.Context, db *sqlutil.DB) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT file_source_id, code, COALESCE(title, ''), COALESCE(circle, ''), COALESCE(voice_actors_json, '[]')
		FROM dltree_entry WHERE search_title IS NULL ORDER BY file_source_id, code LIMIT ?`, foldBatch)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	type pending struct {
		sourceID int64
		code     string
		folded   foldedEntry
	}
	batch := []pending{}
	for rows.Next() {
		var item pending
		var title, circle, voicesJSON string
		if err := rows.Scan(&item.sourceID, &item.code, &title, &circle, &voicesJSON); err != nil {
			_ = rows.Close()
			return 0, err
		}
		item.folded = foldEntry(title, circle, decodeVoices(voicesJSON))
		batch = append(batch, item)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(batch) == 0 {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	codes := make([]string, 0, len(batch))
	for _, item := range batch {
		codes = append(codes, item.code)
		if _, err := tx.ExecContext(ctx, `UPDATE dltree_entry SET search_title = ?, search_circle = ?, search_voices = ?
			WHERE file_source_id = ? AND code = ? AND search_title IS NULL`,
			item.folded.title, item.folded.circle, item.folded.voices, item.sourceID, item.code); err != nil {
			return 0, err
		}
	}
	if err := mergeCodes(ctx, tx, codes); err != nil {
		return 0, err
	}
	return len(batch), tx.Commit()
}

func decodeVoices(raw string) []string {
	names := []string{}
	if err := json.Unmarshal([]byte(raw), &names); err != nil || names == nil {
		return []string{}
	}
	return names
}
