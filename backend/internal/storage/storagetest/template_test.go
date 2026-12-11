package storagetest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage"
)

func TestTemplateDatabasesRemainIsolated(t *testing.T) {
	first := Open(t)
	if _, err := first.Exec("CREATE TABLE test_isolation_probe (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	second := Open(t)
	var count int
	if err := second.QueryRow("SELECT COUNT(*) FROM sqlite_schema WHERE name = 'test_isolation_probe'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("one test's schema change leaked into another database")
	}
	var journal string
	if err := second.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatal(err)
	}
	var foreignKeys int
	if err := second.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if journal != "wal" || foreignKeys != 1 {
		t.Fatal("test database must retain production WAL and foreign keys")
	}
	if second.Readers().Stats().MaxOpenConnections != storage.DefaultReadConnections || second.Writer().Stats().MaxOpenConnections != 1 {
		t.Fatal("test database must open with the production connection pools")
	}
	// Startup must accept the copied ledger and schema as an already migrated
	// installation.
	if err := storage.Migrate(second, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatalf("copied migration state is invalid: %v", err)
	}
}

func TestSeededTemplateStartsEachTestFromItsSeed(t *testing.T) {
	template := NewTemplate(func(db *sqlutil.DB) error {
		_, err := db.Exec(`INSERT INTO app_setting (key, value_json) VALUES ('library_mode', '"standard"')`)
		return err
	})
	first := template.Open(t)
	if _, err := first.Exec(`UPDATE app_setting SET value_json = '"storage_pool"' WHERE key = 'library_mode'`); err != nil {
		t.Fatal(err)
	}
	second := template.OpenFile(t, filepath.Join(t.TempDir(), "named.db"))
	var mode string
	if err := second.QueryRow(`SELECT value_json FROM app_setting WHERE key = 'library_mode'`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != `"standard"` {
		t.Fatalf("library_mode = %s, want the seeded value", mode)
	}
	var settings int
	if err := Open(t).QueryRow(`SELECT COUNT(*) FROM app_setting WHERE key = 'library_mode'`).Scan(&settings); err != nil {
		t.Fatal(err)
	}
	if settings != 0 {
		t.Fatal("a seeded template changed the unseeded schema")
	}
}

// The checkpointed template image is built from the embedded baseline path,
// so verify directly that it matches an empty database built through the full
// numbered migration chain.
func TestTemplateSchemaMatchesCompleteIncrementalChain(t *testing.T) {
	sourceDir := filepath.Join("..", "..", "..", "migrations")
	entries, err := os.ReadDir(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	numberedDir := t.TempDir()
	numberedFile := regexp.MustCompile(`^[0-9]{3}_.+\.sql$`)
	copied := 0
	for _, entry := range entries {
		if entry.IsDir() || !numberedFile.MatchString(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(sourceDir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(numberedDir, entry.Name()), data, 0o600); err != nil {
			t.Fatal(err)
		}
		copied++
	}
	if copied == 0 {
		t.Fatal("found no numbered migrations")
	}
	incremental, err := storage.Open(filepath.Join(t.TempDir(), "incremental.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = incremental.Close() })
	if err := storage.Migrate(incremental, numberedDir); err != nil {
		t.Fatalf("incremental Migrate() error = %v", err)
	}
	template := Open(t)
	if got, want := templateSchemaSummary(t, template), templateSchemaSummary(t, incremental); got != want {
		t.Fatalf("storagetest template differs from complete numbered migration chain:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func templateSchemaSummary(t *testing.T, db *sqlutil.DB) string {
	t.Helper()
	var out strings.Builder
	rows, err := db.Query(`
		SELECT type, name, sql
		FROM sqlite_schema
		WHERE sql IS NOT NULL
		  AND name NOT LIKE 'sqlite_%'
		  AND name NOT IN ('schema_migration', 'schema_state')
		ORDER BY type, name
	`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var kind, name, definition string
		if err := rows.Scan(&kind, &name, &definition); err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%s:%s=%s\n", kind, name, strings.Join(strings.Fields(definition), " "))
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	seqRows, err := db.Query(`SELECT name, seq FROM sqlite_sequence WHERE seq > 0 ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	for seqRows.Next() {
		var name string
		var seq int64
		if err := seqRows.Scan(&name, &seq); err != nil {
			_ = seqRows.Close()
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "seq:%s=%d\n", name, seq)
	}
	if err := seqRows.Close(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}
