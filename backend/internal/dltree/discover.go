package dltree

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workcode"
)

// Discovery reads the mirrors as one list of listed works: a code an enabled
// DLTree source lists, once, however many sources list it. Nothing here
// creates a work or a card; a listed code is described by the work that has
// it, else its code card, else what the mirror holds (see codecard.Browse).

// Ownership filters. Unowned keeps the codes with no work that plays: no
// available local, cached, or remote location and no available source
// presence. Remote also keeps the codes only a remote source plays. All keeps
// every listed code.
const (
	OwnershipUnowned = "unowned"
	OwnershipRemote  = "remote"
	OwnershipAll     = "all"
)

// What a work's code is owned as.
const (
	OwnedLocal  = "local"
	OwnedRemote = "remote"
	OwnedNone   = "none"
)

// localCodesSQL selects the codes of works with an available local or cached
// file; remoteCodesSQL the codes of works a remote source plays, through a
// tracked remote location or an available presence on an enabled source.
// Each is a plain selection, so `code IN (...)` reads it once per statement.
const (
	localCodesSQL = `SELECT UPPER(owned_work.primary_code) AS code FROM work AS owned_work
		INNER JOIN media_item AS owned_item ON owned_item.work_id = owned_work.id
		INNER JOIN media_file_location AS owned_location ON owned_location.media_item_id = owned_item.id
		WHERE owned_location.availability = 'available' AND owned_location.location_type IN ('local', 'cache')`
	remoteCodesSQL = `SELECT UPPER(owned_work.primary_code) AS code FROM work AS owned_work
		INNER JOIN media_item AS owned_item ON owned_item.work_id = owned_work.id
		INNER JOIN media_file_location AS owned_location ON owned_location.media_item_id = owned_item.id
		WHERE owned_location.availability = 'available' AND owned_location.location_type IN ('remote_stream', 'remote_download')
		UNION SELECT UPPER(owned_work.primary_code) FROM work AS owned_work
		INNER JOIN work_source_presence AS owned_presence ON owned_presence.work_id = owned_work.id
		INNER JOIN file_source AS owned_source ON owned_source.id = owned_presence.file_source_id AND owned_source.enabled = 1
		WHERE owned_presence.presence_type = 'source' AND owned_presence.availability = 'available'`
)

// NormalizeOwnership returns a known ownership filter, unowned by default.
func NormalizeOwnership(value string) string {
	switch value {
	case OwnershipRemote, OwnershipAll:
		return value
	}
	return OwnershipUnowned
}

// Listed selects listed codes.
type Listed struct {
	// SourceID limits the codes to one enabled source; 0 reads every enabled
	// source.
	SourceID int64
	// AnyState also reads the source SourceID names while it is disabled, as
	// its own card fill does.
	AnyState  bool
	Ownership string
	// Types keeps the codes a source lists with one of these work types.
	Types []string
	// Where and WhereArgs add a condition on each code's row, as entry: the
	// source's mirror row when SourceID names one, else the code's merged row
	// in dltree_listed, which has the mirror's columns code, title, circle,
	// added_at, sale_date, and work_type.
	Where     string
	WhereArgs []any
}

// FolderSet is the listed codes as a codecard folder set: one row per code,
// named by its mirrored title, with modified_at the time a sync added it, or
// "" when any source lists it since its mirror was built, and the mirror's
// folded title, circle, and voice actors and its sale date as the fallback a
// browse reads for a code nothing else describes. It also carries the
// mirror's circle as listed_circle and its work type as work_type.
//
// Without a source it reads dltree_listed, where the triggers keep each
// code's rows of every enabled source merged, so several sources that list
// the same codes cost no more than one.
func (listed Listed) FolderSet() codecard.FolderSet {
	where, args := listed.conditions()
	table := "dltree_listed AS entry"
	if listed.SourceID > 0 {
		table = "dltree_entry AS entry INNER JOIN file_source AS source ON source.id = entry.file_source_id"
	}
	query := `SELECT entry.code AS code,
			COALESCE(entry.title, '') AS name,
			'' AS path,
			COALESCE(entry.added_at, '') AS modified_at,
			COALESCE(entry.search_title, '') AS fallback_title,
			COALESCE(entry.search_circle, '') AS fallback_circle,
			COALESCE(entry.search_voices, '') AS fallback_voices,
			COALESCE(entry.sale_date, '') AS fallback_release,
			COALESCE(entry.circle, '') AS listed_circle,
			COALESCE(entry.work_type, '') AS work_type
		FROM ` + table
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, " AND ")
	}
	return codecard.FolderSet{Query: query, Args: args, Fallback: true}
}

