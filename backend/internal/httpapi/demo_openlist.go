package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/openlist"
	"github.com/yexca/kikoto/backend/internal/workcode"
)

// The simulated OpenList server holds the works drawn for the Demo OpenList
// source as work folders grouped by release year below one root:
//
//	/Voice Works/<year>/<work folder>/<the work's local files>
//
// A work folder keeps its local folder's name, so it carries the work's code
// as any scanned folder does. The server answers the OpenList API calls an
// OpenList source makes, as the guest, from the database at each request; a
// listing of a path it does not hold answers as OpenList's local storage
// does.
const (
	demoOpenListRootPath = "/Voice Works"
	// demoOpenListUndated holds the works without a release date.
	demoOpenListUndated = "Undated"
	// demoOpenListSign authorizes every download address it lists.
	demoOpenListSign = "demo"
	// demoOpenListIndexTimeout bounds the startup index rebuild.
	demoOpenListIndexTimeout = 2 * time.Minute
)

// demoOpenListFolder is one work folder of the simulated server.
type demoOpenListFolder struct {
	workID   int64
	name     string
	year     string
	modified string
}

// demoOpenListFolders lists the work folders, by year and then name.
func (s *Server) demoOpenListFolders(ctx context.Context) ([]demoOpenListFolder, error) {
	catalog, err := s.demoSourceCatalog(ctx, demoOpenListSourceCode)
	if err != nil {
		return nil, err
	}
	folders := make([]demoOpenListFolder, 0, len(catalog))
	for _, work := range catalog {
		local, releaseDate, err := s.demoRemoteWorkFolder(ctx, work.ID)
		if err != nil {
			return nil, err
		}
		name := path.Base(local)
		if local == "" || openlist.FolderCode(name) != workcode.NormalizeCatalog(work.SourceID) {
			name = work.SourceID
		}
		folder := demoOpenListFolder{workID: work.ID, name: name, year: demoOpenListUndated}
		if released, err := time.Parse(time.DateOnly, releaseDate[:min(len(releaseDate), len(time.DateOnly))]); err == nil {
			folder.year = released.Format("2006")
			folder.modified = released.UTC().Format(time.RFC3339)
		}
		folders = append(folders, folder)
	}
	slices.SortFunc(folders, func(left, right demoOpenListFolder) int {
		if order := strings.Compare(left.year, right.year); order != 0 {
			return order
		}
		return strings.Compare(left.name, right.name)
	})
	return folders, nil
}

// demoOpenListPath splits a server path below the root into the year, the
// work folder, and the path inside it; ok is false for a path outside it.
func demoOpenListPath(serverPath string) (year, folder, inside string, ok bool) {
	rest, ok := strings.CutPrefix(openlist.CleanPath(serverPath), demoOpenListRootPath+"/")
	if !ok {
		return "", "", "", false
	}
	parts := strings.SplitN(rest, "/", 3)
	year = parts[0]
	if len(parts) > 1 {
		folder = parts[1]
	}
	if len(parts) > 2 {
		inside = parts[2]
	}
	return year, folder, inside, true
}

// demoOpenListEntries lists one directory; found is false for a path the
// server does not hold.
func (s *Server) demoOpenListEntries(ctx context.Context, dir string) (entries []openlist.Entry, found bool, err error) {
	dir = openlist.CleanPath(dir)
	if dir == "/" {
		return []openlist.Entry{{Name: path.Base(demoOpenListRootPath), IsDir: true}}, true, nil
	}
	folders, err := s.demoOpenListFolders(ctx)
	if err != nil {
		return nil, false, err
	}
	if dir == demoOpenListRootPath {
		entries = []openlist.Entry{}
		for _, folder := range folders {
			if len(entries) == 0 || entries[len(entries)-1].Name != folder.year {
				entries = append(entries, openlist.Entry{Name: folder.year, IsDir: true})
			}
		}
		return entries, true, nil
	}
	year, name, inside, ok := demoOpenListPath(dir)
	if !ok {
		return nil, false, nil
	}
	for _, folder := range folders {
		if folder.year != year {
			continue
		}
		if name == "" {
			entries = append(entries, openlist.Entry{Name: folder.name, IsDir: true, Modified: folder.modified})
			found = true
			continue
		}
		if folder.name == name {
			return s.demoOpenListFolderEntries(ctx, folder, inside)
		}
	}
	return entries, found, nil
}

