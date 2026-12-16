package localfs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"unicode"

	"github.com/yexca/kikoto/backend/internal/workcode"
)

var (
	catalogCodePattern = regexp.MustCompile(`(?i)(` + workcode.CatalogPrefixAlternation + `)[\s_-]?(` + workcode.Digits + `)`)
	// customCodePattern matches only the bracketed code Kikoto appends to a
	// custom work's folder name, such as "Example Work [KT00000001]", so a
	// word or number that happens to follow "kt" names no work.
	customCodePattern = regexp.MustCompile(`(?i)\[(` + workcode.CustomPrefix + `)(` + workcode.CustomDigitsPattern + `)\]`)
)

type WorkFolder struct {
	Code    string
	Title   string
	AbsPath string
	RelPath string
	Depth   int
	Files   []LocalFile
}

type LocalFile struct {
	AbsPath         string
	RelPath         string
	WorkRelPath     string
	Title           string
	Extension       string
	SizeBytes       int64
	FileVersion     string
	DurationSeconds *int64
	HasAudio        *bool
}

type Summary struct {
	CandidateFolders int
	DetectedWorks    int
	ScannedFiles     int
	AmbiguousFolders []string
	DuplicateGroups  []DuplicateGroup
	// UnreadableFolders are slash-separated folders below the root that the
	// walk could not read and skipped. Like folders deeper than the scan depth
	// they are unseen: nothing at or below them may be marked missing.
	UnreadableFolders []string
}

type DuplicateGroup struct {
	Code    string
	Folders []WorkFolder
}

type Options struct {
	ScanDepth       int
	AudioExtensions []string
	// SubRoots limits discovery to these slash-separated directories below
	// the root, such as the online storage pools. Depth, relative paths, and
	// duplicate detection still refer to the root. Empty walks the root.
	SubRoots []string
}

func Discover(root string, options Options) ([]WorkFolder, Summary, error) {
	workFolders, summary, err := DiscoverFolders(root, options)
	if err != nil {
		return nil, Summary{}, err
	}
	for i := range workFolders {
		files, err := CollectWorkFiles(root, workFolders[i].AbsPath)
		if err != nil {
			return nil, Summary{}, err
		}
		workFolders[i].Files = files
		summary.ScannedFiles += len(files)
	}
	return workFolders, summary, nil
}

func DiscoverFolders(root string, options Options) ([]WorkFolder, Summary, error) {
	if options.ScanDepth <= 0 {
		options.ScanDepth = 3
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, Summary{}, err
	}

	var summary Summary
	var candidates []WorkFolder
	unreadable := unreadableFolders{root: absRoot}
	visit := func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return unreadable.skip(path, entry, walkErr)
		}
		if !entry.IsDir() {
			return nil
		}
		if path != absRoot && IsIgnoredDirectoryName(entry.Name()) {
			return filepath.SkipDir
		}

		depth, rel, err := relativeDepth(absRoot, path)
		if err != nil {
			return err
		}
		if depth == 0 {
			return nil
		}
		if depth > options.ScanDepth {
			return filepath.SkipDir
		}

		code, ambiguous := ExtractWorkCode(entry.Name())
		if code == "" {
			return nil
		}
		if ambiguous {
			summary.AmbiguousFolders = append(summary.AmbiguousFolders, rel)
		}

		candidates = append(candidates, WorkFolder{
			Code:    code,
			Title:   strings.TrimSpace(entry.Name()),
			AbsPath: path,
			RelPath: filepath.ToSlash(rel),
			Depth:   depth,
		})
		return nil
	}
	starts, err := discoveryStarts(absRoot, options.SubRoots)
	if err != nil {
		return nil, Summary{}, err
	}
	for _, start := range starts {
		if err := walkDiscoveryStart(absRoot, start, visit, &unreadable); err != nil {
			return nil, Summary{}, err
		}
	}

	candidates = unreadable.withoutCandidatesInside(candidates)
	summary.UnreadableFolders = unreadable.list()
	summary.CandidateFolders = len(candidates)
	workFolders := chooseOutermost(candidates)
	summary.DuplicateGroups = duplicateGroups(workFolders)

	sort.Slice(workFolders, func(i, j int) bool {
		return workFolders[i].RelPath < workFolders[j].RelPath
	})
	summary.DetectedWorks = len(workFolders)
	return workFolders, summary, nil
}

