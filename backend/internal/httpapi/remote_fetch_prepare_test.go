package httpapi

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

func TestPrepareRemoteFetchUsesPersistedMetadata(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), CacheRoot: t.TempDir()})
	result, err := db.Exec("INSERT INTO work (primary_code, title) VALUES ('RJ00000003', 'Cached work')")
	if err != nil {
		t.Fatal(err)
	}
	workID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	var providerID int64
	if err := db.QueryRow("SELECT id FROM metadata_provider WHERE code = 'dlsite'").Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	logical, err := db.Exec("INSERT INTO logical_work (canonical_work_id, canonical_code) VALUES (?, 'RJ00000003')", workID)
	if err != nil {
		t.Fatal(err)
	}
	logicalID, err := logical.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO work_edition (work_id, logical_work_id, provider_id, primary_code, metadata_language, edition_label, is_canonical, translation_kind)
		VALUES (?, ?, ?, 'RJ00000003', 'ja-jp', 'Japanese', 1, 'origin')
	`, workID, logicalID, providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO metadata_snapshot (work_id, provider_id, external_id, snapshot_json)
		VALUES (?, ?, 'RJ00000003', '{"_kikoto":{"response_language":"ja-jp"}}')
	`, workID, providerID); err != nil {
		t.Fatal(err)
	}

	var before int
	if err := db.QueryRow("SELECT COUNT(*) FROM metadata_snapshot").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := server.ensureRemoteFetchMetadata(context.Background(), "RJ00000003"); err != nil {
		t.Fatal(err)
	}
	preparation := server.prepareRemoteFetch(context.Background(), "RJ00000003")
	var after int
	if err := db.QueryRow("SELECT COUNT(*) FROM metadata_snapshot").Scan(&after); err != nil {
		t.Fatal(err)
	}

	if preparation.MetadataStatus != "complete" || preparation.CanonicalCode != "RJ00000003" || len(preparation.Editions) != 1 {
		t.Fatalf("preparation = %+v", preparation)
	}
	if after != before {
		t.Fatalf("metadata snapshots changed from %d to %d during Fetch preparation", before, after)
	}
}

