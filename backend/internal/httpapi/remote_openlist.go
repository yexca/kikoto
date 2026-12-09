package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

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

// openListSourceClient reads an OpenList source. Its works are the work
// folders its index holds (see openlist.Store); a work's id is derived from
// its code, so it stays the same across listings and restarts. Browsing and
// lookups read the index and never wait for the server; only a work's file
// tree and the health probe ask the server.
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

// openListScope names the settings a source's index is read under: the
// address, username, and root decide its rows, and the folder depth how far
// down they reach. The password signs the same account in, so it is not part
// of the scope.
func openListScope(source remoteSourceForUse) openlist.Scope {
	return openListScopeOf(source.ID, source.Endpoint.APIURL, source.Credential.Username, source.Config)
}

func openListScopeOf(sourceID int64, apiURL, username string, config fileSourceConfig) openlist.Scope {
	root := openlist.CleanRootPath(config.RootPath)
	return openlist.Scope{
		SourceID: sourceID,
		Key:      openListFingerprint(strings.TrimSpace(apiURL), strings.TrimSpace(username), root),
		Root:     root,
		Depth:    openlist.NormalizeScanDepth(config.ScanDepth),
	}
}

// errOpenListIndexIncomplete answers a lookup of a code an incomplete index
// does not hold: neither found nor absent, and not a failure of the source.
var errOpenListIndexIncomplete = &requestError{
	status: http.StatusConflict, code: "source_index_incomplete",
	message: "the source's index is incomplete, so it cannot say whether it has this work",
	cause:   openlist.ErrIndexIncomplete,
}

func openListSourcePrefix(sourceID int64) string {
	return strconv.FormatInt(sourceID, 10) + ":"
}

func openListFingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// forgetOpenListSource drops a source's session and base path after its
// settings change or it is deleted. Its index is kept in the database and
// follows its settings on its own (see applyOpenListSettings).
func (s *Server) forgetOpenListSource(sourceID int64) {
	s.openListTokens.ForgetPrefix(openListSourcePrefix(sourceID))
}