// walkDiscoveryStart walks one discovery start. filepath.WalkDir does not
// descend into a start that is a link, so a link would hide everything below
// it. The configured data root may be reached through a link: the walk reads
// its target and reports paths below the configured root. Any other start that
// is not itself a directory, such as a storage pool replaced by a link, is not
// followed; it is recorded unreadable, so nothing below it is marked missing.
func walkDiscoveryStart(absRoot string, start string, visit fs.WalkDirFunc, unreadable *unreadableFolders) error {
	info, err := os.Lstat(start)
	if err != nil || info.IsDir() {
		return walkDir(start, visit)
	}
	if !sameFilesystemPath(start, absRoot) {
		unreadable.add(start)
		return nil
	}
	return walkFollowingDataRoot(absRoot, start, visit)
}

// walkFollowingDataRoot walks start like filepath.WalkDir, except that a start
// that is the configured data root reached through a link is walked through
// that link, with paths reported below the configured root. os.DirFS opens its
// root by following the link, including a Windows junction, and reads every
// entry below it without following links.
func walkFollowingDataRoot(absRoot string, start string, visit fs.WalkDirFunc) error {
	if info, err := os.Lstat(start); err == nil && !info.IsDir() && sameFilesystemPath(start, absRoot) {
		return fs.WalkDir(os.DirFS(start), ".", func(name string, entry fs.DirEntry, walkErr error) error {
			return visit(filepath.Join(start, filepath.FromSlash(name)), entry, walkErr)
		})
	}
	return walkDir(start, visit)
}

func discoveryStarts(absRoot string, subRoots []string) ([]string, error) {
	if len(subRoots) == 0 {
		return []string{absRoot}, nil
	}
	starts := make([]string, 0, len(subRoots))
	for _, subRoot := range subRoots {
		rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(subRoot)))
		if rel == "." {
			starts = append(starts, absRoot)
			continue
		}
		start := filepath.Join(absRoot, rel)
		if filepath.IsAbs(rel) || !isAncestorOrSame(absRoot, start) || isKikotoInternalDirectory(filepath.Base(start)) {
			return nil, invalidChangedPath(subRoot)
		}
		starts = append(starts, start)
	}
	return starts, nil
}

// DiscoverChangedFolders resolves work roots touched by a bounded set of
// relative filesystem paths. It walks only changed directory subtrees and the
// candidate ancestors of each path; it never traverses an unaffected work's
// media tree.
func DiscoverChangedFolders(root string, options Options, changedPaths []string) ([]WorkFolder, Summary, error) {
	discovery, err := newChangedFolderDiscovery(root, options.ScanDepth)
	if err != nil {
		return nil, Summary{}, err
	}
	scopes := map[string]string{}

	for _, changedPath := range changedPaths {
		absPath, rel, err := discovery.resolveChangedPath(changedPath)
		if err != nil {
			return nil, Summary{}, err
		}
		if err := discovery.addAncestorCandidates(rel); err != nil {
			return nil, Summary{}, err
		}
		if IsIgnoredPath(rel) {
			// Only the ancestors before the ignored part can name a work.
			continue
		}
		isDirectory, err := changedPathIsDirectory(absPath)
		if isSkippableWalkError(err) {
			discovery.unreadable.add(absPath)
			continue
		}
		if err != nil {
			return nil, Summary{}, err
		}
		if isDirectory {
			// Filesystem paths can differ only by case; work-code folding does
			// not apply to directory identity.
			scopes[absPath] = absPath
		}
	}

	for _, scope := range minimalChangedScopes(scopes) {
		if err := discovery.walkScope(scope); err != nil {
			return nil, Summary{}, err
		}
	}
	return discovery.result()
}