// The family's sources are read together: each edition still reports what every
// source answered about its own code, and what the whole family has on it.
func TestPrepareRemoteFetchReportsEachEditionsOwnSourceAnswers(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{DataRoot: t.TempDir(), CacheRoot: t.TempDir()})
	origin, translation := testfixture.WorkCode(testfixture.PrefixRJ, 1), testfixture.WorkCode(testfixture.PrefixRJ, 2)
	originWork := metadataReviewExec(t, db, "INSERT INTO work(primary_code,title) VALUES (?,'Example Work 1')", origin)
	translationWork := metadataReviewExec(t, db, "INSERT INTO work(primary_code,title) VALUES (?,'Example Work 2')", translation)
	logical := metadataReviewExec(t, db, "INSERT INTO logical_work(canonical_work_id,canonical_code) VALUES (?,?)", originWork, origin)
	for _, edition := range []struct {
		work      int64
		code      string
		canonical bool
	}{{originWork, origin, true}, {translationWork, translation, false}} {
		metadataReviewExec(t, db, "INSERT INTO work_edition(work_id,logical_work_id,provider_id,primary_code,is_canonical) SELECT ?,?,id,?,? FROM metadata_provider WHERE code='dlsite'", edition.work, logical, edition.code, edition.canonical)
	}
	metadataReviewExec(t, db, "INSERT INTO file_source(id,code,display_name,source_type,enabled) VALUES (7,'example_remote_a','Example Remote A','kikoeru_compatible',1),(8,'example_remote_b','Example Remote B','kikoeru_compatible',0)")
	for _, id := range []int64{7, 8} {
		metadataReviewExec(t, db, "INSERT INTO file_source_endpoint(file_source_id,api_url,base_url) VALUES (?,'https://source.example.invalid/api','https://source.example.invalid')", id)
	}
	// The origin is on the first source; the translation was asked there and is not.
	metadataReviewExec(t, db, "INSERT INTO work_source_presence(work_id,file_source_id,presence_type,remote_id,remote_code,availability,raw_json) VALUES (?,7,?,'11',?,'available','{}'),(?,7,?,'','','missing','{}')",
		originWork, sourcePresenceTypeRemoteSource, origin, translationWork, sourcePresenceTypeRemoteSource)
	// A cache file of the translation belongs to the whole family on that source.
	item := metadataReviewExec(t, db, "INSERT INTO media_item(work_id,kind,title) VALUES (?,'audio','Track')", translationWork)
	metadataReviewExec(t, db, "INSERT INTO media_file_location(media_item_id,file_source_id,location_type,path,availability) VALUES (?,7,'cache','example/track.mp3','available')", item)

	preparation := server.prepareRemoteFetch(context.Background(), translation)
	if len(preparation.Warnings) != 0 || len(preparation.Editions) != 2 {
		t.Fatalf("preparation = %+v", preparation)
	}
	want := map[string][]string{origin: {"available 11 " + origin, "disabled  "}, translation: {"not_found  ", "disabled  "}}
	for _, edition := range preparation.Editions {
		got := []string{}
		for _, source := range edition.Sources {
			got = append(got, source.Status+" "+source.RemoteID+" "+source.RemoteCode)
			if source.EditionCode != edition.PrimaryCode || source.WorkID == nil || *source.WorkID != originWork {
				t.Fatalf("source of %s = %+v", edition.PrimaryCode, source)
			}
			if source.HasCache != (source.SourceID == 7) || source.HasLocal || source.HasTracked {
				t.Fatalf("flags of %s on source %d = %+v", edition.PrimaryCode, source.SourceID, source)
			}
		}
		if !reflect.DeepEqual(got, want[edition.PrimaryCode]) {
			t.Fatalf("sources of %s = %q, want %q", edition.PrimaryCode, got, want[edition.PrimaryCode])
		}
	}
}

func TestRemoteFetchMetadataReadyRejectsLocalizedOriginSnapshot(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	result, err := db.Exec("INSERT INTO work (primary_code, title) VALUES ('RJ00000000', '中文标题')")
	if err != nil {
		t.Fatal(err)
	}
	workID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	var providerID int64
	if err := db.QueryRow("SELECT id FROM metadata_provider WHERE code = 'dlsite'").Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	logical, err := db.Exec("INSERT INTO logical_work (canonical_work_id, canonical_code) VALUES (?, 'RJ00000000')", workID)
	if err != nil {
		t.Fatal(err)
	}
	logicalID, err := logical.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO work_edition (work_id, logical_work_id, provider_id, primary_code, metadata_language, edition_label, is_canonical, translation_kind)
		VALUES (?, ?, ?, 'RJ00000000', 'ja-jp', 'Japanese', 1, 'origin')
	`, workID, logicalID, providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO metadata_snapshot (work_id, provider_id, external_id, snapshot_json)
		VALUES (?, ?, 'RJ00000000', '{"_kikoto":{"response_language":"zh-cn"}}')
	`, workID, providerID); err != nil {
		t.Fatal(err)
	}

	ready, err := server.remoteFetchMetadataReady(context.Background(), "RJ00000000")
	if err != nil {
		t.Fatal(err)
	}
	if ready {
		t.Fatal("localized Origin snapshot was treated as complete Fetch metadata")
	}
}

