package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/contentpolicy"
	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/openlist"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Demo has no real remote server. It publishes one simulated source of each
// remote type, each holding a random selection of the admitted local works,
// and answers their requests in process. The sources use the ordinary source
// types so every remote surface runs its normal code path:
//
//   - Kikoeru-compatible: a catalog with works, tracks, and media.
//   - OpenList: a folder tree of work folders below a root, indexed by the
//     ordinary index run (see demo_openlist.go).
//   - DLTree: an index of work codes, mirrored by the ordinary sync from an
//     in-process listing (see demo_dltree.go).
const (
	demoRemoteSourceCode        = "demo_remote_kikoeru"
	demoRemoteSourceDisplayName = "Remote Kikoeru"
	demoRemoteSourceHost        = "remote-kikoeru.invalid"
	demoRemoteSourceURL         = "https://" + demoRemoteSourceHost
	demoRemoteCatalogMaxWorks   = 24
	demoRemoteTrackedMaxWorks   = 4
	demoRemotePageSizeMax       = 100

	demoOpenListSourceCode        = "demo_remote_openlist"
	demoOpenListSourceDisplayName = "Remote OpenList"
	demoOpenListSourceHost        = "remote-openlist.invalid"
	demoOpenListSourceURL         = "https://" + demoOpenListSourceHost

	demoDLTreeSourceCode        = "demo_dltree_index"
	demoDLTreeSourceDisplayName = "DLTree Index"
	demoDLTreeSourceURL         = "https://dltree-index.invalid"
)

// demoSimulatedSource is one source Demo publishes in place of the configured
// remote sources.
type demoSimulatedSource struct {
	code        string
	displayName string
	sourceType  string
	url         string
	priority    int
	configJSON  string
}

var demoSimulatedSources = []demoSimulatedSource{
	{code: demoRemoteSourceCode, displayName: demoRemoteSourceDisplayName, sourceType: sourceTypeKikoeruCompatible,
		url: demoRemoteSourceURL, priority: 30, configJSON: `{}`},
	{code: demoOpenListSourceCode, displayName: demoOpenListSourceDisplayName, sourceType: sourceTypeOpenList,
		url: demoOpenListSourceURL, priority: 40, configJSON: mustJSON(map[string]any{"rootPath": demoOpenListRootPath})},
	{code: demoDLTreeSourceCode, displayName: demoDLTreeSourceDisplayName, sourceType: sourceTypeDLTree,
		url: demoDLTreeSourceURL, priority: 50, configJSON: mustJSON(map[string]any{"autoSync": true, "syncIntervalHours": 24})},
}

// legacyDemoShowcaseSourceCode names the disabled Example Track source that
// the simulated remote source replaces.
const legacyDemoShowcaseSourceCode = "demo_showcase"

var errDemoRemoteHost = errors.New("demo mode only answers its simulated remote sources")

// demoSourceCatalogs holds each simulated source's works by source code, in
// the random order they were drawn.
type demoSourceCatalogs map[string][]demoShowcaseWork