type changedFolderDiscovery struct {
	absRoot    string
	scanDepth  int
	candidates map[string]WorkFolder
	ambiguous  map[string]bool
	unreadable unreadableFolders
}

func newChangedFolderDiscovery(root string, scanDepth int) (*changedFolderDiscovery, error) {
	if scanDepth <= 0 {
		scanDepth = 3
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &changedFolderDiscovery{
		absRoot: absRoot, scanDepth: scanDepth,
		candidates: map[string]WorkFolder{}, ambiguous: map[string]bool{},
		unreadable: unreadableFolders{root: absRoot},
	}, nil
}

func (discovery *changedFolderDiscovery) resolveChangedPath(changedPath string) (string, string, error) {
	rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(changedPath)))
	if rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", invalidChangedPath(changedPath)
	}
	absPath := filepath.Clean(filepath.Join(discovery.absRoot, rel))
	if !isAncestorOrSame(discovery.absRoot, absPath) {
		return "", "", invalidChangedPath(changedPath)
	}
	return absPath, rel, nil
}

func invalidChangedPath(path string) error {
	return &fs.PathError{Op: "resolve changed path", Path: path, Err: fs.ErrInvalid}
}

func (discovery *changedFolderDiscovery) addAncestorCandidates(rel string) error {
	ancestor := discovery.absRoot
	parts := strings.Split(rel, string(filepath.Separator))
	for index, part := range parts {
		if index >= discovery.scanDepth || IsIgnoredDirectoryName(part) {
			break
		}
		ancestor = filepath.Join(ancestor, part)
		if err := discovery.addCandidate(ancestor); err != nil {
			return err
		}
	}
	return nil
}

func changedPathIsDirectory(path string) (bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

func minimalChangedScopes(scopes map[string]string) []string {
	scopePaths := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		scopePaths = append(scopePaths, scope)
	}
	sort.Slice(scopePaths, func(i, j int) bool { return len(scopePaths[i]) < len(scopePaths[j]) })
	selected := make([]string, 0, len(scopePaths))
	for _, scope := range scopePaths {
		covered := false
		for _, parent := range selected {
			if isAncestorOrSame(parent, scope) {
				covered = true
				break
			}
		}
		if !covered {
			selected = append(selected, scope)
		}
	}
	return selected
}

func (discovery *changedFolderDiscovery) walkScope(scope string) error {
	return walkFollowingDataRoot(discovery.absRoot, scope, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if entry == nil && errors.Is(walkErr, fs.ErrNotExist) {
				// The changed directory was removed again; its ancestors were
				// already considered.
				return nil
			}
			return discovery.unreadable.skip(path, entry, walkErr)
		}
		if !entry.IsDir() {
			return nil
		}
		if path != discovery.absRoot && IsIgnoredDirectoryName(entry.Name()) {
			return filepath.SkipDir
		}
		depth, _, err := relativeDepth(discovery.absRoot, path)
		if err != nil {
			return err
		}
		if depth > discovery.scanDepth {
			return filepath.SkipDir
		}
		return discovery.addCandidate(path)
	})
}