// conditions are the conditions on a code's row, as entry, that keep the
// codes listed selects, and their arguments.
func (listed Listed) conditions() ([]string, []any) {
	where, args := []string{}, []any{}
	if listed.SourceID > 0 {
		where = append(where, "source.source_type = ?", "entry.file_source_id = ?")
		args = append(args, filesource.TypeDLTree, listed.SourceID)
		if !listed.AnyState {
			where = append(where, "source.enabled = 1")
		}
	}
	switch NormalizeOwnership(listed.Ownership) {
	case OwnershipUnowned:
		where = append(where, "entry.code NOT IN ("+localCodesSQL+")", "entry.code NOT IN ("+remoteCodesSQL+")")
	case OwnershipRemote:
		where = append(where, "entry.code NOT IN ("+localCodesSQL+")")
	}
	if len(listed.Types) > 0 {
		where = append(where, "entry.work_type IN ("+sqlutil.Placeholders(len(listed.Types))+")")
		for _, kind := range listed.Types {
			args = append(args, kind)
		}
	}
	if listed.Where != "" {
		where = append(where, "("+listed.Where+")")
		args = append(args, listed.WhereArgs...)
	}
	return where, args
}

// CodeSet is the listed codes as a codecard code set.
func (listed Listed) CodeSet() codecard.CodeSet {
	set := listed.FolderSet()
	return codecard.CodeSet{Query: `SELECT listed.code AS code FROM (` + set.Query + `) AS listed`, Args: set.Args}
}

// EnabledSource is an enabled DLTree source with the optional fields its
// server declared at its last complete sync.
type EnabledSource struct {
	SourceID    int64    `json:"sourceId"`
	DisplayName string   `json:"displayName"`
	Fields      []string `json:"fields"`
}

