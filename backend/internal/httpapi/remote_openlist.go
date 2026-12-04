package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/fnv"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// remoteSourceClient is what the remote layer asks a source: whether it is
// reachable, which works it lists, one work by code, and a work's file tree.
// A Kikoeru-compatible source answers from its catalog; an OpenList source
// answers from the work folders below its root. Catalog-only requests, such as
// popular works, are asked only of a source whose type has a catalog.
type remoteSourceClient interface {
	Health(ctx context.Context) error
	ListWorks(ctx context.Context, page int, pageSize int, keyword string) (kikoeru.WorksPage, error)
	ListWorksSorted(ctx context.Context, page int, pageSize int, keyword string, order string, direction string) (kikoeru.WorksPage, error)
	ListWorksSortedSeeded(ctx context.Context, page int, pageSize int, keyword string, order string, direction string, seed string) (kikoeru.WorksPage, error)
	PopularWorks(ctx context.Context, page int, pageSize int) (kikoeru.WorksPage, error)
	WorkInfo(ctx context.Context, code string) (kikoeru.Work, json.RawMessage, error)
	Tracks(ctx context.Context, id int64) ([]kikoeru.Track, json.RawMessage, error)
	FindWorkByCode(ctx context.Context, code string) (kikoeru.Work, json.RawMessage, error)
}

var _ remoteSourceClient = (*kikoeru.Client)(nil)

// errRemoteCatalogUnsupported answers a catalog request to a source without a
// catalog.
var errRemoteCatalogUnsupported = errors.New("remote source has no work catalog")

// sourceHasCatalog reports whether a source's type describes works, not only
// the folders that hold them.
func sourceHasCatalog(sourceType string) bool {
	return filesource.HasCatalog(sourceType)
}

// openListSourceClient reads an OpenList source. Its works are the folders
// below the configured root whose names carry a catalog code; a work's id is
// derived from its code, so it stays the same across crawls and restarts.
type openListSourceClient struct {
	server *Server
	source remoteSourceForUse
	client *openlist.Client
	err    error
}

func (s *Server) openListClientForSource(source remoteSourceForUse, httpClient *http.Client) *openListSourceClient {
	client, err := openlist.NewClient(source.Endpoint.APIURL, httpClient, openlist.Credentials{
		Username: source.Credential.Username, Password: source.Credential.Password,
	}, s.openListTokens, openListTokenKey(source))
	return &openListSourceClient{server: s, source: source, client: client, err: err}
}

// openListTokenKey names a source's session by its origin and sign-in, so a
// changed address or password never reuses a session.
func openListTokenKey(source remoteSourceForUse) string {
	return openListSourcePrefix(source.ID) + openListFingerprint(source.Endpoint.APIURL, source.Credential.Username, source.Credential.Password)
}

// openListIndexKey names the settings an index depends on.
func openListIndexKey(source remoteSourceForUse) string {
	return openListFingerprint(source.Endpoint.APIURL, source.Credential.Username, source.Credential.Password,
		source.Config.RootPath, strconv.Itoa(openlist.NormalizeScanDepth(source.Config.ScanDepth)))
}

func openListSourcePrefix(sourceID int64) string {
	return strconv.FormatInt(sourceID, 10) + ":"
}

func openListFingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// forgetOpenListSource drops a source's index and session after its settings
// change or it is deleted.
func (s *Server) forgetOpenListSource(sourceID int64) {
	s.openListIndexes.Forget(sourceID)
	s.openListTokens.ForgetPrefix(openListSourcePrefix(sourceID))
}

func (c *openListSourceClient) Health(ctx context.Context) error {
	if c.err != nil {
		return c.err
	}
	return c.client.Health(ctx, c.source.Config.RootPath)
}

func (c *openListSourceClient) index(ctx context.Context) (openlist.Index, error) {
	if c.err != nil {
		return openlist.Index{}, c.err
	}
	return c.server.openListIndexes.Get(ctx, c.source.ID, openListIndexKey(c.source), func(ctx context.Context) (openlist.Index, error) {
		return openlist.Crawl(ctx, c.client, c.source.Config.RootPath, openlist.NormalizeScanDepth(c.source.Config.ScanDepth))
	})
}

func (c *openListSourceClient) ListWorks(ctx context.Context, page int, pageSize int, keyword string) (kikoeru.WorksPage, error) {
	return c.ListWorksSortedSeeded(ctx, page, pageSize, keyword, "", "", "")
}

func (c *openListSourceClient) ListWorksSorted(ctx context.Context, page int, pageSize int, keyword string, order string, direction string) (kikoeru.WorksPage, error) {
	return c.ListWorksSortedSeeded(ctx, page, pageSize, keyword, order, direction, "")
}