// seedDemoRemoteSource replaces every configured remote source with the
// simulated ones and draws a new random selection of the admitted local works
// for each. A Kikoeru-compatible or OpenList source records the presence a
// source check would; a DLTree source records none, since its mirror never
// does, and its mirror is emptied for the sync after this transaction.
func (s *Server) seedDemoRemoteSource(ctx context.Context, tx *sql.Tx) (demoSourceCatalogs, error) {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM file_source
		WHERE code = ?
			OR (code NOT IN (?, ?, ?) AND source_type IN ('kikoeru_compatible', 'kikoeru_compatible_number178', 'kikoeru_compilable_number178', 'openlist', 'dltree'))
	`, legacyDemoShowcaseSourceCode, demoRemoteSourceCode, demoOpenListSourceCode, demoDLTreeSourceCode); err != nil {
		return nil, err
	}
	candidates, err := demoAdmittedLocalWorks(ctx, tx)
	if err != nil {
		return nil, err
	}
	titles := make(map[int64]string, len(candidates))
	for _, candidate := range candidates {
		var title string
		if err := tx.QueryRowContext(ctx, "SELECT title FROM work WHERE id = ?", candidate.id).Scan(&title); err != nil {
			return nil, err
		}
		titles[candidate.id] = title
	}
	catalogs := demoSourceCatalogs{}
	for _, source := range demoSimulatedSources {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO file_source (code, display_name, source_type, priority, enabled, config_json)
			VALUES (?, ?, ?, ?, 1, ?)
			ON CONFLICT(code) DO UPDATE SET display_name = excluded.display_name,
				source_type = excluded.source_type, priority = excluded.priority,
				enabled = 1, config_json = excluded.config_json
		`, source.code, source.displayName, source.sourceType, source.priority, source.configJSON); err != nil {
			return nil, err
		}
		var sourceID int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM file_source WHERE code = ?", source.code).Scan(&sourceID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM file_source_endpoint WHERE file_source_id = ?", sourceID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO file_source_endpoint (file_source_id, base_url, api_url, health_status, last_checked_at)
			VALUES (?, ?, ?, 'healthy', CURRENT_TIMESTAMP)
		`, sourceID, source.url, source.url); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM work_source_presence WHERE file_source_id = ?", sourceID); err != nil {
			return nil, err
		}

		drawn := slices.Clone(candidates)
		rand.Shuffle(len(drawn), func(i, j int) { drawn[i], drawn[j] = drawn[j], drawn[i] })
		catalog := drawn[:min((len(drawn)+1)/2, demoRemoteCatalogMaxWorks)]
		catalogs[source.code] = catalog
		if source.sourceType == sourceTypeDLTree {
			if err := dltree.Clear(ctx, tx, sourceID); err != nil {
				return nil, err
			}
			continue
		}
		inCatalog := map[int64]bool{}
		for _, work := range catalog {
			inCatalog[work.id] = true
		}
		for _, candidate := range candidates {
			status, availability := "not_found", "missing"
			if inCatalog[candidate.id] {
				status, availability = "available", "available"
			}
			if err := upsertWorkSourcePresence(ctx, tx, workSourcePresence{
				WorkID: candidate.id, FileSourceID: sourceID, PresenceType: sourcePresenceTypeRemoteSource,
				RemoteID: demoSourceRemoteID(source.sourceType, candidate), RemoteCode: candidate.code, Availability: availability,
				RawJSON: mustJSON(map[string]any{
					"status": status, "primary_code": candidate.code, "title": titles[candidate.id],
				}),
			}); err != nil {
				return nil, err
			}
		}
		if source.sourceType != sourceTypeKikoeruCompatible {
			continue
		}
		for _, work := range catalog[:min(len(catalog), demoRemoteTrackedMaxWorks)] {
			if err := upsertWorkSourcePresence(ctx, tx, workSourcePresence{
				WorkID: work.id, FileSourceID: sourceID, PresenceType: "tracked",
				RemoteID: strconv.FormatInt(work.id, 10), RemoteCode: work.code, Availability: "available",
			}); err != nil {
				return nil, err
			}
		}
	}
	return catalogs, nil
}

// demoSourceRemoteID is the id a simulated source gives a work: the simulated
// Kikoeru catalog uses the work's own id, and an OpenList source derives one
// from the code as it does for any work folder.
func demoSourceRemoteID(sourceType string, work demoShowcaseWork) string {
	if sourceType == sourceTypeOpenList {
		return strconv.FormatInt(openlist.WorkID(work.code), 10)
	}
	return strconv.FormatInt(work.id, 10)
}

// prepareDemoSourceIndexes builds what the OpenList and DLTree sources keep
// beside the seeded rows, after the seed is committed: the OpenList index,
// by an ordinary rebuild against the simulated server, and the DLTree mirror,
// by an ordinary sync of the drawn works.
func (s *Server) prepareDemoSourceIndexes(ctx context.Context, catalogs demoSourceCatalogs) error {
	if err := s.prepareDemoOpenListIndex(ctx); err != nil {
		return fmt.Errorf("index demo openlist source: %w", err)
	}
	if err := s.prepareDemoDLTreeMirror(ctx, catalogs[demoDLTreeSourceCode]); err != nil {
		return fmt.Errorf("sync demo dltree source: %w", err)
	}
	return nil
}

type demoWorkQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// demoAdmittedLocalWorks lists the admitted local works the Library shows; a
// language edition folded into its original work is not a separate catalog entry.
func demoAdmittedLocalWorks(ctx context.Context, querier demoWorkQuerier) ([]demoShowcaseWork, error) {
	rows, err := querier.QueryContext(ctx, `
		SELECT work.id, work.primary_code FROM work
		WHERE `+contentpolicy.DemoEligibleWorkSQL("work")+`
			AND `+demoLibraryVisibilityPredicateSQL+`
			AND EXISTS (SELECT 1 FROM work_source_presence AS presence
				INNER JOIN file_source AS source ON source.id = presence.file_source_id
				WHERE presence.work_id = work.id AND presence.presence_type = 'local'
					AND presence.availability = 'available' AND source.source_type = 'local_folder')
		ORDER BY work.primary_code
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	works := []demoShowcaseWork{}
	for rows.Next() {
		var work demoShowcaseWork
		if err := rows.Scan(&work.id, &work.code); err != nil {
			return nil, err
		}
		works = append(works, work)
	}
	return works, rows.Err()
}

