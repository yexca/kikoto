package dltree

import (
	"context"
	"strings"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// PickCandidate is a listed code a recommendation may offer, with what its
// card, else its mirror, says.
type PickCandidate struct {
	Code        string
	Circle      string
	VoiceActors []string
	Tags        []string
	Rating      float64
	Sales       int
	Carded      bool
}

// Interests are folded names a pick candidate's circle, voice actors, or
// tags match: a circle or voice actor by the card's or the mirror's, a tag by
// the card's only, since a mirror has none.
type Interests struct {
	Circles, Voices, Tags []string
}

func (interests Interests) empty() bool {
	return len(interests.Circles)+len(interests.Voices)+len(interests.Tags) == 0
}

// nameMatch is the condition that a newline-joined folded column holds name.
func nameMatch(column string) string {
	return `instr(char(10) || COALESCE(` + column + `, '') || char(10), char(10) || ? || char(10)) > 0`
}

// interestCodes selects the codes whose mirror row (when mirrored) or found
// card (when carded) matches an interest: a circle by its folded name, which
// the mirror's index finds, a voice actor by one of its folded names, and a
// tag by the card's only, since a mirror has none. It may select codes that
// are not listed, and codes whose card says other than their mirror: a
// caller keeps the listed ones and reads what describes each.
func interestCodes(interests Interests, mirrored, carded bool) (string, []any) {
	parts, args := []string{}, []any{}
	if mirrored && len(interests.Circles) > 0 {
		parts = append(parts, `SELECT code FROM dltree_entry WHERE search_circle IN (`+sqlutil.Placeholders(len(interests.Circles))+`)`)
		for _, name := range interests.Circles {
			args = append(args, name)
		}
	}
	if mirrored && len(interests.Voices) > 0 {
		conditions := make([]string, len(interests.Voices))
		for index, name := range interests.Voices {
			conditions[index] = `instr(search_voices, ?) > 0`
			args = append(args, voiceNeedle(name))
		}
		parts = append(parts, `SELECT code FROM dltree_entry WHERE `+strings.Join(conditions, ` OR `))
	}
	if carded {
		conditions := []string{}
		if len(interests.Circles) > 0 {
			conditions = append(conditions, `search_circle IN (`+sqlutil.Placeholders(len(interests.Circles))+`)`)
			for _, name := range interests.Circles {
				args = append(args, name)
			}
		}
		for _, name := range interests.Voices {
			conditions = append(conditions, nameMatch("search_voices"))
			args = append(args, name)
		}
		for _, name := range interests.Tags {
			conditions = append(conditions, nameMatch("search_tags"))
			args = append(args, name)
		}
		if len(conditions) > 0 {
			parts = append(parts, `SELECT primary_code FROM code_card WHERE status = 'found' AND (`+strings.Join(conditions, ` OR `)+`)`)
		}
	}
	if len(parts) == 0 {
		return `SELECT NULL WHERE 0`, nil
	}
	return strings.Join(parts, ` UNION `), args
}

// MaxPickCandidates bounds the candidates one PickCandidates returns.
const MaxPickCandidates = 2000

// PickCandidates reads up to limit listed codes, other than exclude, that
// match an interest, best rated and best selling first, then newest code.
// Without interests it reads the codes whose card has a rating, the same way,
// or the newest codes when none has.
func (s *Store) PickCandidates(ctx context.Context, listed Listed, interests Interests, exclude []string, limit int) ([]PickCandidate, error) {
	limit = min(max(limit, 1), MaxPickCandidates)
	set := listed.FolderSet()
	where, whereArgs := []string{}, []any{}
	if len(exclude) > 0 {
		where = append(where, `folder.code NOT IN (`+sqlutil.Placeholders(len(exclude))+`)`)
		for _, code := range exclude {
			whereArgs = append(whereArgs, code)
		}
	}
	read := func(condition string, conditionArgs []any) ([]PickCandidate, error) {
		clauses := append(append([]string{}, where...), condition)
		args := append(append(append(append([]any{}, set.Args...), whereArgs...), conditionArgs...), limit)
		rows, err := s.db.QueryContext(ctx, `SELECT folder.code, COALESCE(NULLIF(card.circle, ''), folder.listed_circle),
				COALESCE(card.voice_actors_json, '[]'), COALESCE(card.tags_json, '[]'),
				COALESCE(card.rating, 0), COALESCE(card.sales, 0), card.primary_code IS NOT NULL,
				COALESCE((SELECT voices.voice_actors_json FROM dltree_entry AS voices
					WHERE voices.code = folder.code AND voices.voice_actors_json IS NOT NULL LIMIT 1), '[]')
			FROM (`+set.Query+`) AS folder
			LEFT JOIN code_card AS card ON card.primary_code = folder.code AND card.status = 'found'
			WHERE `+strings.Join(clauses, ` AND `)+`
			ORDER BY card.rating IS NULL, card.rating DESC, card.sales DESC, folder.code DESC
			LIMIT ?`, args...)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		candidates := []PickCandidate{}
		for rows.Next() {
			var candidate PickCandidate
			var cardVoices, tags, listedVoices string
			var sales int64
			if err := rows.Scan(&candidate.Code, &candidate.Circle, &cardVoices, &tags, &candidate.Rating, &sales, &candidate.Carded, &listedVoices); err != nil {
				return nil, err
			}
			candidate.Sales = int(sales)
			candidate.Tags = decodeVoices(tags)
			candidate.VoiceActors = decodeVoices(cardVoices)
			if len(candidate.VoiceActors) == 0 {
				candidate.VoiceActors = decodeVoices(listedVoices)
			}
			candidates = append(candidates, candidate)
		}
		return candidates, rows.Err()
	}
	if !interests.empty() {
		codes, codeArgs := interestCodes(interests, true, true)
		return read(`folder.code IN (`+codes+`)`, codeArgs)
	}
	candidates, err := read(`folder.code IN (SELECT primary_code FROM code_card WHERE status = 'found' AND rating IS NOT NULL)`, nil)
	if err != nil || len(candidates) > 0 {
		return candidates, err
	}
	return read(`1 = 1`, nil)
}

// InterestCodes is the listed codes that match an interest by their mirrored
// circle or voice actors, as a code set, for a card fill of what a
// recommendation could offer once described.
func InterestCodes(listed Listed, interests Interests) codecard.CodeSet {
	set := listed.FolderSet()
	codes, codeArgs := interestCodes(interests, true, false)
	return codecard.CodeSet{
		Query: `SELECT folder.code AS code FROM (` + set.Query + `) AS folder WHERE folder.code IN (` + codes + `)`,
		Args:  append(append([]any{}, set.Args...), codeArgs...),
	}
}

// InterestHits reads, of the codes InterestCodes selects that no card and no
// described work covers, how many there are and how many of the interests'
// circles and voice actors they match.
func (s *Store) InterestHits(ctx context.Context, listed Listed, interests Interests) (codes, entities int, err error) {
	set := listed.FolderSet()
	codeQuery, codeArgs := interestCodes(interests, true, false)
	// The matching codes are read first: the subquery's LIMIT keeps SQLite
	// from looking up a card and a work for every listed code.
	rows, err := s.db.QueryContext(ctx, `SELECT folder.fallback_circle, folder.fallback_voices
		FROM (SELECT * FROM (`+set.Query+`) AS listed WHERE listed.code IN (`+codeQuery+`) LIMIT -1) AS folder
		WHERE NOT EXISTS (SELECT 1 FROM code_card AS card WHERE card.primary_code = folder.code)
			AND NOT EXISTS (SELECT 1 FROM work INNER JOIN metadata_snapshot AS snapshot ON snapshot.work_id = work.id
				WHERE UPPER(work.primary_code) = UPPER(folder.code))`, append(append([]any{}, set.Args...), codeArgs...)...)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = rows.Close() }()
	circles, voices := map[string]bool{}, map[string]bool{}
	for _, name := range interests.Circles {
		circles[name] = false
	}
	for _, name := range interests.Voices {
		voices[name] = false
	}
	for rows.Next() {
		var circle, names string
		if err := rows.Scan(&circle, &names); err != nil {
			return 0, 0, err
		}
		codes++
		if _, ok := circles[circle]; ok {
			circles[circle] = true
		}
		for _, name := range strings.Split(names, "\n") {
			if _, ok := voices[name]; ok {
				voices[name] = true
			}
		}
	}
	for _, hit := range circles {
		if hit {
			entities++
		}
	}
	for _, hit := range voices {
		if hit {
			entities++
		}
	}
	return codes, entities, rows.Err()
}
