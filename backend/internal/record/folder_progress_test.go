package record

import (
	"context"
	"testing"
	"time"
)

func TestFolderTilesCountTheViewersProgressThroughEveryFileBelowThem(t *testing.T) {
	store, db, _ := scannedStore(t, map[string]string{
		"show/intro.mp4":        "a",
		"show/part a/ep1.mp4":   "b",
		"show/part a/ep2.mp3":   "c",
		"show/part b/ep3.mp4":   "d",
		"show/part b/ep4.mp4":   "e",
		"show/part b/cover.jpg": "f",
		"photos/one.jpg":        "g",
		"番組/前編/first half.mp4":  "h",
	})
	if _, err := db.Exec(`INSERT INTO user_account(id,username,role,enabled) VALUES (7,'viewer','user',1),(8,'other','user',1)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	duration := 120.0
	save := func(user int64, name string, position float64, completed bool) {
		t.Helper()
		if _, err := store.SaveProgress(ctx, user, assetID(t, db, name), Progress{PositionSeconds: position, DurationSeconds: &duration, Completed: completed}); err != nil {
			t.Fatal(err)
		}
	}
	save(7, "intro.mp4", 30, false)
	save(7, "ep1.mp4", 120, true)
	save(7, "ep2.mp3", 40, false)
	save(7, "ep3.mp4", 117, false) // within five seconds of the end
	save(7, "ep4.mp4", 2, false)   // not past the first five seconds
	save(7, "first half.mp4", 60, false)
	save(8, "ep4.mp4", 120, true)

	children := func(user int64, folderID int64) map[string]*FolderProgress {
		t.Helper()
		page, err := store.ListSection(ctx, folderID, SectionFolders, "", SectionPageMax, user)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*FolderProgress{}
		for _, folder := range page.Folders {
			out[folder.Name] = folder.Progress
		}
		return out
	}
	expect := func(label string, got *FolderProgress, want FolderProgress) {
		t.Helper()
		if got == nil || *got != want {
			t.Fatalf("%s progress = %+v, want %+v", label, got, want)
		}
	}
	folderID := func(name string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(`SELECT id FROM record_folder WHERE name=?`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	root := children(7, 0)
	expect("show", root["show"], FolderProgress{Media: 5, Finished: 2, Started: 2})
	expect("番組", root["番組"], FolderProgress{Media: 1, Started: 1})
	if root["photos"] != nil {
		t.Fatalf("a folder of photos has progress %+v", root["photos"])
	}
	show := children(7, folderID("show"))
	expect("part a", show["part a"], FolderProgress{Media: 2, Finished: 1, Started: 1})
	expect("part b", show["part b"], FolderProgress{Media: 2, Finished: 1})
	expect("前編", children(7, folderID("番組"))["前編"], FolderProgress{Media: 1, Started: 1})
	expect("show for another viewer", children(8, 0)["show"], FolderProgress{Media: 5, Finished: 1})

	if _, err := store.TrashAsset(ctx, assetID(t, db, "ep1.mp4"), "show/part a/ep1.mp4", time.Now()); err != nil {
		t.Fatal(err)
	}
	expect("show after a delete", children(7, 0)["show"], FolderProgress{Media: 4, Finished: 1, Started: 2})
}