// EnabledSources lists the enabled DLTree sources by priority.
func (s *Store) EnabledSources(ctx context.Context) ([]EnabledSource, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT source.id, source.display_name, COALESCE(state.fields_json, '[]')
		FROM file_source AS source
		LEFT JOIN dltree_sync_state AS state ON state.file_source_id = source.id
		WHERE source.enabled = 1 AND source.source_type = ?
		ORDER BY source.priority, source.id`, filesource.TypeDLTree)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	sources := []EnabledSource{}
	for rows.Next() {
		var source EnabledSource
		var fields string
		if err := rows.Scan(&source.SourceID, &source.DisplayName, &fields); err != nil {
			return nil, err
		}
		source.Fields = decodeFields(fields)
		sources = append(sources, source)
	}
	return sources, rows.Err()
}

// Listing details of one listed code, from every enabled source's mirror.
type Detail struct {
	Code string
	// Sources list the code, by priority.
	Sources []EnabledSource
	// AddedAt is when a sync added the code, the earliest of its sources,
	// or nil when any source lists it since its mirror was built.
	AddedAt     *string
	Title       string
	Circle      string
	VoiceActors []string
	SaleDate    string
	WorkType    string
	SizeBytes   *int64
}

// Details reads the listing details of up to MaxListedCodes codes, by code.
// A code no enabled source lists is absent.
func (s *Store) Details(ctx context.Context, codes []string) (map[string]*Detail, error) {
	details := map[string]*Detail{}
	unique := uniqueCatalogCodes(codes)
	if len(unique) > MaxListedCodes {
		unique = unique[:MaxListedCodes]
	}
	if len(unique) == 0 {
		return details, nil
	}
	query, args := sqlutil.StringInQuery(`
		SELECT entry.code, source.id, source.display_name, entry.added_at, COALESCE(entry.title, ''), COALESCE(entry.circle, ''),
			COALESCE(entry.voice_actors_json, '[]'), COALESCE(entry.sale_date, ''), COALESCE(entry.work_type, ''), entry.size_bytes
		FROM dltree_entry AS entry
		INNER JOIN file_source AS source ON source.id = entry.file_source_id
		WHERE source.enabled = 1 AND source.source_type = ? AND entry.code IN (%s)
		ORDER BY entry.code, source.priority, source.id`, unique)
	rows, err := s.db.QueryContext(ctx, query, append([]any{filesource.TypeDLTree}, args...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	baseline := map[string]bool{}
	for rows.Next() {
		var code, displayName, title, circle, voices, saleDate, workType string
		var sourceID int64
		var added sql.NullString
		var size sql.NullInt64
		if err := rows.Scan(&code, &sourceID, &displayName, &added, &title, &circle, &voices, &saleDate, &workType, &size); err != nil {
			return nil, err
		}
		detail := details[code]
		if detail == nil {
			detail = &Detail{Code: code, VoiceActors: []string{}}
			details[code] = detail
		}
		detail.Sources = append(detail.Sources, EnabledSource{SourceID: sourceID, DisplayName: displayName})
		if !added.Valid {
			baseline[code] = true
		} else if detail.AddedAt == nil || added.String < *detail.AddedAt {
			value := added.String
			detail.AddedAt = &value
		}
		detail.Title = firstText(detail.Title, title)
		detail.Circle = firstText(detail.Circle, circle)
		detail.SaleDate = firstText(detail.SaleDate, saleDate)
		detail.WorkType = firstText(detail.WorkType, workType)
		if names := decodeVoices(voices); len(detail.VoiceActors) == 0 && len(names) > 0 {
			detail.VoiceActors = names
		}
		if detail.SizeBytes == nil && size.Valid {
			value := size.Int64
			detail.SizeBytes = &value
		}
	}
	for code := range baseline {
		details[code].AddedAt = nil
	}
	return details, rows.Err()
}

// uniqueCatalogCodes normalizes catalog codes and drops blank and repeated ones,
// keeping first-seen order.
func uniqueCatalogCodes(codes []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(codes))
	for _, code := range codes {
		if code = workcode.NormalizeCatalog(code); code != "" && !seen[code] {
			seen[code] = true
			result = append(result, code)
		}
	}
	return result
}

func firstText(current, candidate string) string {
	if current != "" {
		return current
	}
	return candidate
}

// Ownerships says, for each code, whether a work with the code plays from a
// local or cached file (OwnedLocal), only from a remote source (OwnedRemote),
// or not at all; a code missing from the answer is OwnedNone.
func (s *Store) Ownerships(ctx context.Context, codes []string) (map[string]string, error) {
	result := map[string]string{}
	unique := uniqueCatalogCodes(codes)
	for start := 0; start < len(unique); start += 200 {
		chunk := unique[start:min(start+200, len(unique))]
		query, args := sqlutil.StringInQuery(`SELECT code, MAX(level) FROM (
			SELECT UPPER(owned_work.primary_code) AS code, 2 AS level FROM work AS owned_work
				INNER JOIN media_item AS owned_item ON owned_item.work_id = owned_work.id
				INNER JOIN media_file_location AS owned_location ON owned_location.media_item_id = owned_item.id
				WHERE owned_location.availability = 'available' AND owned_location.location_type IN ('local', 'cache')
					AND UPPER(owned_work.primary_code) IN (%[1]s)
			UNION ALL SELECT owned.code, 1 FROM (`+remoteCodesSQL+`) AS owned WHERE owned.code IN (%[1]s)
		) GROUP BY code`, chunk)
		rows, err := s.db.QueryContext(ctx, query, append(args, args...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var code string
			var level int
			if err := rows.Scan(&code, &level); err != nil {
				_ = rows.Close()
				return nil, err
			}
			result[code] = OwnedRemote
			if level == 2 {
				result[code] = OwnedLocal
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ListedAmong returns which of the codes an enabled source lists.
func (s *Store) ListedAmong(ctx context.Context, codes []string) (map[string]bool, error) {
	return s.codesAmong(ctx, `SELECT code FROM dltree_listed WHERE code IN (%s)`, codes)
}

// MirroredAmong returns which of the codes one source's mirror lists.
func (s *Store) MirroredAmong(ctx context.Context, sourceID int64, codes []string) (map[string]bool, error) {
	return s.codesAmong(ctx, `SELECT code FROM dltree_entry WHERE file_source_id = ? AND code IN (%s)`, codes, sourceID)
}

// codesAmong runs a query of one code column over the codes, in batches bound
// after args.
func (s *Store) codesAmong(ctx context.Context, statement string, codes []string, args ...any) (map[string]bool, error) {
	result := map[string]bool{}
	unique := uniqueCatalogCodes(codes)
	for start := 0; start < len(unique); start += 200 {
		query, batch := sqlutil.StringInQuery(statement, unique[start:min(start+200, len(unique))])
		rows, err := s.db.QueryContext(ctx, query, append(slices.Clone(args), batch...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil {
				_ = rows.Close()
				return nil, err
			}
			result[code] = true
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ListedOrPlayableCondition is an SQL condition that an enabled DLTree
// source lists the code in column, or that a work with the code plays,
// locally or from a remote source; column holds a normalized catalog code.
func ListedOrPlayableCondition(column string) string {
	return "(" + ListedCondition(column) + " OR " + column + " IN (" + localCodesSQL + ") OR " + column + " IN (" + remoteCodesSQL + "))"
}

// ListedCondition is an SQL condition that an enabled DLTree source lists the
// code in column, which must hold a normalized catalog code; it reads the
// merged listing by its key.
func ListedCondition(column string) string {
	return `EXISTS (SELECT 1 FROM dltree_listed AS listed_entry WHERE listed_entry.code = ` + column + `)`
}

// Batch is a group of codes listed together: those one sync added to a
// mirror that was complete before it, or, for a server that declares
// listedRevision, those the server first listed at one revision.
type Batch struct {
	// Key names the batch: "t:<time>" for a sync's, "r:<source>:<revision>"
	// for a revision's.
	Key string `json:"key"`
	// ListedAt is when a sync first added a code of the batch, or nil for a
	// revision batch the mirror already held when it was built.
	ListedAt *string `json:"listedAt"`
	Total    int     `json:"total"`

	revision int64
}

// MaxBatches bounds the batches NewBatches returns.
const MaxBatches = 12

// revisionSources returns the ids of the enabled sources, or of the one
// source listed names, whose server declares listedRevision, and of those
// whose server does not.
func (s *Store) revisionSources(ctx context.Context, sourceID int64) (revision, stamped []int64, err error) {
	sources, err := s.EnabledSources(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, source := range sources {
		if sourceID > 0 && source.SourceID != sourceID {
			continue
		}
		if containsField(source.Fields, FieldListedRevision) {
			revision = append(revision, source.SourceID)
		} else {
			stamped = append(stamped, source.SourceID)
		}
	}
	return revision, stamped, nil
}

func containsField(fields []string, field string) bool {
	for _, candidate := range fields {
		if candidate == field {
			return true
		}
	}
	return false
}

func int64List(ids []int64) string {
	parts := make([]string, len(ids))
	for index, id := range ids {
		parts[index] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ", ")
}

// NewBatches lists the latest batches, newest first, each with the codes of
// it the listed selection keeps. A source whose server declares
// listedRevision is batched by it; any other by its syncs, where a code any
// source lists since its mirror was built is in no batch.
func (s *Store) NewBatches(ctx context.Context, listed Listed) ([]Batch, error) {
	revision, stamped, err := s.revisionSources(ctx, listed.SourceID)
	if err != nil {
		return nil, err
	}
	batches := []Batch{}
	if len(stamped) > 0 {
		selection := listed
		selection.Where = stampedCondition(stamped)
		set := selection.FolderSet()
		rows, err := s.db.QueryContext(ctx, `SELECT folder.modified_at, COUNT(*) FROM (`+set.Query+`) AS folder
			GROUP BY folder.modified_at ORDER BY folder.modified_at DESC LIMIT ?`, append(set.Args, MaxBatches)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var batch Batch
			var at string
			if err := rows.Scan(&at, &batch.Total); err != nil {
				_ = rows.Close()
				return nil, err
			}
			batch.Key, batch.ListedAt = "t:"+at, &at
			batches = append(batches, batch)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	for _, sourceID := range revision {
		selection := listed
		selection.SourceID = sourceID
		where, args := selection.conditions()
		// The source's own rows carry its revisions, read in the order of
		// its revision index.
		rows, err := s.db.QueryContext(ctx, `SELECT entry.listed_revision, MIN(entry.added_at), COUNT(*)
			FROM dltree_entry AS entry INNER JOIN file_source AS source ON source.id = entry.file_source_id
			WHERE `+strings.Join(where, " AND ")+` AND entry.listed_revision IS NOT NULL
			GROUP BY entry.listed_revision ORDER BY entry.listed_revision DESC LIMIT ?`, append(args, MaxBatches)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var batch Batch
			var at sql.NullString
			if err := rows.Scan(&batch.revision, &at, &batch.Total); err != nil {
				_ = rows.Close()
				return nil, err
			}
			batch.Key = "r:" + strconv.FormatInt(sourceID, 10) + ":" + strconv.FormatInt(batch.revision, 10)
			if at.Valid {
				value := at.String
				batch.ListedAt = &value
			}
			batches = append(batches, batch)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(batches, func(i, j int) bool {
		left, right := batches[i].ListedAt, batches[j].ListedAt
		switch {
		case left != nil && right != nil && *left != *right:
			return *left > *right
		case (left == nil) != (right == nil):
			return left != nil
		}
		return batches[i].revision > batches[j].revision
	})
	if len(batches) > MaxBatches {
		batches = batches[:MaxBatches]
	}
	return batches, nil
}

// stampedCondition keeps, as entry, the listed codes a sync of one of the
// stamped sources added: those the time batches hold.
func stampedCondition(stamped []int64) string {
	return `entry.added_at IS NOT NULL AND entry.code IN (SELECT added.code FROM dltree_entry AS added
		WHERE added.added_at IS NOT NULL AND added.file_source_id IN (` + int64List(stamped) + `))`
}

// InBatch narrows listed to the codes of the batch key names, as NewBatches
// counts them. false means the key names no batch.
func (s *Store) InBatch(ctx context.Context, listed Listed, key string) (Listed, bool, error) {
	kind, rest, _ := strings.Cut(key, ":")
	switch kind {
	case "t":
		if rest == "" {
			return listed, false, nil
		}
		_, stamped, err := s.revisionSources(ctx, listed.SourceID)
		if err != nil {
			return listed, false, err
		}
		listed.Where, listed.WhereArgs = `0`, nil
		if len(stamped) > 0 {
			// A code that only a source batched by revision added in the
			// same second is in that source's revision batch, not here.
			listed.Where = `entry.added_at = ? AND ` + stampedCondition(stamped)
			listed.WhereArgs = []any{rest}
		}
		return listed, true, nil
	case "r":
		sourceText, revisionText, ok := strings.Cut(rest, ":")
		sourceID, sourceErr := strconv.ParseInt(sourceText, 10, 64)
		revision, revisionErr := strconv.ParseInt(revisionText, 10, 64)
		if !ok || sourceErr != nil || revisionErr != nil || sourceID <= 0 || (listed.SourceID > 0 && listed.SourceID != sourceID) {
			return listed, false, nil
		}
		// A revision's batch can hold the whole mirror, so each code is looked
		// up in the source's rows rather than gathering the batch first.
		listed.Where = `EXISTS (SELECT 1 FROM dltree_entry AS own WHERE own.file_source_id = ? AND own.code = entry.code AND own.listed_revision = ?)`
		listed.WhereArgs = []any{sourceID, revision}
		return listed, true, nil
	}
	return listed, false, nil
}

// CountAddedAfter counts the codes listed selects that a sync added after the
// given time, "" for every one added, as each code's earliest addition.
func (s *Store) CountAddedAfter(ctx context.Context, listed Listed, after string) (int, error) {
	listed.Where = `entry.added_at > ?`
	listed.WhereArgs = []any{after}
	set := listed.FolderSet()
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (`+set.Query+`) AS folder`, set.Args...).Scan(&count)
	return count, err
}