func TestRemoteFetchMetadataReadyAcceptsNonJapaneseOriginWhenLocaleMatches(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	result, err := db.Exec("INSERT INTO work (primary_code, title) VALUES ('RJ00000002', 'English title')")
	if err != nil {
		t.Fatal(err)
	}
	workID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	var providerID int64
	if err := db.QueryRow("SELECT id FROM metadata_provider WHERE code = 'dlsite'").Scan(&providerID); err != nil {
		t.Fatal(err)
	}
	logical, err := db.Exec("INSERT INTO logical_work (canonical_work_id, canonical_code) VALUES (?, 'RJ00000002')", workID)
	if err != nil {
		t.Fatal(err)
	}
	logicalID, err := logical.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO work_edition (work_id, logical_work_id, provider_id, primary_code, metadata_language, edition_label, is_canonical, translation_kind)
		VALUES (?, ?, ?, 'RJ00000002', 'ENG', 'English', 1, 'origin')
	`, workID, logicalID, providerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO dlsite_metadata_variant (logical_work_id, work_id, provider_id, external_id, edition_language, request_locale, title, tags_json)
		VALUES (?, ?, ?, 'RJ00000002', 'ENG', 'en-us', 'English title', '[]')
	`, logicalID, workID, providerID); err != nil {
		t.Fatal(err)
	}

	ready, err := server.remoteFetchMetadataReady(context.Background(), "RJ00000002")
	if err != nil {
		t.Fatal(err)
	}
	if !ready {
		t.Fatal("matching non-Japanese origin variant was treated as incomplete")
	}
}

func TestRemoteFetchMetadataReadyRejectsRemoteOnlyWorkShell(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	if _, err := db.Exec("INSERT INTO work (primary_code, title) VALUES ('RJ00000001', 'Remote shell')"); err != nil {
		t.Fatal(err)
	}
	ready, err := server.remoteFetchMetadataReady(context.Background(), "RJ00000001")
	if err != nil {
		t.Fatal(err)
	}
	if ready {
		t.Fatal("remote-only work shell was treated as complete Fetch metadata")
	}
}

func TestRemoteWorkTrackCacheReusesSnapshot(t *testing.T) {
	t.Parallel()
	server := newRemoteTextPreviewServer(t, "https://source.example.invalid", "https://source.example.invalid/track.mp3")
	source, err := server.currentRemoteCacheSource(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	key := server.remoteWorkCacheKey(context.Background(), 7, "RJ00000002")
	server.remoteWorkCache[key] = remoteWorkSnapshot{
		Source:    source,
		Work:      kikoeru.Work{ID: 95, SourceID: "RJ00000002"},
		ExpiresAt: time.Now().Add(time.Minute),
	}
	server.remoteWorkTracksCache[key] = remoteWorkTracksSnapshot{
		Source:    source,
		Work:      kikoeru.Work{ID: 95, SourceID: "RJ00000002"},
		Tracks:    []kikoeru.Track{{Type: "audio", Title: "Cached track"}},
		ExpiresAt: time.Now().Add(time.Minute),
	}

	source, work, tracks, err := server.loadRemoteWorkTracksCached(context.Background(), 7, "rj00000002")
	if err != nil {
		t.Fatal(err)
	}
	if source.ID != 7 || work.ID != 95 || len(tracks) != 1 || tracks[0].Title != "Cached track" {
		t.Fatalf("cached snapshot = source %+v work %+v tracks %+v", source, work, tracks)
	}
}

func TestInvalidateRemoteWorkCacheRemovesOnlySelectedSource(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{})
	server.remoteWorkCache["7:RJ00000002"] = remoteWorkSnapshot{}
	server.remoteWorkCache["7:RJ00000003"] = remoteWorkSnapshot{}
	server.remoteWorkCache["8:RJ00000002"] = remoteWorkSnapshot{}
	server.remoteWorkTracksCache["7:RJ00000002"] = remoteWorkTracksSnapshot{}
	server.remoteWorkTracksCache["7:RJ00000003"] = remoteWorkTracksSnapshot{}
	server.remoteWorkTracksCache["8:RJ00000002"] = remoteWorkTracksSnapshot{}

	server.invalidateRemoteWorkCache(7)

	if len(server.remoteWorkCache) != 1 || len(server.remoteWorkTracksCache) != 1 {
		t.Fatalf("cache sizes = metadata %d, tracks %d, want 1", len(server.remoteWorkCache), len(server.remoteWorkTracksCache))
	}
	if _, ok := server.remoteWorkCache["8:RJ00000002"]; !ok {
		t.Fatal("cache entry for another source was removed")
	}
}