func (discovery *changedFolderDiscovery) addCandidate(path string) error {
	depth, rel, err := relativeDepth(discovery.absRoot, path)
	if err != nil {
		return err
	}
	if depth <= 0 || depth > discovery.scanDepth {
		return nil
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if isSkippableWalkError(err) {
		discovery.unreadable.add(path)
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}
	code, hasMultipleCodes := ExtractWorkCode(filepath.Base(path))
	if code == "" {
		return nil
	}
	cleanPath := filepath.Clean(path)
	discovery.candidates[cleanPath] = WorkFolder{
		Code: code, Title: strings.TrimSpace(filepath.Base(path)), AbsPath: cleanPath,
		RelPath: filepath.ToSlash(rel), Depth: depth,
	}
	if hasMultipleCodes {
		discovery.ambiguous[filepath.ToSlash(rel)] = true
	}
	return nil
}

func (discovery *changedFolderDiscovery) result() ([]WorkFolder, Summary, error) {
	candidateList := make([]WorkFolder, 0, len(discovery.candidates))
	for _, candidate := range discovery.candidates {
		candidateList = append(candidateList, candidate)
	}
	candidateList = discovery.unreadable.withoutCandidatesInside(candidateList)
	workFolders := chooseOutermost(candidateList)
	sort.Slice(workFolders, func(i, j int) bool { return workFolders[i].RelPath < workFolders[j].RelPath })
	ambiguousFolders := make([]string, 0, len(discovery.ambiguous))
	for rel := range discovery.ambiguous {
		ambiguousFolders = append(ambiguousFolders, rel)
	}
	sort.Strings(ambiguousFolders)
	return workFolders, Summary{
		CandidateFolders: len(candidateList), DetectedWorks: len(workFolders),
		AmbiguousFolders: ambiguousFolders, DuplicateGroups: duplicateGroups(workFolders),
		UnreadableFolders: discovery.unreadable.list(),
	}, nil
}

func isKikotoInternalDirectory(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case ".kikoto-staging", ".kikoto-backup", ".kikoto-trash":
		return true
	default:
		return false
	}
}

// IsIgnoredDirectoryName reports whether every library walk skips a directory:
// Kikoto's own publication directories, and the metadata, recycle, and
// snapshot directories that NAS systems and operating systems add, such as
// Synology's @eaDir, which can carry a work folder's name. Nothing inside a
// skipped directory is discovered or indexed, and inside a work root that is
// read it holds no file of the work. A directory that can hold the user's
// files, such as a recycle bin, is unseen: a work root recorded in it keeps its
// state. A metadata directory (IsMetadataDirectoryName) is not.
func IsIgnoredDirectoryName(name string) bool {
	if isKikotoInternalDirectory(name) || IsMetadataDirectoryName(name) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "#recycle", "#snapshot", "$recycle.bin", "system volume information", "lost+found":
		return true
	}
	return strings.HasPrefix(lower, ".trash-")
}

// IsMetadataDirectoryName reports whether an ignored directory only holds the
// metadata a NAS or operating system keeps beside files and never the user's
// files: Synology's @eaDir and an archive's __MACOSX. The other ignored
// directories, such as recycle bins, snapshots, and lost+found, can hold them.
func IsMetadataDirectoryName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "@eadir", "__macosx":
		return true
	}
	return false
}

// IsMetadataPath reports whether a slash- or OS-separated path lies in a
// metadata directory and in no ignored directory that can hold the user's
// files. Nothing there is a work folder, so a recorded work root at such a
// path is absent wherever a scan can see the folder that holds it.
func IsMetadataPath(path string) bool {
	metadata := false
	for _, part := range strings.FieldsFunc(path, func(char rune) bool { return char == '/' || char == '\\' }) {
		if IsMetadataDirectoryName(part) {
			metadata = true
		} else if IsIgnoredDirectoryName(part) {
			return false
		}
	}
	return metadata
}

// IsIgnoredFileName reports whether every library walk skips a file: the
// sidecar files that macOS and Windows write beside real files.
func IsIgnoredFileName(name string) bool {
	trimmed := strings.TrimSpace(name)
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(trimmed, "._") || lower == ".ds_store" || lower == "thumbs.db"
}

// IsIgnoredPath reports whether a slash- or OS-separated path lies in an
// ignored directory or names an ignored file.
func IsIgnoredPath(path string) bool {
	parts := strings.FieldsFunc(path, func(char rune) bool { return char == '/' || char == '\\' })
	for index, part := range parts {
		if IsIgnoredDirectoryName(part) || (index == len(parts)-1 && IsIgnoredFileName(part)) {
			return true
		}
	}
	return false
}

// isSkippableWalkError reports whether a walk can step over a directory it
// cannot read: one it has no permission for, or one removed while the walk
// ran. Any other error, such as an I/O failure, still stops the walk.
func isSkippableWalkError(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist)
}

