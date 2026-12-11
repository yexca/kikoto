package localfs

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func TestDiscoverCustomWorkCandidatesExcludesWorkFoldersAndTheirRelatives(t *testing.T) {
	root := t.TempDir()
	code := testfixture.WorkCode(testfixture.PrefixRJ, 0)
	writeFile(t, filepath.Join(root, "Example Work 1", "track01.mp3"))
	writeFile(t, filepath.Join(root, "Shelf", "Example Work 2", "track01.mp3"))
	writeFile(t, filepath.Join(root, "Collection", code+" Example Work", "Extras", "track01.mp3"))
	writeFile(t, filepath.Join(root, ".hidden", "Example Work 3", "track01.mp3"))
	writeFile(t, filepath.Join(root, ".kikoto-staging", "Example Work 4", "track01.mp3"))
	writeFile(t, filepath.Join(root, "Deep", "Level 2", "Level 3", "track01.mp3"))

	discovery, err := DiscoverCustomWorkCandidates(root, Options{ScanDepth: 2})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, candidate := range discovery.Candidates {
		got = append(got, candidate.RelPath)
	}
	// Collection holds a work folder, Extras lies inside one, hidden and
	// Kikoto folders are skipped, and Level 3 is deeper than the scan.
	want := []string{"Deep", "Deep/Level 2", "Example Work 1", "Shelf", "Shelf/Example Work 2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(discovery.Codes, map[string]bool{code: true}) {
		t.Fatalf("codes = %v, want %s", discovery.Codes, code)
	}
}

func TestDiscoverCustomWorkCandidatesLeavesOutUnreadableFoldersAndTheirAncestors(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced here")
	}
	root := t.TempDir()
	code := testfixture.WorkCode(testfixture.PrefixRJ, 1)
	writeFile(t, filepath.Join(root, "Example Work 1", "track01.mp3"))
	writeFile(t, filepath.Join(root, "Shelf", "Locked", code, "track01.mp3"))
	locked := filepath.Join(root, "Shelf", "Locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	discovery, err := DiscoverCustomWorkCandidates(root, Options{ScanDepth: 3})
	if err != nil {
		t.Fatalf("one unreadable folder stopped discovery: %v", err)
	}
	got := []string{}
	for _, candidate := range discovery.Candidates {
		got = append(got, candidate.RelPath)
	}
	// Locked may hold a work folder, so neither it nor Shelf, which would
	// carry it along, can become a custom work.
	if want := []string{"Example Work 1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
}

func TestCustomWorkCandidateAtAgreesWithTheFullWalk(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{
		"Example Work 1",
		"Shelf/Example Work 2",
		"Collection/" + testfixture.WorkCode(testfixture.PrefixRJ, 0) + " Example Work/Extras",
		".hidden/Example Work 3",
		".kikoto-staging/Example Work 4",
		"#recycle/Example Work 5",
		"Deep/Level 2/Level 3/Level 4",
		"Pool A/Shelf/Example Work 6",
		"Pool A/Holder/Inner/" + testfixture.WorkCode(testfixture.PrefixRJ, 1),
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(folder), "track01.mp3"))
	}
	// A link to a folder is never walked into.
	if err := os.Symlink(filepath.Join(root, "Example Work 1"), filepath.Join(root, "Shelf", "Linked")); err != nil {
		t.Skipf("directory symlinks are unavailable: %v", err)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		writeFile(t, filepath.Join(root, "Pool A", "Locked", "Inner", "track01.mp3"))
		locked := filepath.Join(root, "Pool A", "Locked")
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	}

	paths := []string{
		"", "Missing", "example work 1", "/Example Work 1", "Example Work 1/",
		"Shelf/../Example Work 1", "Shelf//Example Work 2", `Shelf\Example Work 2`,
		"Shelf/Linked", "Pool A/Locked/Inner",
	}
	if err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return filepath.SkipDir
		}
		if entry.IsDir() && current != root {
			rel, _ := filepath.Rel(root, current)
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	for _, options := range []Options{{ScanDepth: 2}, {ScanDepth: 4}, {ScanDepth: 4, SubRoots: []string{"Pool A"}}} {
		discovery, err := DiscoverCustomWorkCandidates(root, options)
		if err != nil {
			t.Fatal(err)
		}
		listed := map[string]CustomWorkCandidate{}
		for _, candidate := range discovery.Candidates {
			listed[candidate.RelPath] = candidate
		}
		for _, rel := range paths {
			candidate, ok, err := CustomWorkCandidateAt(root, rel, options)
			if err != nil {
				t.Fatalf("%+v: candidate at %q: %v", options, rel, err)
			}
			want, wantOK := listed[rel]
			if ok != wantOK || candidate != want {
				t.Fatalf("%+v: candidate at %q = %#v, %t; the full walk gives %#v, %t", options, rel, candidate, ok, want, wantOK)
			}
		}
	}
}

// The custom-work picker lists the folders below a data root reached through a
// link, as the scan does.
func TestDiscoverCustomWorkCandidatesWalksALinkedDataRoot(t *testing.T) {
	target := t.TempDir()
	writeFile(t, filepath.Join(target, "Example Work 1", "track01.mp3"))
	root := filepath.Join(t.TempDir(), "data")
	linkDirectoryForTest(t, target, root)

	discovery, err := DiscoverCustomWorkCandidates(root, Options{ScanDepth: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(discovery.Candidates) != 1 || discovery.Candidates[0].RelPath != "Example Work 1" ||
		discovery.Candidates[0].AbsPath != filepath.Join(root, "Example Work 1") {
		t.Fatalf("candidates below a linked data root = %+v", discovery.Candidates)
	}
}