// ListWorksSortedSeeded lists the indexed work folders whose code or name
// contains the keyword, by code or, for the recent order, by the folder's
// modification time. The folders carry no release date, rating, or sales, so
// another order is not applied and the page says so.
func (c *openListSourceClient) ListWorksSortedSeeded(ctx context.Context, page int, pageSize int, keyword string, order string, direction string, _ string) (kikoeru.WorksPage, error) {
	index, err := c.index(ctx)
	if err != nil {
		return kikoeru.WorksPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	needle := strings.ToLower(strings.TrimSpace(keyword))
	matched := []openlist.WorkFolder{}
	for _, folder := range index.Works() {
		if needle == "" || strings.Contains(strings.ToLower(folder.Code), needle) || strings.Contains(strings.ToLower(folder.Name), needle) {
			matched = append(matched, folder)
		}
	}
	descending := strings.EqualFold(direction, "desc")
	sortApplied := true
	switch order {
	case "", "id":
		if descending {
			sort.SliceStable(matched, func(i, j int) bool { return matched[i].Code > matched[j].Code })
		}
	case "create_date":
		sort.SliceStable(matched, func(i, j int) bool {
			if descending {
				return matched[i].Modified.After(matched[j].Modified)
			}
			return matched[i].Modified.Before(matched[j].Modified)
		})
	default:
		sortApplied = false
	}
	start := min((page-1)*pageSize, len(matched))
	end := min(start+pageSize, len(matched))
	works := make([]kikoeru.Work, 0, end-start)
	for _, folder := range matched[start:end] {
		works = append(works, openListWork(folder))
	}
	return kikoeru.WorksPage{
		Works:       works,
		Pagination:  kikoeru.Pagination{CurrentPage: page, Page: page, PageSize: pageSize, Total: len(matched), TotalCount: len(matched)},
		SortApplied: sortApplied,
	}, nil
}

func (c *openListSourceClient) PopularWorks(context.Context, int, int) (kikoeru.WorksPage, error) {
	return kikoeru.WorksPage{}, errRemoteCatalogUnsupported
}

// WorkInfo answers from a complete index: a code no folder carries is not
// found; an index that cannot be built is a failure, never an absence.
func (c *openListSourceClient) WorkInfo(ctx context.Context, code string) (kikoeru.Work, json.RawMessage, error) {
	index, err := c.index(ctx)
	if err != nil {
		return kikoeru.Work{}, nil, err
	}
	folder, ok := index.Lookup(code)
	if !ok {
		return kikoeru.Work{}, nil, kikoeru.StatusError{Code: http.StatusNotFound}
	}
	work := openListWork(folder)
	raw, err := json.Marshal(work)
	return work, raw, err
}

func (c *openListSourceClient) FindWorkByCode(ctx context.Context, code string) (kikoeru.Work, json.RawMessage, error) {
	work, raw, err := c.WorkInfo(ctx, code)
	if kikoeru.IsNotFound(err) {
		return kikoeru.Work{}, nil, kikoeru.ErrWorkNotFound
	}
	return work, raw, err
}

// Tracks lists the work folder of the indexed work with the id. A folder the
// server no longer has drops the index, so the next lookup crawls again.
func (c *openListSourceClient) Tracks(ctx context.Context, id int64) ([]kikoeru.Track, json.RawMessage, error) {
	index, err := c.index(ctx)
	if err != nil {
		return nil, nil, err
	}
	var folder openlist.WorkFolder
	found := false
	for _, candidate := range index.Works() {
		if openListWorkID(candidate.Code) == id {
			folder, found = candidate, true
			break
		}
	}
	if !found {
		return nil, nil, kikoeru.StatusError{Code: http.StatusNotFound}
	}
	nodes, err := openlist.Tree(ctx, c.client, folder.Path)
	if err != nil {
		if openlist.IsNotFound(err) {
			c.server.openListIndexes.Forget(c.source.ID)
		}
		return nil, nil, err
	}
	// Listing paths are below the account's base path; download links and
	// their signs name the full server path.
	base, err := c.client.BasePath(ctx)
	if err != nil {
		return nil, nil, err
	}
	tracks := c.tracks(nodes, base)
	raw, err := json.Marshal(tracks)
	return tracks, raw, err
}

func (c *openListSourceClient) tracks(nodes []openlist.TreeNode, base string) []kikoeru.Track {
	tracks := make([]kikoeru.Track, 0, len(nodes))
	for _, node := range nodes {
		track := kikoeru.Track{Title: node.Name}
		if node.IsDir {
			track.Type = "folder"
			track.Children = c.tracks(node.Children, base)
		} else {
			size := node.Size
			if size >= 0 {
				track.Size = &size
			}
			track.MediaDownloadURL = c.client.DownloadURL(openlist.ServerPath(base, node.Path), node.Sign)
			track.MediaStreamURL = track.MediaDownloadURL
		}
		tracks = append(tracks, track)
	}
	return tracks
}

// openListWork describes a work folder as a remote work: its code and its
// folder name, nothing a catalog would add.
func openListWork(folder openlist.WorkFolder) kikoeru.Work {
	return kikoeru.Work{ID: openListWorkID(folder.Code), Title: folder.Name, Name: folder.Name, SourceID: folder.Code}
}

// openListWorkID is a positive id derived from a work code, within the range
// a JSON number holds exactly.
func openListWorkID(code string) int64 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(strings.ToUpper(code)))
	id := int64(hash.Sum64() & (1<<53 - 1))
	if id == 0 {
		return 1
	}
	return id
}

// planFolderSourceClauses plans a search of a source without a catalog: only
// a code or text matches against its folder names, and every other clause
// filters the listed works.
func planFolderSourceClauses(clauses []listSearchClause) remoteSourceQueryPlan {
	plan := remoteSourceQueryPlan{}
	for _, clause := range clauses {
		if plan.PushdownClause == nil && (clause.Kind == "code" || clause.Kind == "text") {
			plan.PushdownQuery = remoteSourcePushdownQuery(clause)
			copyClause := clause
			plan.PushdownClause = &copyClause
			continue
		}
		plan.PostFilterClauses = append(plan.PostFilterClauses, clause)
	}
	return plan
}
