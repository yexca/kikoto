package httpapi

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

// queuedLibrary is a library whose works differ in everything a queue reads
// by work: where the title, circle, voice actors, and cover come from, and
// whose files a work plays.
type queuedLibrary struct {
	db     *sqlutil.DB
	server *Server
	user   account.User
	works  []int64
}

const (
	// queuedOrigin has no files or synced metadata of its own; its family's
	// translation has both.
	queuedOrigin      = 901
	queuedTranslation = 902
	queuedManual      = 903
	queuedMachine     = 904
	queuedRemote      = 905
	queuedPlain       = 906
)

func newQueuedLibrary(t *testing.T) queuedLibrary {
	t.Helper()
	db := openMigratedTestDB(t)
	if _, err := db.Exec(`
		INSERT INTO user_account (id, username, role) VALUES (7, 'queue-user', 'user');
		INSERT INTO user_preference (user_id, metadata_languages) VALUES (7, '["zh-cn","en-us"]');
		INSERT OR IGNORE INTO metadata_provider (code, display_name) VALUES ('dlsite', 'DLsite');
		INSERT INTO metadata_provider (code, display_name) VALUES ('kikoeru_source_71', 'Example Remote A');
		INSERT INTO file_source (id, code, display_name, source_type, priority) VALUES
			(71, 'example_remote_a', 'Example Remote A', 'kikoeru_compatible', 5),
			(72, 'example_local', 'Example Local', 'local_folder', 0);
		INSERT INTO work (id, primary_code, title, age_rating, is_permanently_free) VALUES
			(901, 'RJ00000010', 'Example Work 10', 'general', 1),
			(902, 'RJ00000011', 'Example Work 11', 'adult', 0),
			(903, 'RJ00000012', 'Example Work 12', 'general', 1),
			(904, 'RJ00000013', 'Example Work 13', 'general', 0),
			(905, 'RJ00000014', 'Example Work 14', 'adult', 1),
			(906, 'RJ00000015', 'Example Work 15', 'general', 1);
		INSERT INTO logical_work (id, canonical_work_id, canonical_code) VALUES (91, 901, 'RJ00000010');
		INSERT INTO work_edition (work_id, logical_work_id, primary_code, metadata_language, is_canonical) VALUES
			(901, 91, 'RJ00000010', 'JPN', 1),
			(902, 91, 'RJ00000011', 'CHI_HANS', 0);
		INSERT INTO dlsite_metadata_variant (logical_work_id, work_id, provider_id, external_id, edition_language, title)
			SELECT 91, 902, id, 'RJ00000011', 'CHI_HANS', 'Example translated title' FROM metadata_provider WHERE code = 'dlsite';
		INSERT INTO metadata_snapshot (work_id, provider_id, external_id, snapshot_json)
			SELECT work.id, provider.id, work.primary_code, json_object('workno', work.primary_code, 'maker_name', 'Example Maker',
				'creaters', json_object('voice_by', json_array(json_object('id', '1', 'name', 'Example Voice A'))))
			FROM work, metadata_provider AS provider WHERE provider.code = 'dlsite' AND work.id IN (902, 903, 904);
		INSERT INTO party (id, party_type, display_name) VALUES (61, 'circle', 'Example Circle');
		INSERT INTO work_party (work_id, party_id, role, provider_id, source)
			SELECT 904, 61, 'circle', id, 'dlsite' FROM metadata_provider WHERE code = 'dlsite';
		INSERT INTO work_manual_override (work_id, field_name, language, value_json) VALUES
			(903, 'title', 'en-us', '"Example manual title"'),
			(903, 'circle', '', '{"name":"Example Manual Circle","externalId":"RG00009"}'),
			(903, 'voice_actors', '', '[{"name":"Example Voice B"},{"name":"Example Voice C"}]');
		INSERT INTO work_llm_translation (work_id, language, field_name, value_text, source_hash, status, source_text) VALUES
			(904, 'zh-cn', 'title', 'Example machine title', 'h', 'accepted', 'Example Work 13');
		INSERT INTO remote_metadata_title_variant (work_id, language, provider_id, edition_code, edition_language, title, is_original)
			SELECT 905, 'en-us', id, 'RJ00000014', 'en-us', 'Example remote title', 0 FROM metadata_provider WHERE code = 'kikoeru_source_71';
	`); err != nil {
		t.Fatal(err)
	}
	library := queuedLibrary{
		db: db, user: account.User{ID: 7, Username: "queue-user", Role: "user", Permissions: account.PermissionsForRole("user")},
		works: []int64{queuedOrigin, queuedTranslation, queuedManual, queuedMachine, queuedRemote, queuedPlain},
	}
	for _, workID := range []int64{queuedTranslation, queuedManual, queuedMachine, queuedPlain} {
		library.addFiles(t, workID)
	}
	// The same folder and file names in two works, named in one only.
	if _, err := db.Exec(`
		INSERT INTO work_folder_display_name (work_id, path, language, name) VALUES (903, 'Main', 'en-us', 'Example folder');
		INSERT INTO media_item_display_name (media_item_id, language, name) VALUES (90301, 'en-us', 'Example track');
		INSERT INTO media_lyrics_assignment (audio_media_item_id, language, lyrics_media_item_id) VALUES (90301, 'zh-cn', 90303), (90201, 'zh-cn', 90203);
		INSERT INTO media_item (id, work_id, kind, title, fingerprint) VALUES (90501, 905, 'audio', '01.mp3', 'remote-track');
		INSERT INTO media_file_location (id, media_item_id, file_source_id, location_type, path, stream_url, availability) VALUES
			(90501, 90501, 71, 'remote_stream', 'Main/01.mp3', 'https://source.example.invalid/01.mp3', 'remote');
	`); err != nil {
		t.Fatal(err)
	}
	cacheRoot := t.TempDir()
	cover := filepath.Join(cacheRoot, "cover", filepath.FromSlash(coverAssetRelativePath("RJ00000010", ".jpg")))
	if err := os.MkdirAll(filepath.Dir(cover), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cover, []byte("cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	library.server = NewServer(db, config.Config{CacheRoot: cacheRoot, DataRoot: libraryRootWith(t, "RJ00000011", "RJ00000012", "RJ00000013", "RJ00000015")})
	return library
}

// addFiles gives a work a local folder with two tracks and a lyrics file, and
// ids that follow the work's: item and location 90301 are work 903's first.
func (library queuedLibrary) addFiles(t *testing.T, workID int64) {
	t.Helper()
	for index, file := range []struct{ kind, name string }{{"audio", "01.mp3"}, {"audio", "02.mp3"}, {"text", "translated.lrc"}} {
		id := workID*100 + int64(index) + 1
		if _, err := library.db.Exec("INSERT INTO media_item (id, work_id, kind, title, fingerprint) VALUES (?, ?, ?, ?, ?)", id, workID, file.kind, file.name, fmt.Sprintf("local:%d", id)); err != nil {
			t.Fatal(err)
		}
		if _, err := library.db.Exec(`INSERT INTO media_file_location (id, media_item_id, file_source_id, location_type, path, stream_url, availability)
			SELECT ?, ?, 72, 'local', primary_code || '/Main/' || ?, '', 'available' FROM work WHERE id = ?`, id, id, file.name, workID); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"INSERT INTO work_folder_location (work_id, file_source_id, root_path, state) SELECT id, 72, primary_code, 'active' FROM work WHERE id = ?",
		"INSERT INTO work_source_presence (work_id, file_source_id, presence_type, source_url, availability) SELECT id, 72, 'local', primary_code, 'available' FROM work WHERE id = ?",
	} {
		if _, err := library.db.Exec(statement, workID); err != nil {
			t.Fatal(err)
		}
	}
}

func (library queuedLibrary) viewer() context.Context {
	return withMetadataLanguageMemo(context.WithValue(context.Background(), currentUserKey, library.user))
}

// queue names every track the works could queue, with the origin's taken from
// its translation.
func (library queuedLibrary) queue(works []int64) []playbackQueueResolveItem {
	items := []playbackQueueResolveItem{}
	for _, workID := range works {
		media := workID
		if workID == queuedOrigin {
			media = queuedTranslation
		}
		for track := int64(1); track <= 2; track++ {
			items = append(items, playbackQueueResolveItem{MediaItemID: media*100 + track, WorkID: workID})
		}
	}
	return items
}

// A queue names its works the way their pages do, for every viewer.
func TestPlaybackQueueWorksReadLikeTheirWorkPages(t *testing.T) {
	t.Parallel()
	library := newQueuedLibrary(t)
	for name, viewer := range map[string]context.Context{
		"languages": library.viewer(),
		"anonymous": withMetadataLanguageMemo(context.Background()),
	} {
		resolved, err := library.server.resolvePlaybackQueueItems(viewer, 0, library.queue(library.works), false)
		if err != nil {
			t.Fatal(err)
		}
		if len(resolved.Works) != len(library.works) {
			t.Fatalf("%s: works = %#v", name, resolved.Works)
		}
		for index, work := range resolved.Works {
			page, err := library.server.loadWorkDetail(viewer, 0, library.works[index], false)
			if err != nil {
				t.Fatal(err)
			}
			want := playbackQueueWork{ID: page.ID, PrimaryCode: page.PrimaryCode, Title: page.Title, CoverURL: page.CoverURL, Circle: page.Circle, VoiceActors: page.VoiceActors}
			if got := jsonString(t, work); got != jsonString(t, want) {
				t.Errorf("%s: queued work = %s\nits page shows %s", name, got, jsonString(t, want))
			}
		}
	}

	resolved, err := library.server.resolvePlaybackQueueItems(library.viewer(), 0, library.queue(library.works), false)
	if err != nil {
		t.Fatal(err)
	}
	titles := []string{}
	for _, work := range resolved.Works {
		titles = append(titles, work.Title)
	}
	// The pages show these; a fixture that lost one source would compare
	// equal without covering it.
	if want := []string{"Example translated title", "Example translated title", "Example manual title", "Example machine title", "Example remote title", "Example Work 15"}; !slices.Equal(titles, want) {
		t.Fatalf("titles = %q, want %q", titles, want)
	}
	if translation := resolved.Works[1]; translation.CoverURL == "" || translation.CoverURL != resolved.Works[0].CoverURL {
		t.Fatalf("the translation's cover = %q, want the original's %q", translation.CoverURL, resolved.Works[0].CoverURL)
	}
}

// Resolving works in one request returns what a request for each work alone
// returns: no work reads another's files, names, lyrics, or access.
func TestResolvePlaybackQueueKeepsWorksApart(t *testing.T) {
	t.Parallel()
	library := newQueuedLibrary(t)
	demoConfig := library.server.cfg
	demoConfig.Mode = config.ModeDemo
	demo := NewServer(library.db, demoConfig)
	for _, scenario := range []struct {
		name   string
		server *Server
		viewer context.Context
		// works are the works this viewer may queue.
		works []int64
	}{
		{"library", library.server, library.viewer(), library.works},
		{"local only", library.server, withLocalOnly(library.viewer()), []int64{queuedOrigin, queuedTranslation, queuedManual, queuedMachine, queuedPlain}},
		// The original decides for its translation.
		{"demo", demo, library.viewer(), []int64{queuedOrigin, queuedTranslation, queuedManual, queuedPlain}},
	} {
		together, err := scenario.server.resolvePlaybackQueueItems(scenario.viewer, library.user.ID, library.queue(library.works), false)
		if err != nil {
			t.Fatal(err)
		}
		apart := playbackQueueResolveResponse{}
		for _, workID := range library.works {
			alone, err := scenario.server.resolvePlaybackQueueItems(scenario.viewer, library.user.ID, library.queue([]int64{workID}), false)
			if err != nil {
				t.Fatal(err)
			}
			apart.Items = append(apart.Items, alone.Items...)
			apart.Works = append(apart.Works, alone.Works...)
		}
		if got, want := jsonString(t, together), jsonString(t, apart); got != want {
			t.Errorf("%s: together = %s\napart = %s", scenario.name, got, want)
		}
		works, playable := []int64{}, map[int64]bool{}
		for _, work := range together.Works {
			works = append(works, work.ID)
		}
		for _, item := range together.Items {
			if item.Status == playbackQueueItemPlayable {
				playable[item.WorkID] = true
			}
		}
		if !slices.Equal(works, scenario.works) || len(playable) != len(scenario.works) {
			t.Errorf("%s: works = %v, playable %v, want %v", scenario.name, works, playable, scenario.works)
		}
	}
}

// A longer queue costs no more queries: works load together, not one by one.
func TestResolvePlaybackQueueQueriesDoNotGrowWithWorks(t *testing.T) {
	t.Parallel()
	library := newQueuedLibrary(t)
	works := slices.Clone(library.works)
	for ordinal := 20; ordinal < 60; ordinal++ {
		workID := int64(1000 + ordinal)
		if _, err := library.db.Exec("INSERT INTO work (id, primary_code, title) VALUES (?, ?, 'Example Work')", workID, testfixture.WorkCode("RJ", ordinal)); err != nil {
			t.Fatal(err)
		}
		library.addFiles(t, workID)
		works = append(works, workID)
	}
	counted, queries := countReaderQueries(t, library.db)
	server := NewServer(counted, library.server.cfg)
	count := func(works []int64) int64 {
		before := queries.Load()
		resolved, err := server.resolvePlaybackQueueItems(library.viewer(), library.user.ID, library.queue(works), false)
		if err != nil || len(resolved.Works) != len(works) {
			t.Fatalf("resolved %d of %d works: %v", len(resolved.Works), len(works), err)
		}
		return queries.Load() - before
	}
	if few, many := count(library.works), count(works); few == 0 || many > few {
		t.Fatalf("%d works took %d queries and %d works %d", len(library.works), few, len(works), many)
	}
}

// countReaderQueries opens the database again with readers that count the
// queries they run.
func countReaderQueries(t *testing.T, db *sqlutil.DB) (*sqlutil.DB, *atomic.Int64) {
	t.Helper()
	var ordinal int
	var name, path string
	if err := db.QueryRow("PRAGMA database_list").Scan(&ordinal, &name, &path); err != nil {
		t.Fatal(err)
	}
	connector := queryCountingConnector{sqlite: db.Readers().Driver(), path: path, queries: &atomic.Int64{}}
	readers := sql.OpenDB(connector)
	t.Cleanup(func() { _ = readers.Close() })
	return sqlutil.NewDB(readers, db.Writer()), connector.queries
}

type queryCountingConnector struct {
	sqlite  driver.Driver
	path    string
	queries *atomic.Int64
}

func (c queryCountingConnector) Driver() driver.Driver { return c.sqlite }

func (c queryCountingConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.sqlite.Open(c.path)
	return queryCountingConn{Conn: conn, queries: c.queries}, err
}

type queryCountingConn struct {
	driver.Conn
	queries *atomic.Int64
}

func (c queryCountingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.queries.Add(1)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}