func duplicateGroups(folders []WorkFolder) []DuplicateGroup {
	byCode := map[string][]WorkFolder{}
	for _, folder := range folders {
		byCode[folder.Code] = append(byCode[folder.Code], folder)
	}
	groups := []DuplicateGroup{}
	for code, items := range byCode {
		if len(items) < 2 {
			continue
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].Depth == items[j].Depth {
				return items[i].RelPath < items[j].RelPath
			}
			return items[i].Depth < items[j].Depth
		})
		groups = append(groups, DuplicateGroup{Code: code, Folders: items})
	}
	sort.Slice(groups, func(i, j int) bool {
		return groups[i].Code < groups[j].Code
	})
	return groups
}

// downloadedLyricsFolderPattern matches the folders a remote lyrics download
// names after the edition it read: "Lyrics", the edition's language and code,
// and the download time, such as
// "Lyrics - CHI_HANS - RJ00000001 - 20261008-153012".
var downloadedLyricsFolderPattern = regexp.MustCompile(`^Lyrics(?: - [A-Z0-9_-]+)* - [0-9]{8}-[0-9]{6}(?: \([0-9]+\))?$`)

// isASCIIAlphanumeric reports an ASCII letter or digit, the characters that
// join a code to a longer word.
func isASCIIAlphanumeric(value byte) bool {
	return value >= '0' && value <= '9' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

// ExtractWorkCode returns the work code a folder name carries and whether the
// name carries more than one. A downloaded lyrics folder carries the code of
// the edition its lyrics came from, but it is part of the work folder that
// holds it, so it names no work.
func ExtractWorkCode(name string) (string, bool) {
	if downloadedLyricsFolderPattern.MatchString(strings.TrimSpace(name)) {
		return "", false
	}
	type found struct {
		at   int
		code string
	}
	matches := []found{}
	for _, match := range catalogCodePattern.FindAllStringSubmatchIndex(name, -1) {
		// A code is a word of its own: a digit right after it, or a letter or
		// digit right before it, makes it part of a longer word or number.
		if match[1] < len(name) && name[match[1]] >= '0' && name[match[1]] <= '9' {
			continue
		}
		if match[0] > 0 && isASCIIAlphanumeric(name[match[0]-1]) {
			continue
		}
		matches = append(matches, found{at: match[0], code: strings.ToUpper(name[match[2]:match[3]]) + name[match[4]:match[5]]})
	}
	for _, match := range customCodePattern.FindAllStringSubmatchIndex(name, -1) {
		matches = append(matches, found{at: match[0], code: strings.ToUpper(name[match[2]:match[3]]) + name[match[4]:match[5]]})
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].at < matches[j].at })
	codes := make([]string, 0, len(matches))
	for _, match := range matches {
		codes = append(codes, match.code)
	}
	if len(codes) == 0 {
		return "", false
	}

	return codes[0], len(codes) > 1
}

// chooseOutermost keeps the outermost code-carrying folder of each branch as
// the work folder. A code-carrying folder inside it, such as a bonus or a
// disc folder named after its own product, holds files of that work and is
// not a work of its own.
func chooseOutermost(candidates []WorkFolder) []WorkFolder {
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Depth == candidates[j].Depth {
			return len(candidates[i].RelPath) < len(candidates[j].RelPath)
		}
		return candidates[i].Depth < candidates[j].Depth
	})

	chosen := make([]WorkFolder, 0, len(candidates))
	selectedPaths := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		// Candidates in a scan share the same root and use slash-separated paths.
		path := candidate.RelPath
		if runtime.GOOS == "windows" {
			path = strings.Map(pathFoldRune, path)
		}
		if !hasSelectedAncestor(path, selectedPaths) {
			chosen = append(chosen, candidate)
			selectedPaths[path] = struct{}{}
		}
	}
	return chosen
}

func hasSelectedAncestor(path string, selected map[string]struct{}) bool {
	for {
		if _, found := selected[path]; found {
			return true
		}
		slash := strings.LastIndexByte(path, '/')
		if slash < 0 {
			return false
		}
		path = path[:slash]
	}
}