// TypeCount is how many listed codes a source lists with one work type.
type TypeCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// Types counts the listed codes of each work type, most first. A code whose
// sources give it different work types counts as the merged one.
func (s *Store) Types(ctx context.Context, listed Listed) ([]TypeCount, error) {
	listed.Types = nil
	set := listed.FolderSet()
	rows, err := s.db.QueryContext(ctx, `SELECT folder.work_type, COUNT(*) FROM (`+set.Query+`) AS folder
		WHERE folder.work_type <> '' GROUP BY folder.work_type ORDER BY 2 DESC, 1`, set.Args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	types := []TypeCount{}
	for rows.Next() {
		var item TypeCount
		if err := rows.Scan(&item.Value, &item.Count); err != nil {
			return nil, err
		}
		types = append(types, item)
	}
	return types, rows.Err()
}

// CircleGroup is the listed codes of one circle, keyed by its folded name:
// the circle of the code's found card, else the mirror's.
type CircleGroup struct {
	Key  string
	Name string
	// Total counts the codes; Local and Remote those a work plays locally or
	// only remotely; Unowned the others.
	Total, Local, Remote, Unowned int
	// LatestCode is the highest code, and LatestUnowned the highest unowned
	// code, or "".
	LatestCode, LatestUnowned string
}

// Circles groups every listed code of the selection, owned or not, by circle.
// A code with no circle is in no group.
func (s *Store) Circles(ctx context.Context, listed Listed) ([]CircleGroup, error) {
	listed.Ownership = OwnershipAll
	set := listed.FolderSet()
	rows, err := s.db.QueryContext(ctx, `SELECT circle_key, MAX(circle_name), COUNT(*), SUM(is_local), SUM(is_remote),
			MAX(code), COALESCE(MAX(CASE WHEN is_local = 0 AND is_remote = 0 THEN code END), '')
		FROM (
			SELECT folder.code,
				COALESCE(NULLIF(card.search_circle, ''), folder.fallback_circle) AS circle_key,
				COALESCE(NULLIF(card.circle, ''), folder.listed_circle) AS circle_name,
				CASE WHEN folder.code IN (`+localCodesSQL+`) THEN 1 ELSE 0 END AS is_local,
				CASE WHEN folder.code IN (`+localCodesSQL+`) THEN 0 WHEN folder.code IN (`+remoteCodesSQL+`) THEN 1 ELSE 0 END AS is_remote
			FROM (`+set.Query+`) AS folder
			LEFT JOIN code_card AS card ON card.primary_code = folder.code AND card.status = 'found'
		)
		WHERE circle_key <> ''
		GROUP BY circle_key`, set.Args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	groups := []CircleGroup{}
	for rows.Next() {
		var group CircleGroup
		if err := rows.Scan(&group.Key, &group.Name, &group.Total, &group.Local, &group.Remote, &group.LatestCode, &group.LatestUnowned); err != nil {
			return nil, err
		}
		group.Unowned = group.Total - group.Local - group.Remote
		groups = append(groups, group)
	}
	return groups, rows.Err()
}