func (c *openListSourceClient) Health(ctx context.Context) error {
	if c.err != nil {
		return c.err
	}
	return c.client.Health(ctx, openListScope(c.source).Root)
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
// another order is not applied and the page says so. An index not built yet
// lists nothing.
func (c *openListSourceClient) ListWorksSortedSeeded(ctx context.Context, page int, pageSize int, keyword string, order string, direction string, _ string) (kikoeru.WorksPage, error) {
	var keywords []string
	if strings.TrimSpace(keyword) != "" {
		keywords = []string{keyword}
	}
	return c.ListWorksMatching(ctx, page, pageSize, keywords, order, direction)
}

// ListWorksMatching lists the indexed work folders whose code or name
// contains every keyword, ordered as ListWorksSortedSeeded orders them.
func (c *openListSourceClient) ListWorksMatching(ctx context.Context, page int, pageSize int, keywords []string, order string, direction string) (kikoeru.WorksPage, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	sortApplied := order == "" || order == "id" || order == "create_date"
	folders, total, err := c.server.openListIndex.ListWorks(ctx, openListScope(c.source), openlist.WorksQuery{
		Keywords: keywords, ByModified: order == "create_date", Descending: strings.EqualFold(direction, "desc"),
		Offset: (page - 1) * pageSize, Limit: pageSize,
	})
	if err != nil {
		return kikoeru.WorksPage{}, err
	}
	works := make([]kikoeru.Work, 0, len(folders))
	for _, folder := range folders {
		works = append(works, openListWork(folder))
	}
	return kikoeru.WorksPage{
		Works:       works,
		Pagination:  kikoeru.Pagination{CurrentPage: page, Page: page, PageSize: pageSize, Total: total, TotalCount: total},
		SortApplied: sortApplied,
	}, nil
}

func (c *openListSourceClient) PopularWorks(context.Context, int, int) (kikoeru.WorksPage, error) {
	return kikoeru.WorksPage{}, errRemoteCatalogUnsupported
}

// WorkInfo answers from the index: a code it holds is found, complete or
// not; a code a complete index lacks is not found; a code an incomplete index
// lacks is errOpenListIndexIncomplete, never an absence.
func (c *openListSourceClient) WorkInfo(ctx context.Context, code string) (kikoeru.Work, json.RawMessage, error) {
	folder, found, complete, err := c.server.openListIndex.LookupCode(ctx, openListScope(c.source), code)
	if err != nil {
		return kikoeru.Work{}, nil, err
	}
	if !found {
		if !complete {
			return kikoeru.Work{}, nil, errOpenListIndexIncomplete
		}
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
// server no longer has is a work the source no longer has (see
// dropMissingWork).
func (c *openListSourceClient) Tracks(ctx context.Context, id int64) ([]kikoeru.Track, json.RawMessage, error) {
	if c.err != nil {
		return nil, nil, c.err
	}
	scope := openListScope(c.source)
	folder, found, err := c.server.openListIndex.LookupID(ctx, scope, id)
	if err != nil {
		return nil, nil, err
	}
	if !found {
		return nil, nil, kikoeru.StatusError{Code: http.StatusNotFound}
	}
	nodes, err := openlist.Tree(ctx, c.client, folder.Path)
	if err != nil {
		if openlist.IsNotFound(err) {
			return nil, nil, c.dropMissingWork(ctx, scope, folder.Path, err)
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

// dropMissingWork settles a work whose tree the server answered as missing.
// That answer alone keeps the work: a storage that is down answers the same,
// and so does a file removed while the tree was read, so the tree's error
// stands. Only a listing that no longer holds the work folder (see
// openlist.FolderGone) makes it a work the source no longer has: it leaves
// the index and the answer is not found, and its parent folder is refreshed
// in the background, so the index is complete again once that listing ends.
func (c *openListSourceClient) dropMissingWork(ctx context.Context, scope openlist.Scope, folderPath string, treeErr error) error {
	gone, err := openlist.FolderGone(ctx, c.client, scope.Root, folderPath)
	if err != nil {
		return errors.Join(treeErr, err)
	}
	if !gone {
		return treeErr
	}
	parent, err := c.server.openListIndex.DropWork(context.WithoutCancel(ctx), scope, folderPath)
	if err != nil {
		return errors.Join(treeErr, err)
	}
	if parent != "" {
		c.server.refreshOpenListFolderSoon(context.WithoutCancel(ctx), c.source.ID, parent)
	}
	return kikoeru.StatusError{Code: http.StatusNotFound}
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
	return kikoeru.Work{ID: openlist.WorkID(folder.Code), Title: folder.Name, Name: folder.Name, SourceID: folder.Code}
}

// openListIndexRequestTimeout bounds one listing request of an index run,
// waiting for the source's request lane included. A server reading a large
// folder from its storage for the first time, or for a refresh, can take
// longer than the 20 seconds a browsing request is given.
const openListIndexRequestTimeout = time.Minute

// openListRunSource is a source an index run lists through: a background run
// takes the paced crawl lane, a one-folder refresh asked in Settings the
// interactive lane.
func (s *Server) openListRunSource(source remoteSourceForUse, class sourceRequestClass) (openlist.RunSource, error) {
	client, err := openlist.NewClient(source.Endpoint.APIURL, s.sourceClient(source, openListIndexRequestTimeout, class), openlist.Credentials{
		Username: source.Credential.Username, Password: source.Credential.Password,
	}, s.openListTokens, openListTokenKey(source))
	if err != nil {
		return openlist.RunSource{}, err
	}
	return openlist.RunSource{Scope: openListScope(source), Lister: openListRunLister{client: client}}, nil
}

// openListRunLister marks a request the source's origin asked to send later,
// which the request gate reports as sourceBackoffError, as rate limited, so
// the run stops instead of failing folder after folder.
type openListRunLister struct{ client *openlist.Client }

func (lister openListRunLister) List(ctx context.Context, dir string) ([]openlist.Entry, error) {
	entries, err := lister.client.List(ctx, dir)
	return entries, openListRunError(err)
}

func (lister openListRunLister) ListRefreshed(ctx context.Context, dir string) ([]openlist.Entry, bool, error) {
	entries, refreshed, err := lister.client.ListRefreshed(ctx, dir)
	return entries, refreshed, openListRunError(err)
}

func openListRunError(err error) error {
	var backoff sourceBackoffError
	if errors.As(err, &backoff) {
		return fmt.Errorf("%w: %w", openlist.ErrRateLimited, err)
	}
	return err
}

// planFolderSourceClauses plans a search of a source without a catalog, whose
// works are only folder names. Every code or text clause matches against them
// in the source's index. A clause on catalog data, such as a circle, tag, or
// rating, is decided at once because a folder carries none: one that excludes
// keeps every work and any other matches none. Only a clause on the library's
// own state, such as a personal tag, filters the listed works.
func planFolderSourceClauses(clauses []listSearchClause) remoteSourceQueryPlan {
	plan := remoteSourceQueryPlan{}
	for _, clause := range clauses {
		switch {
		case clause.Kind == "code" || clause.Kind == "text":
			plan.PushdownTerms = append(plan.PushdownTerms, remoteSourcePushdownQuery(clause))
			if plan.PushdownClause == nil {
				plan.PushdownQuery = remoteSourcePushdownQuery(clause)
				copyClause := clause
				plan.PushdownClause = &copyClause
			}
		case folderSourceLibraryClause(clause.Kind):
			plan.PostFilterClauses = append(plan.PostFilterClauses, clause)
		case remoteWorkSummaryMatchesClause(remoteWorkSummary{}, clause):
			// Nothing a folder carries can be excluded.
		default:
			plan.NoMatch = true
		}
	}
	return plan
}

// folderSourceLibraryClause reports a clause kind that reads the library's
// state of a work rather than the source's description of it.
func folderSourceLibraryClause(kind string) bool {
	switch kind {
	case "user_tag", "exclude_user_tag", "shelf":
		return true
	}
	return false
}

// remoteKeywordsLister is a source that matches several keywords at once,
// each against a work's code or name.
type remoteKeywordsLister interface {
	ListWorksMatching(ctx context.Context, page int, pageSize int, keywords []string, order string, direction string) (kikoeru.WorksPage, error)
}

// listRemoteSourcePage lists one page of a source's works for a search plan:
// all its keywords at once where the source can match them, otherwise its
// pushdown query.
func listRemoteSourcePage(ctx context.Context, client remoteSourceClient, page, pageSize int, plan remoteSourceQueryPlan, order, direction, seed string) (kikoeru.WorksPage, error) {
	if lister, ok := client.(remoteKeywordsLister); ok && len(plan.PushdownTerms) > 0 {
		return lister.ListWorksMatching(ctx, page, pageSize, plan.PushdownTerms, order, direction)
	}
	return client.ListWorksSortedSeeded(ctx, page, pageSize, plan.PushdownQuery, order, direction, seed)
}