// demoOpenListFolderEntries lists a directory inside a work folder from the
// work's local files.
func (s *Server) demoOpenListFolderEntries(ctx context.Context, folder demoOpenListFolder, inside string) ([]openlist.Entry, bool, error) {
	files, err := s.demoRemoteWorkFiles(ctx, folder.workID)
	if err != nil {
		return nil, false, err
	}
	prefix := ""
	if inside != "" {
		prefix = inside + "/"
	}
	entries := []openlist.Entry{}
	seenDirs := map[string]bool{}
	found := inside == ""
	for _, file := range files {
		rest, ok := strings.CutPrefix(file.path, prefix)
		if !ok || rest == "" {
			continue
		}
		found = true
		if child, _, nested := strings.Cut(rest, "/"); nested {
			if !seenDirs[child] {
				seenDirs[child] = true
				entries = append(entries, openlist.Entry{Name: child, IsDir: true, Modified: folder.modified})
			}
			continue
		}
		entries = append(entries, openlist.Entry{
			Name: rest, Size: file.size.Int64, Modified: folder.modified, Sign: demoOpenListSign,
		})
	}
	return entries, found, nil
}

// writeDemoOpenListAnswer answers in OpenList's envelope.
func writeDemoOpenListAnswer(w http.ResponseWriter, code int, message string, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "message": message, "data": data})
}

// serveDemoOpenListMe answers the guest, whose listings start at the server's
// own root.
func serveDemoOpenListMe(w http.ResponseWriter, _ *http.Request) {
	writeDemoOpenListAnswer(w, http.StatusOK, "success", map[string]any{"base_path": "/", "username": "guest"})
}

func (s *Server) serveDemoOpenListList(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Path    string `json:"path"`
		Page    int    `json:"page"`
		PerPage int    `json:"per_page"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request); err != nil {
		writeDemoOpenListAnswer(w, http.StatusBadRequest, "invalid request", nil)
		return
	}
	entries, found, err := s.demoOpenListEntries(r.Context(), request.Path)
	if err != nil {
		writeDemoOpenListAnswer(w, http.StatusInternalServerError, "listing unavailable", nil)
		return
	}
	if !found {
		writeDemoOpenListAnswer(w, http.StatusInternalServerError, "failed get objs: object not found", nil)
		return
	}
	total := len(entries)
	if request.PerPage > 0 {
		start := min(max(request.Page-1, 0)*request.PerPage, total)
		entries = entries[start:min(start+request.PerPage, total)]
	}
	writeDemoOpenListAnswer(w, http.StatusOK, "success", map[string]any{"content": entries, "total": total})
}

// serveDemoOpenListDownload serves a file a listing named, with the sign the
// listing gave it.
func (s *Server) serveDemoOpenListDownload(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("sign") != demoOpenListSign {
		http.Error(w, "sign mismatch", http.StatusUnauthorized)
		return
	}
	year, name, inside, ok := demoOpenListPath(r.PathValue("path"))
	if !ok || name == "" || inside == "" {
		http.NotFound(w, r)
		return
	}
	folders, err := s.demoOpenListFolders(r.Context())
	if err != nil {
		http.Error(w, "listing unavailable", http.StatusInternalServerError)
		return
	}
	for _, folder := range folders {
		if folder.year != year || folder.name != name {
			continue
		}
		files, err := s.demoRemoteWorkFiles(r.Context(), folder.workID)
		if err != nil {
			http.Error(w, "listing unavailable", http.StatusInternalServerError)
			return
		}
		for _, file := range files {
			if file.path == inside {
				s.serveDemoSourceFile(w, r, demoOpenListSourceCode, file.locationID)
				return
			}
		}
	}
	http.NotFound(w, r)
}

// prepareDemoOpenListIndex rebuilds the Demo OpenList source's index against
// the simulated server and waits for it, so the source's works, index panel,
// and lookups answer at once.
func (s *Server) prepareDemoOpenListIndex(ctx context.Context) error {
	sourceID, err := s.demoSourceID(ctx, demoOpenListSourceCode)
	if err != nil || sourceID == 0 {
		return err
	}
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if err != nil {
		return err
	}
	runSource, err := s.openListRunSource(source, sourceRequestCrawl)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, demoOpenListIndexTimeout)
	defer cancel()
	// A run never applies settings, so the index follows the seeded source
	// first. The simulated server holds exactly the drawn works, so a root it
	// lists as empty is a draw without dated or undated works, not a storage
	// that is down.
	if _, err := s.openListIndex.Configure(ctx, runSource.Scope); err != nil {
		return err
	}
	if err := s.openListIndex.Start(ctx, runSource, openlist.RunRequest{Kind: openlist.RunRebuild, AcceptEmpty: true}); err != nil {
		return err
	}
	if err := s.openListIndex.Wait(ctx, sourceID); err != nil {
		return err
	}
	summary, err := s.openListIndex.Summary(ctx, openListScope(source))
	if err != nil {
		return err
	}
	if summary.Status != openlist.IndexComplete {
		return fmt.Errorf("index is %s", summary.Status)
	}
	return nil
}