// demoRemoteHTTPClient replaces every source client in Demo. Its transport
// serves only the simulated sources and never opens a network connection.
func (s *Server) demoRemoteHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: demoRemoteTransport{handler: s.demoRemoteHandler()},
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// demoRemoteHosts are the hosts the Demo transport answers. The DLTree source
// is not among them: its mirror is synced in process at startup, and every
// request that would ask its server is a change Demo refuses.
var demoRemoteHosts = []string{demoRemoteSourceHost, demoOpenListSourceHost}

func (s *Server) demoRemoteHandler() http.Handler {
	mux := http.NewServeMux()
	kikoeruRoute := func(pattern string, handler http.HandlerFunc) {
		method, route, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" "+demoRemoteSourceHost+route, handler)
	}
	kikoeruRoute("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "OK")
	})
	kikoeruRoute("GET /api/works", s.serveDemoRemoteWorks)
	kikoeruRoute("GET /api/search/{keyword}", s.serveDemoRemoteWorks)
	kikoeruRoute("POST /api/recommender/popular", s.serveDemoRemotePopular)
	kikoeruRoute("GET /api/workInfo/{code}", s.serveDemoRemoteWorkInfo)
	kikoeruRoute("GET /api/tracks/{id}", s.serveDemoRemoteTracks)
	kikoeruRoute("GET /media/{location}", s.serveDemoRemoteMedia)
	mux.HandleFunc("GET "+demoOpenListSourceHost+"/api/me", serveDemoOpenListMe)
	mux.HandleFunc("POST "+demoOpenListSourceHost+"/api/fs/list", s.serveDemoOpenListList)
	mux.HandleFunc("GET "+demoOpenListSourceHost+"/d/{path...}", s.serveDemoOpenListDownload)
	return mux
}

