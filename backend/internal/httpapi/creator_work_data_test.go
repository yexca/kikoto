package httpapi

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yexca/kikoto/backend/internal/library"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

const creatorPageFamilies = 3

// creatorPageCode is the code of one language edition; edition 0 is the
// original.
func creatorPageCode(family, edition int) string {
	return testfixture.WorkCodeAt(family*100 + edition)
}

// seedCreatorPage gives circle 1 and voice actor 1 three works with the given
// number of editions. Each family has its own tag, playback position, and
// second voice actor; family 1 has manual metadata and family 2 a tag override.
func seedCreatorPage(t *testing.T, editions int) (*Server, *atomic.Int64) {
	t.Helper()
	db := openMigratedTestDB(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	const dlsite = "(SELECT id FROM metadata_provider WHERE code = 'dlsite')"
	exec(`INSERT INTO user_account (id, username, role) VALUES (1, 'example-user', 'user')`)
	exec(`INSERT INTO party (id, display_name) VALUES (1, 'Example Circle')`)
	exec(`INSERT INTO party_external_id (party_id, provider_id, id_type, external_id, is_primary) VALUES (1, ` + dlsite + `, 'maker_id', 'RG00000001', 1)`)
	exec(`INSERT INTO person (id, display_name) VALUES (1, 'Example Voice'), (100, 'Second Voice 0'), (101, 'Second Voice 1'), (102, 'Second Voice 2'), (200, 'Manual Voice')`)
	exec(`INSERT INTO file_source (id, code, display_name, source_type, priority, enabled) VALUES
		(50, 'example_files', 'Example Files', 'local_folder', 1, 1), (51, 'example_remote', 'Example Remote', 'kikoeru_compatible', 2, 1)`)
	exec(`INSERT INTO tag (id, namespace, normalized_name, display_name) VALUES (900, 'metadata', 'custom:example', 'Added Tag')`)
	exec(`INSERT INTO metadata_tag (tag_id) VALUES (900)`)
	for family := range creatorPageFamilies {
		origin := int64(1000 * (family + 1))
		for edition := range editions {
			id, code := origin+int64(edition), creatorPageCode(family, edition)
			exec(`INSERT INTO work (id, primary_code, title, release_date) VALUES (?, ?, ?, ?)`, id, code, fmt.Sprintf("Work %d edition %d", family, edition), fmt.Sprintf("2025-01-%02d", 20-family))
			if edition == 0 {
				exec(`INSERT INTO logical_work (id, canonical_work_id, canonical_code) VALUES (?, ?, ?)`, family+1, origin, code)
			}
			exec(`INSERT INTO work_edition (work_id, logical_work_id, provider_id, primary_code, is_canonical) VALUES (?, ?, `+dlsite+`, ?, ?)`, id, family+1, code, edition == 0)
			exec(`INSERT INTO dlsite_metadata_variant (logical_work_id, work_id, provider_id, external_id, edition_language, title, tags_json) VALUES (?, ?, `+dlsite+`, ?, 'ja-jp', 'Example', ?)`,
				family+1, id, code, fmt.Sprintf(`["Tag %d.%d"]`, family, edition))
			exec(`INSERT INTO party_catalog_item (party_id, provider_id, primary_code, title, release_date) VALUES (1, `+dlsite+`, ?, 'Example', ?)`, code, fmt.Sprintf("2025-01-%02d", 20-family))
			exec(`INSERT INTO work_credit (work_id, person_id, role) VALUES (?, 1, 'voice_actor'), (?, ?, 'voice_actor')`, id, id, 100+family)
			exec(`INSERT INTO media_item (id, work_id, kind, title, fingerprint) VALUES (?, ?, 'audio', ?, ?)`, id, id, fmt.Sprintf("track of %s.mp3", code), fmt.Sprintf("example:%d", id))
			exec(`INSERT INTO media_file_location (media_item_id, file_source_id, location_type, path, availability) VALUES (?, 50, 'local', ?, 'available')`, id, code+"/track.mp3")
			exec(`INSERT INTO work_source_presence (work_id, file_source_id, presence_type, remote_code, availability) VALUES (?, 51, 'source', ?, 'available')`, id, code)
		}
		exec(`INSERT INTO user_work_playback_cursor (user_id, work_id, media_item_id, position_seconds) VALUES (1, ?, ?, ?)`, origin, origin, 10*(family+1))
	}
	exec(`INSERT INTO work_manual_override (work_id, field_name, value_json) VALUES
		(2000, 'circle', '{"name":"Manual Circle","externalId":"RG00000009"}'), (2000, 'voice_actors', '[{"name":"Manual Voice","personId":200}]')`)
	exec(`INSERT INTO work_tag_override (work_id, tag_id, action) VALUES (3000, 900, 'add')`)

	counted, statements := countReads(t, db)
	return &Server{db: counted, libraryStore: library.NewStore(counted)}, statements
}

func TestCreatorPagesReadEditionsTogether(t *testing.T) {
	t.Parallel()
	statements := map[string][2]int64{}
	for run, editions := range []int{2, 6} {
		server, count := seedCreatorPage(t, editions)
		ctx := context.Background()

		count.Store(0)
		circle, total, err := server.loadCircleWorksPage(ctx, 1, 1, circleWorksQuery{Page: 1, PageSize: 24, Availability: "all"})
		if err != nil {
			t.Fatal(err)
		}
		circleStatements := count.Swap(0)
		voice, err := server.loadVoiceKnownWorks(ctx, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		for page, read := range map[string]int64{"circle": circleStatements, "voice": count.Load()} {
			counts := statements[page]
			counts[run] = read
			statements[page] = counts
		}
		if total != creatorPageFamilies || len(circle) != creatorPageFamilies || len(voice) != creatorPageFamilies {
			t.Fatalf("%d editions: circle works = %d of %d, voice works = %d, want %d", editions, len(circle), total, len(voice), creatorPageFamilies)
		}
		for family := range creatorPageFamilies {
			circleName, circleID, voices, tags := "", "", []string{"Example Voice", fmt.Sprintf("Second Voice %d", family)}, []string{fmt.Sprintf("Tag %d.0", family)}
			switch family {
			case 1:
				circleName, circleID, voices = "Manual Circle", "RG00000009", []string{"Manual Voice"}
			case 2:
				tags = []string{"Added Tag", "Tag 2.0"}
			}
			want := fmt.Sprint(creatorPageCode(family, 0), circleName, circleID, voices, tags, 10*(family+1), "track of "+creatorPageCode(family, 0)+".mp3")
			c, v := circle[family], voice[family]
			if got := fmt.Sprint(c.PrimaryCode, c.Circle, c.CircleExternalID, creditNames(c.VoiceCredits), c.Tags, c.Progress.PositionSeconds, c.Progress.Title); got != want {
				t.Errorf("%d editions: circle work %d = %s, want %s", editions, family, got, want)
			}
			if got := fmt.Sprint(v.PrimaryCode, v.Circle, v.CircleExternalID, creditNames(v.VoiceCredits), v.Tags, v.Progress.PositionSeconds, v.Progress.Title); got != want {
				t.Errorf("%d editions: voice work %d = %s, want %s", editions, family, got, want)
			}
			// A voice work keeps the largest count of its rows and every remote
			// code; each row already counts the files of the whole family.
			if local, ok := voiceSourceTagForID(v.SourceTags, 51); !ok || local.Count != editions || !v.Local || len(v.RemoteObservations) != editions {
				t.Errorf("%d editions: voice work %d sources = %+v with %d remote codes, want %d of each", editions, family, v.SourceTags, len(v.RemoteObservations), editions)
			}
			if !c.Local || !c.Remote || !slices.ContainsFunc(c.SourceTags, func(tag circleSourceStat) bool { return tag.SourceID != nil && *tag.SourceID == 51 }) {
				t.Errorf("%d editions: circle work %d sources = %+v, want local files and Example Remote", editions, family, c.SourceTags)
			}
		}
	}
	for page, counts := range statements {
		if counts[0] == 0 || counts[0] != counts[1] {
			t.Errorf("%s page ran %d statements for 2 editions and %d for 6, want the same number", page, counts[0], counts[1])
		}
	}
}

func creditNames(credits []voiceCredit) []string {
	names := []string{}
	for _, credit := range credits {
		names = append(names, credit.DisplayName)
	}
	return names
}

// countReads opens the test database again with a reader pool that counts the
// statements it runs.
func countReads(t *testing.T, db *sqlutil.DB) (*sqlutil.DB, *atomic.Int64) {
	t.Helper()
	var sequence int
	var name, path string
	if err := db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	statements := &atomic.Int64{}
	readers := sql.OpenDB(countingConnector{driver: db.Readers().Driver(), dsn: "file:" + strings.ReplaceAll(path, `\`, "/"), statements: statements})
	readers.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = readers.Close() })
	return sqlutil.NewDB(readers, db.Writer()), statements
}

type countingConnector struct {
	driver     driver.Driver
	dsn        string
	statements *atomic.Int64
}

func (c countingConnector) Driver() driver.Driver { return c.driver }

func (c countingConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.driver.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return countingConn{Conn: conn, statements: c.statements}, nil
}

type countingConn struct {
	driver.Conn
	statements *atomic.Int64
}

func (c countingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.statements.Add(1)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}