// filepath.Rel compares path components with Unicode simple folding on Windows.
func pathFoldRune(char rune) rune {
	for next := unicode.SimpleFold(char); ; next = unicode.SimpleFold(char) {
		if next <= char {
			return next
		}
		char = next
	}
}

func CollectWorkFiles(root string, workPath string) ([]LocalFile, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	absWorkPath, err := filepath.Abs(workPath)
	if err != nil {
		return nil, err
	}
	return collectFiles(absRoot, absWorkPath)
}

func collectFiles(root string, workPath string) ([]LocalFile, error) {
	files := []LocalFile{}
	err := filepath.WalkDir(workPath, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != workPath && IsIgnoredDirectoryName(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		// Do not index links: playback and background workers open these paths
		// later, and a lexical relative-path check cannot detect an outside link.
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if IsIgnoredFileName(entry.Name()) {
			return nil
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}
		rootRel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		workRel, err := filepath.Rel(workPath, path)
		if err != nil {
			return err
		}
		if IsLyricsRootMarker(filepath.ToSlash(workRel)) {
			return nil
		}

		extension := strings.ToLower(filepath.Ext(workRel))
		title := strings.TrimSuffix(filepath.ToSlash(workRel), extension)
		files = append(files, LocalFile{
			AbsPath:     path,
			RelPath:     filepath.ToSlash(rootRel),
			WorkRelPath: filepath.ToSlash(workRel),
			Title:       title,
			Extension:   extension,
			SizeBytes:   info.Size(),
			FileVersion: FileVersion(info),
		})
		return nil
	})
	sort.Slice(files, func(i, j int) bool {
		return files[i].WorkRelPath < files[j].WorkRelPath
	})
	return files, err
}

// FileVersion is an observation of the file, independent of its logical path
// identity. Nanosecond mtime detects same-size replacements during rescanning.
func FileVersion(info os.FileInfo) string {
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}

func relativeDepth(root string, path string) (int, string, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return 0, "", err
	}
	if rel == "." {
		return 0, rel, nil
	}
	return len(strings.Split(rel, string(filepath.Separator))), rel, nil
}

func isAncestorOrSame(parent string, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// unreadableFolders collects the folders a discovery walk skipped because it
// could not read them.
type unreadableFolders struct {
	root  string
	paths map[string]bool
}

// skip handles a walk error. A folder below the root that cannot be read is
// recorded and skipped; an unreadable walk start, or any other error, stops the
// walk.
func (folders *unreadableFolders) skip(path string, entry fs.DirEntry, err error) error {
	if entry == nil || !isSkippableWalkError(err) || sameFilesystemPath(path, folders.root) {
		return err
	}
	folders.add(path)
	if entry.IsDir() {
		return filepath.SkipDir
	}
	return nil
}

func (folders *unreadableFolders) add(path string) {
	if folders.paths == nil {
		folders.paths = map[string]bool{}
	}
	folders.paths[filepath.Clean(path)] = true
}

// withoutCandidatesInside drops candidates at or below an unreadable folder: a
// folder whose contents are unknown is not a discovered work.
func (folders *unreadableFolders) withoutCandidatesInside(candidates []WorkFolder) []WorkFolder {
	if len(folders.paths) == 0 {
		return candidates
	}
	kept := candidates[:0]
	for _, candidate := range candidates {
		inside := false
		for path := range folders.paths {
			if isAncestorOrSame(path, candidate.AbsPath) {
				inside = true
				break
			}
		}
		if !inside {
			kept = append(kept, candidate)
		}
	}
	return kept
}

// list returns the unreadable folders relative to the root, slash-separated
// and sorted.
func (folders *unreadableFolders) list() []string {
	result := make([]string, 0, len(folders.paths))
	for path := range folders.paths {
		if rel, err := filepath.Rel(folders.root, path); err == nil && rel != "." {
			result = append(result, filepath.ToSlash(rel))
		}
	}
	sort.Strings(result)
	return result
}