// demoSourceID returns a simulated source, or zero before Demo seeded it.
func (s *Server) demoSourceID(ctx context.Context, code string) (int64, error) {
	var sourceID int64
	err := s.db.QueryRowContext(ctx, "SELECT id FROM file_source WHERE code = ? AND enabled = 1", code).Scan(&sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return sourceID, err
}

func (s *Server) demoRemoteCatalog(ctx context.Context) ([]kikoeru.Work, error) {
	return s.demoSourceCatalog(ctx, demoRemoteSourceCode)
}

// demoSourceCatalog lists the admitted works a simulated source holds, as the
// simulated Kikoeru catalog describes them.
func (s *Server) demoSourceCatalog(ctx context.Context, code string) ([]kikoeru.Work, error) {
	sourceID, err := s.demoSourceID(ctx, code)
	if err != nil || sourceID == 0 {
		return []kikoeru.Work{}, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT work.id FROM work_source_presence AS presence
		INNER JOIN work ON work.id = presence.work_id
		WHERE presence.file_source_id = ? AND presence.presence_type = ? AND presence.availability = 'available'
			AND `+contentpolicy.DemoEligibleWorkSQL("work")+`
			AND `+demoLibraryVisibilityPredicateSQL+`
		ORDER BY work.id
		LIMIT ?
	`, sourceID, sourcePresenceTypeRemoteSource, demoRemotePageSizeMax)
	if err != nil {
		return nil, err
	}
	ids := []any{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return s.demoCatalogWorks(ctx, ids)
}

// demoCatalogWorks describes the works with the ids as the simulated Kikoeru
// catalog does.
func (s *Server) demoCatalogWorks(ctx context.Context, ids []any) ([]kikoeru.Work, error) {
	if len(ids) == 0 {
		return []kikoeru.Work{}, nil
	}
	where := "work.id IN (?" + strings.Repeat(", ?", len(ids)-1) + ")"
	raw, err := s.libraryStore.ListMatching(ctx, 0, where, ids, 1, len(ids), true)
	if err != nil {
		return nil, err
	}
	summaries, err := s.scanLibraryWorkRows(ctx, 0, raw, false)
	if err != nil {
		return nil, err
	}
	works := make([]kikoeru.Work, 0, len(summaries))
	for _, summary := range summaries {
		works = append(works, demoRemoteWork(summary))
	}
	return works, nil
}

func demoRemoteWork(summary libraryWorkSummary) kikoeru.Work {
	work := kikoeru.Work{
		ID: summary.ID, Title: summary.Title, SourceID: summary.PrimaryCode, SourceType: "DLSITE",
		SourceURL: summary.DLsiteURL, AgeCategoryString: summary.AgeRating,
		MainCoverURL: summary.CoverURL, SamCoverURL: summary.CoverURL, ThumbnailCoverURL: summary.CoverURL,
		RateAverage2DP: summary.Rating, ReviewCount: summary.RatingCount, DLCount: summary.Sales,
		Price: summary.Price, Tags: []kikoeru.Tag{}, VAs: []kikoeru.VA{},
	}
	if summary.ReleaseDate != nil {
		work.Release = *summary.ReleaseDate
	}
	if circle := strings.TrimSpace(summary.Circle); circle != "" {
		work.Circle = &kikoeru.Circle{ID: demoRemoteEntityID(circle), Name: circle}
	}
	for _, tag := range summary.Tags {
		work.Tags = append(work.Tags, kikoeru.Tag{ID: demoRemoteEntityID(tag), Name: tag})
	}
	for _, voice := range summary.VoiceActors {
		work.VAs = append(work.VAs, kikoeru.VA{ID: strconv.FormatInt(demoRemoteEntityID(voice), 10), Name: voice})
	}
	return work
}

// demoRemoteEntityID gives a simulated circle, tag, or voice a stable remote id.
func demoRemoteEntityID(name string) int64 {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(strings.ToLower(name)))
	return int64(hash.Sum32()) + 1
}

func (s *Server) serveDemoRemoteWorks(w http.ResponseWriter, r *http.Request) {
	catalog, err := s.demoRemoteCatalog(r.Context())
	if err != nil {
		http.Error(w, "catalog unavailable", http.StatusInternalServerError)
		return
	}
	query := r.URL.Query()
	works := filterDemoRemoteWorks(catalog, r.PathValue("keyword"))
	sortDemoRemoteWorks(works, query.Get("order"), query.Get("sort"), query.Get("seed"))
	writeDemoRemotePage(w, works, queryInt(r, "page", 1), queryInt(r, "pageSize", 20))
}

func (s *Server) serveDemoRemotePopular(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Page     int `json:"page"`
		PageSize int `json:"pageSize"`
	}
	if !decodeOptionalJSON(w, json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)), &payload) {
		return
	}
	catalog, err := s.demoRemoteCatalog(r.Context())
	if err != nil {
		http.Error(w, "catalog unavailable", http.StatusInternalServerError)
		return
	}
	sortDemoRemoteWorks(catalog, "dl_count", "desc", "")
	writeDemoRemotePage(w, catalog, payload.Page, payload.PageSize)
}

func writeDemoRemotePage(w http.ResponseWriter, works []kikoeru.Work, page int, pageSize int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > demoRemotePageSizeMax {
		pageSize = demoRemotePageSizeMax
	}
	start := min((page-1)*pageSize, len(works))
	end := min(start+pageSize, len(works))
	writeJSON(w, http.StatusOK, kikoeru.WorksPage{
		Works:      works[start:end],
		Pagination: kikoeru.Pagination{CurrentPage: page, PageSize: pageSize, TotalCount: len(works)},
	})
}

var demoRemoteFilterPattern = regexp.MustCompile(`\$(-?)([a-z]+):([^$]*)\$`)

// filterDemoRemoteWorks applies the search filters a Kikoeru server would.
// Filters it does not model match every work.
func filterDemoRemoteWorks(catalog []kikoeru.Work, keyword string) []kikoeru.Work {
	filters := demoRemoteFilterPattern.FindAllStringSubmatch(keyword, -1)
	terms := strings.Fields(strings.ToLower(demoRemoteFilterPattern.ReplaceAllString(keyword, " ")))
	works := make([]kikoeru.Work, 0, len(catalog))
	for _, work := range catalog {
		matched := true
		for _, filter := range filters {
			if demoRemoteFilterMatches(work, filter[2], strings.ToLower(strings.TrimSpace(filter[3]))) == (filter[1] == "-") {
				matched = false
				break
			}
		}
		for _, term := range terms {
			if !matched {
				break
			}
			matched = demoRemoteTextMatches(work, term)
		}
		if matched {
			works = append(works, work)
		}
	}
	return works
}

func demoRemoteFilterMatches(work kikoeru.Work, name string, value string) bool {
	contains := func(candidate string) bool { return strings.Contains(strings.ToLower(candidate), value) }
	atLeast := func(actual *float64) bool {
		limit, err := strconv.ParseFloat(value, 64)
		return err != nil || actual != nil && *actual >= limit
	}
	switch name {
	case "circle":
		return work.Circle != nil && contains(work.Circle.Name)
	case "va":
		for _, voice := range work.VAs {
			if contains(voice.Name) {
				return true
			}
		}
		return false
	case "tag":
		for _, tag := range work.Tags {
			if contains(tag.Name) {
				return true
			}
		}
		return false
	case "age":
		return strings.EqualFold(strings.TrimSpace(work.AgeCategoryString), value)
	case "rate":
		return atLeast(work.RateAverage2DP)
	case "sell":
		var sales *float64
		if work.DLCount != nil {
			value := float64(*work.DLCount)
			sales = &value
		}
		return atLeast(sales)
	default:
		return true
	}
}

func demoRemoteTextMatches(work kikoeru.Work, term string) bool {
	values := []string{work.SourceID, work.Title}
	if work.Circle != nil {
		values = append(values, work.Circle.Name)
	}
	for _, tag := range work.Tags {
		values = append(values, tag.Name)
	}
	for _, voice := range work.VAs {
		values = append(values, voice.Name)
	}
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), term) {
			return true
		}
	}
	return false
}

func sortDemoRemoteWorks(works []kikoeru.Work, order string, direction string, seed string) {
	if order == "random" {
		hash := fnv.New64a()
		_, _ = hash.Write([]byte(seed))
		random := rand.New(rand.NewPCG(hash.Sum64(), 0))
		sort.Slice(works, func(i, j int) bool { return works[i].ID < works[j].ID })
		random.Shuffle(len(works), func(i, j int) { works[i], works[j] = works[j], works[i] })
		return
	}
	float := func(value *float64) float64 {
		if value == nil {
			return -1
		}
		return *value
	}
	count := func(value *int64) int64 {
		if value == nil {
			return -1
		}
		return *value
	}
	compare := func(left, right kikoeru.Work) int {
		switch order {
		case "release", "create_date":
			return strings.Compare(left.Release, right.Release)
		case "rate_average_2dp":
			return compareOrdered(float(left.RateAverage2DP), float(right.RateAverage2DP))
		case "dl_count":
			return compareOrdered(count(left.DLCount), count(right.DLCount))
		default:
			return strings.Compare(left.SourceID, right.SourceID)
		}
	}
	descending := !strings.EqualFold(direction, "asc")
	sort.SliceStable(works, func(i, j int) bool {
		result := compare(works[i], works[j])
		if result == 0 {
			result = compareOrdered(works[i].ID, works[j].ID)
		}
		if descending {
			return result > 0
		}
		return result < 0
	})
}

func compareOrdered[T int64 | float64](left, right T) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func (s *Server) demoRemoteCatalogWork(ctx context.Context, matches func(kikoeru.Work) bool) (kikoeru.Work, bool, error) {
	catalog, err := s.demoRemoteCatalog(ctx)
	if err != nil {
		return kikoeru.Work{}, false, err
	}
	for _, work := range catalog {
		if matches(work) {
			return work, true, nil
		}
	}
	return kikoeru.Work{}, false, nil
}

func (s *Server) serveDemoRemoteWorkInfo(w http.ResponseWriter, r *http.Request) {
	requested := strings.TrimSpace(r.PathValue("code"))
	work, found, err := s.demoRemoteCatalogWork(r.Context(), func(work kikoeru.Work) bool {
		return strings.EqualFold(work.SourceID, requested) || strconv.FormatInt(work.ID, 10) == requested
	})
	if err != nil {
		http.Error(w, "catalog unavailable", http.StatusInternalServerError)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

type demoRemoteFile struct {
	locationID int64
	path       string
	kind       string
	size       sql.NullInt64
	duration   float64
}

func (s *Server) serveDemoRemoteTracks(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, found, err := s.demoRemoteCatalogWork(r.Context(), func(work kikoeru.Work) bool { return work.ID == id })
	if err != nil {
		http.Error(w, "catalog unavailable", http.StatusInternalServerError)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	files, err := s.demoRemoteWorkFiles(r.Context(), id)
	if err != nil {
		http.Error(w, "tracks unavailable", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, demoRemoteTrackTree(files))
}

// demoRemoteWorkFolder is the work's local folder below the data root, with
// forward slashes, and the work's release date; both are empty when the work
// has no local folder.
func (s *Server) demoRemoteWorkFolder(ctx context.Context, workID int64) (folder string, releaseDate string, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT presence.source_url, COALESCE(work.release_date, '') FROM work_source_presence AS presence
		INNER JOIN file_source AS source ON source.id = presence.file_source_id
		INNER JOIN work ON work.id = presence.work_id
		WHERE presence.work_id = ? AND presence.presence_type = 'local'
			AND presence.availability = 'available' AND source.source_type = 'local_folder'
		ORDER BY presence.file_source_id LIMIT 1
	`, workID).Scan(&folder, &releaseDate)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	return strings.Trim(strings.ReplaceAll(folder, `\`, "/"), "/"), strings.TrimSpace(releaseDate), nil
}

// demoRemoteWorkFiles lists the work's available local files relative to its
// local folder, which becomes the simulated remote directory.
func (s *Server) demoRemoteWorkFiles(ctx context.Context, workID int64) ([]demoRemoteFile, error) {
	folder, _, err := s.demoRemoteWorkFolder(ctx, workID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT location.id, location.path, item.kind,
			COALESCE(location.size_bytes, item.size_bytes),
			COALESCE(location.duration_seconds, item.duration_seconds, 0)
		FROM media_file_location AS location
		INNER JOIN media_item AS item ON item.id = location.media_item_id
		WHERE item.work_id = ? AND location.location_type = 'local' AND location.availability = 'available'
		ORDER BY location.path
	`, workID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	files := []demoRemoteFile{}
	for rows.Next() {
		var file demoRemoteFile
		if err := rows.Scan(&file.locationID, &file.path, &file.kind, &file.size, &file.duration); err != nil {
			return nil, err
		}
		file.path = strings.Trim(strings.ReplaceAll(file.path, `\`, "/"), "/")
		if folder != "" {
			relative, ok := strings.CutPrefix(file.path, folder+"/")
			if !ok {
				continue
			}
			file.path = relative
		}
		files = append(files, file)
	}
	return files, rows.Err()
}

func demoRemoteTrackTree(files []demoRemoteFile) []kikoeru.Track {
	type folderNode struct {
		track    kikoeru.Track
		children []*folderNode
		files    []kikoeru.Track
		byName   map[string]*folderNode
	}
	root := &folderNode{byName: map[string]*folderNode{}}
	for _, file := range files {
		segments := strings.Split(file.path, "/")
		parent := root
		for _, name := range segments[:len(segments)-1] {
			child := parent.byName[name]
			if child == nil {
				child = &folderNode{track: kikoeru.Track{Type: "folder", Title: name}, byName: map[string]*folderNode{}}
				parent.byName[name] = child
				parent.children = append(parent.children, child)
			}
			parent = child
		}
		mediaURL := "/media/" + strconv.FormatInt(file.locationID, 10)
		parent.files = append(parent.files, kikoeru.Track{
			Type: demoRemoteTrackType(file.kind, file.path), Title: path.Base(file.path),
			Hash:           fmt.Sprintf("demo-%d", file.locationID),
			MediaStreamURL: mediaURL, MediaDownloadURL: mediaURL,
			Duration: file.duration, Size: sqlutil.Int64(file.size),
		})
	}
	var build func(node *folderNode) []kikoeru.Track
	build = func(node *folderNode) []kikoeru.Track {
		tracks := make([]kikoeru.Track, 0, len(node.children)+len(node.files))
		for _, child := range node.children {
			folder := child.track
			folder.Children = build(child)
			tracks = append(tracks, folder)
		}
		return append(tracks, node.files...)
	}
	return build(root)
}

func demoRemoteTrackType(kind string, filePath string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "audio", "video", "text", "image":
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		return mediaKindFromPath(filePath)
	}
}

func (s *Server) serveDemoRemoteMedia(w http.ResponseWriter, r *http.Request) {
	locationID, err := strconv.ParseInt(r.PathValue("location"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.serveDemoSourceFile(w, r, demoRemoteSourceCode, locationID)
}

// serveDemoSourceFile serves the local file at the location, when a work the
// simulated source holds owns it.
func (s *Server) serveDemoSourceFile(w http.ResponseWriter, r *http.Request, sourceCode string, locationID int64) {
	sourceID, err := s.demoSourceID(r.Context(), sourceCode)
	if err != nil || sourceID == 0 {
		http.NotFound(w, r)
		return
	}
	var relativePath string
	err = s.db.QueryRowContext(r.Context(), `
		SELECT location.path FROM media_file_location AS location
		INNER JOIN media_item AS item ON item.id = location.media_item_id
		INNER JOIN work_source_presence AS presence ON presence.work_id = item.work_id
			AND presence.file_source_id = ? AND presence.presence_type = ? AND presence.availability = 'available'
		WHERE location.id = ? AND location.location_type = 'local' AND location.availability = 'available'
	`, sourceID, sourcePresenceTypeRemoteSource, locationID).Scan(&relativePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	filePath, err := safeDataPath(s.cfg.DataRoot, relativePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(filePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

// demoRemoteTransport hands a request for a simulated source to its handler
// and streams the handler's response back through a pipe, so large media is
// never buffered. Every other destination fails before any I/O.
type demoRemoteTransport struct {
	handler http.Handler
}

func (transport demoRemoteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL == nil || request.URL.Scheme != "https" || request.URL.User != nil ||
		!slices.ContainsFunc(demoRemoteHosts, func(host string) bool { return strings.EqualFold(request.URL.Host, host) }) {
		if request.Body != nil {
			_ = request.Body.Close()
		}
		return nil, errDemoRemoteHost
	}
	reader, writer := io.Pipe()
	response := &demoRemoteResponseWriter{header: http.Header{}, body: writer, ready: make(chan struct{})}
	go func() {
		defer func() {
			response.WriteHeader(http.StatusOK)
			_ = writer.Close()
			if request.Body != nil {
				_ = request.Body.Close()
			}
		}()
		transport.handler.ServeHTTP(response, request)
	}()
	select {
	case <-response.ready:
	case <-request.Context().Done():
		_ = reader.CloseWithError(request.Context().Err())
		return nil, request.Context().Err()
	}
	contentLength := int64(-1)
	if value, err := strconv.ParseInt(response.sent.Get("Content-Length"), 10, 64); err == nil {
		contentLength = value
	}
	return &http.Response{
		Status: fmt.Sprintf("%d %s", response.status, http.StatusText(response.status)), StatusCode: response.status,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: response.sent, Body: reader, ContentLength: contentLength, Request: request,
	}, nil
}

type demoRemoteResponseWriter struct {
	header http.Header
	sent   http.Header
	status int
	body   *io.PipeWriter
	once   sync.Once
	ready  chan struct{}
}

func (writer *demoRemoteResponseWriter) Header() http.Header { return writer.header }

func (writer *demoRemoteResponseWriter) WriteHeader(status int) {
	writer.once.Do(func() {
		writer.status = status
		writer.sent = writer.header.Clone()
		close(writer.ready)
	})
}

func (writer *demoRemoteResponseWriter) Write(data []byte) (int, error) {
	writer.WriteHeader(http.StatusOK)
	return writer.body.Write(data)
}
