package openlist

import (
	"context"
	"errors"
	"hash/fnv"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/localfs"
	"github.com/yexca/kikoto/backend/internal/workcode"
)

const (
	// DefaultScanDepth is the folder depth below the root searched for work
	// folders when a source stores none, the local scan's default.
	DefaultScanDepth = 3
	// MaxScanDepth bounds the configured depth.
	MaxScanDepth = 8
	// maxTreeEntries bounds the files and folders read below one work folder.
	maxTreeEntries = 20000
	// maxTreeDepth bounds the folder depth read below one work folder.
	maxTreeDepth = 16
)

// ErrTooLarge reports a listing or tree above its bound. The listing is
// incomplete, so nothing may be concluded from what it lacks.
var ErrTooLarge = errors.New("openlist listing exceeds its bound")

// Lister lists one directory.
type Lister interface {
	List(ctx context.Context, dir string) ([]Entry, error)
}

// WorkFolder is a folder below the root whose name carries a catalog code.
type WorkFolder struct {
	Code string
	Name string
	Path string
	// Modified is the folder's modification time the server reported, or
	// the zero time.
	Modified time.Time
}

// NormalizeScanDepth returns a depth between 1 and MaxScanDepth, the default
// for an unset value.
func NormalizeScanDepth(depth *int) int {
	if depth == nil || *depth <= 0 {
		return DefaultScanDepth
	}
	if *depth > MaxScanDepth {
		return MaxScanDepth
	}
	return *depth
}

// FolderCode returns the catalog code a folder name carries, by the rule the
// local scan uses: the code is a word of its own. A custom work code exists
// only in a local library and is never read from a remote folder.
func FolderCode(name string) string {
	code, _ := localfs.ExtractWorkCode(name)
	return workcode.NormalizeCatalog(code)
}

// WorkID is a positive id derived from a work code, within the range a JSON
// number holds exactly. A source's works are addressed by it, so it stays the
// same across listings and restarts.
func WorkID(code string) int64 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(strings.ToUpper(code)))
	id := int64(hash.Sum64() & (1<<53 - 1))
	if id == 0 {
		return 1
	}
	return id
}

// listedChildren splits one directory listing into the work folders it holds
// and the other folders, by the local scan's rules: a folder whose name
// carries a code is a work folder, and ignored folder names are skipped. A
// name keeps its spaces, as the server gives it, so its path lists again; a
// name the listing repeats counts once.
func listedChildren(dir string, entries []Entry) (works []WorkFolder, dirs []string) {
	seen := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name
		if !entry.IsDir || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") || localfs.IsIgnoredDirectoryName(name) {
			continue
		}
		childPath := JoinPath(dir, name)
		if seen[childPath] {
			continue
		}
		seen[childPath] = true
		if code := FolderCode(name); code != "" {
			modified, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(entry.Modified))
			works = append(works, WorkFolder{Code: code, Name: name, Path: childPath, Modified: modified})
			continue
		}
		dirs = append(dirs, childPath)
	}
	return works, dirs
}

// TreeNode is a file or folder below a work folder. Path is the server path.
type TreeNode struct {
	Name     string
	Path     string
	IsDir    bool
	Size     int64
	Sign     string
	Children []TreeNode
}

// Tree lists everything below a work folder, folders before files and each
// group by name.
func Tree(ctx context.Context, lister Lister, folder string) ([]TreeNode, error) {
	count := 0
	return tree(ctx, lister, CleanPath(folder), 1, &count)
}

func tree(ctx context.Context, lister Lister, dir string, depth int, count *int) ([]TreeNode, error) {
	if depth > maxTreeDepth {
		return nil, ErrTooLarge
	}
	entries, err := lister.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	nodes := []TreeNode{}
	for _, entry := range entries {
		name := entry.Name
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
			continue
		}
		*count++
		if *count > maxTreeEntries {
			return nil, ErrTooLarge
		}
		node := TreeNode{Name: name, Path: JoinPath(dir, name), IsDir: entry.IsDir, Size: entry.Size, Sign: entry.Sign}
		if entry.IsDir {
			if node.Children, err = tree(ctx, lister, node.Path, depth+1, count); err != nil {
				return nil, err
			}
		}
		nodes = append(nodes, node)
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].IsDir != nodes[j].IsDir {
			return nodes[i].IsDir
		}
		return nodes[i].Name < nodes[j].Name
	})
	return nodes, nil
}

// An answer that a folder is missing does not say the folder is gone: a
// storage that is down answers the same way, and so does a file removed while
// a tree was read. Only a listing that holds other entries but no longer the
// folder says so.

// ancestorListing is the listing of the nearest ancestor of a folder that the
// server still answers for.
type ancestorListing struct {
	Dir string
	// Child is Dir's child on the way down to the folder: the folder itself,
	// or the highest of its ancestors that the server answered as missing.
	Child string
	// Levels is how far above the folder Dir is: 1 for its parent.
	Levels  int
	Entries []Entry
}

// listNearestAncestor lists the folder's parent and, while the server answers
// a folder as missing, the folder above it, up to root. found is false when
// none up to root answered.
func listNearestAncestor(ctx context.Context, list func(context.Context, string) ([]Entry, error), root, folder string) (listing ancestorListing, found bool, err error) {
	root, child := CleanPath(root), CleanPath(folder)
	for levels := 1; child != root && strings.HasPrefix(child, childPrefix(root)); levels++ {
		parent := path.Dir(child)
		entries, err := list(ctx, parent)
		if IsNotFound(err) {
			child = parent
			continue
		}
		if err != nil {
			return ancestorListing{}, false, err
		}
		return ancestorListing{Dir: parent, Child: child, Levels: levels, Entries: entries}, true, nil
	}
	return ancestorListing{}, false, nil
}

// dropsChild reports whether the listing says the folder on the way down is
// gone: it holds entries, and none of them is that folder. A listing that
// holds nothing at all says nothing, since OpenList lists a storage whose
// disk is not mounted as an empty folder.
func (listing ancestorListing) dropsChild() bool {
	if len(listing.Entries) == 0 {
		return false
	}
	for _, entry := range listing.Entries {
		name := entry.Name
		if entry.IsDir && name != "" && !strings.ContainsAny(name, "/\\") && JoinPath(listing.Dir, name) == listing.Child {
			return false
		}
	}
	return true
}

// FolderGone reports whether the server no longer has a folder below root: the
// listing of its nearest ancestor that the server answers for holds other
// entries but not the branch that held it. An error, an empty listing, or no
// ancestor up to root that answers leaves the question open, which is false.
func FolderGone(ctx context.Context, lister Lister, root, folder string) (bool, error) {
	listing, found, err := listNearestAncestor(ctx, lister.List, root, folder)
	if err != nil || !found {
		return false, err
	}
	return listing.dropsChild(), nil
}
