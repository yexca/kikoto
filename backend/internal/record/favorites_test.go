package record

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

func addViewers(t *testing.T, db *sqlutil.DB) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO user_account(id,username,role,enabled) VALUES (7,'viewer','user',1),(8,'other','user',1)`); err != nil {
		t.Fatal(err)
	}
}

func recordFolderID(t *testing.T, db *sqlutil.DB, name string) int64 {
	t.Helper()
	var id int64
	if err := db.QueryRow(`SELECT id FROM record_folder WHERE name=?`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func favoriteNames(favorites Favorites) []string {
	names := []string{}
	for _, folder := range favorites.Folders {
		names = append(names, folder.Name)
	}
	for _, assets := range [][]Asset{favorites.Videos, favorites.Photos, favorites.Files} {
		for _, asset := range assets {
			names = append(names, asset.Name)
		}
	}
	return names
}

func TestFavoritesListAFoldersMarkedChildrenAndMoveNothing(t *testing.T) {
	store, db, root := scannedStore(t, map[string]string{
		"show/ep 1.mp4":        "a",
		"show/ep 2.mp4":        "b",
		"show/ep 10.mp4":       "c",
		"show/ep 10.srt":       "1\n00:00:01,000 --> 00:00:02,000\nHello\n",
		"show/still.jpg":       "d",
		"show/poster.jpg":      "h",
		"show/song.mp3":        "e",
		"show/extras/clip.mp4": "f",
		"loose.mp4":            "g",
	})
	addViewers(t, db)
	ctx := context.Background()
	show := recordFolderID(t, db, "show")
	mark := func(user int64, name string, folder, favorite bool) (int64, Favorites) {
		t.Helper()
		id := int64(0)
		if folder {
			id = recordFolderID(t, db, name)
		} else {
			id = assetID(t, db, name)
		}
		parent, favorites, err := store.SetFavorite(ctx, user, id, folder, favorite)
		if err != nil {
			t.Fatalf("mark %s: %v", name, err)
		}
		return parent, favorites
	}
	// One child to a page, so most favorites are past the first page.
	listed := func(user, folderID int64) FolderView {
		t.Helper()
		view, err := store.FolderView(ctx, folderID, 1, user)
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	if _, err := store.SaveProgress(ctx, 7, assetID(t, db, "ep 10.mp4"), Progress{PositionSeconds: 60}); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"song.mp3", "ep 10.mp4", "still.jpg", "ep 2.mp4"} {
		mark(7, name, false, true)
	}
	parent, answered := mark(7, "extras", true, true)
	want := []string{"extras", "ep 2.mp4", "ep 10.mp4", "still.jpg", "song.mp3"}
	if parent != show || !reflect.DeepEqual(favoriteNames(answered), want) {
		t.Fatalf("answer = folder %d %q, want %d %q", parent, favoriteNames(answered), show, want)
	}
	view := listed(7, show)
	if got := favoriteNames(view.Favorites); !reflect.DeepEqual(got, want) {
		t.Fatalf("favorites = %q, want %q", got, want)
	}
	if ep10 := view.Favorites.Videos[1]; ep10.Progress == nil || ep10.Progress.PositionSeconds != 60 || ep10.Subtitle == nil {
		t.Fatalf("a favorite lacks its progress or subtitle: %+v", ep10)
	}
	if extras := view.Favorites.Folders[0]; extras.Progress == nil || extras.Progress.Media != 1 {
		t.Fatalf("a favorite folder's progress = %+v", extras.Progress)
	}

	// The section and the playback order stay by name.
	if got := pageNames(sectionOf(t, view, SectionVideos)); !reflect.DeepEqual(got, []string{"ep 1.mp4"}) {
		t.Fatalf("first video of the section = %q, want ep 1.mp4", got)
	}
	siblings, err := store.AssetSiblings(ctx, assetID(t, db, "ep 2.mp4"), 7)
	if err != nil || siblings.Index != 1 || siblings.Previous.Name != "ep 1.mp4" || siblings.Next.Name != "ep 10.mp4" {
		t.Fatalf("a favorite's place = %+v, %v", siblings, err)
	}

	// The folder's artwork is in no section, so it takes no mark.
	if _, _, err := store.SetFavorite(ctx, 7, assetID(t, db, "poster.jpg"), false, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("marking artwork = %v, want sql.ErrNoRows", err)
	}

	// Another viewer and the folder above have none; the root is named 0.
	if got := favoriteNames(listed(8, show).Favorites); len(got) != 0 {
		t.Fatalf("another viewer's favorites = %q", got)
	}
	if got := favoriteNames(listed(7, 0).Favorites); len(got) != 0 {
		t.Fatalf("favorites of the folder above = %q", got)
	}
	if parent, favorites := mark(7, "loose.mp4", false, true); parent != 0 || !reflect.DeepEqual(favoriteNames(favorites), []string{"loose.mp4"}) {
		t.Fatalf("a favorite in the root = folder %d %q", parent, favoriteNames(favorites))
	}

	// A file that goes missing leaves the list and returns with its mark.
	clip := filepath.Join(root, "show", "ep 2.mp4")
	if err := os.Rename(clip, clip+".away.tmp"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if got := favoriteNames(Favorites{Videos: listed(7, show).Favorites.Videos}); !reflect.DeepEqual(got, []string{"ep 10.mp4"}) {
		t.Fatalf("favorite videos while one is missing = %q", got)
	}
	if _, _, err := store.SetFavorite(ctx, 7, assetID(t, db, "ep 2.mp4"), false, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("marking a missing file = %v, want sql.ErrNoRows", err)
	}
	if err := os.Rename(clip+".away.tmp", clip); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if _, favorites := mark(7, "ep 10.mp4", false, false); !reflect.DeepEqual(favoriteNames(Favorites{Videos: favorites.Videos}), []string{"ep 2.mp4"}) {
		t.Fatalf("favorite videos after taking a mark away = %q", favoriteNames(favorites))
	}
}

func TestForgettingAFolderDropsItsFavorites(t *testing.T) {
	store, db, root := scannedStore(t, map[string]string{
		"show/part/ep.mp4": "a",
		"keep/clip.mp4":    "b",
	})
	addViewers(t, db)
	ctx := context.Background()
	for _, name := range []string{"show", "part", "keep"} {
		if _, _, err := store.SetFavorite(ctx, 7, recordFolderID(t, db, name), true, true); err != nil {
			t.Fatal(err)
		}
	}
	marks := func() (count int) {
		t.Helper()
		if err := db.QueryRow(`SELECT COUNT(*) FROM record_folder_state`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if _, err := store.TrashFolder(ctx, recordFolderID(t, db, "show"), "show", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if got := marks(); got != 1 {
		t.Fatalf("marks after trashing a folder with another inside = %d, want the 1 left", got)
	}

	// Another disk at the path starts a new catalog, and no mark carries over.
	if err := writeMarker(root, "00000000000000000000000000000001"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InitializeRoot(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got := marks(); got != 0 {
		t.Fatalf("marks after starting a new catalog = %d", got)
	}
	var rootID int64
	if _, err := store.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM record_folder WHERE path_key='.'`).Scan(&rootID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.SetFavorite(ctx, 7, rootID, true, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("marking the root folder = %v, want sql.ErrNoRows", err)
	}
}
