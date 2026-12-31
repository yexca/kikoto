package metadatatags_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/testfixture"
)

// A creator page reads the tags of all its works at once and a work's own page
// reads them alone; both must show the same tags.
func TestEditionTagsReadTogetherMatchEachEditionAlone(t *testing.T) {
	t.Parallel()
	db := openTagDB(t)
	ctx := context.Background()
	for id := int64(1); id <= 6; id++ {
		execTag(t, db, "INSERT INTO work(id,primary_code,title) VALUES (?,?,'Example')", id, testfixture.WorkCodeAt(int(id)))
	}
	// Concept 12 merges into 11 and 14 into 13, which is hidden. Concept 16
	// was added by hand and has no genre id.
	for _, tag := range []struct {
		id     int64
		key    string
		name   string
		genre  any
		merged any
		hidden bool
	}{
		{11, "dlsite-genre:101", "Alpha", 101, nil, false},
		{12, "dlsite-genre:102", "Beta", 102, 11, false},
		{13, "dlsite-genre:103", "Gamma", 103, nil, true},
		{14, "dlsite-genre:104", "Delta", 104, 13, false},
		{16, "custom:example", "Custom", nil, nil, false},
	} {
		execTag(t, db, "INSERT INTO tag(id,namespace,normalized_name,display_name) VALUES (?,'metadata',?,?)", tag.id, tag.key, tag.name)
		execTag(t, db, "INSERT INTO metadata_tag(tag_id,dlsite_genre_id,hidden) VALUES (?,?,?)", tag.id, tag.genre, tag.hidden)
		if tag.merged != nil {
			execTag(t, db, "UPDATE metadata_tag SET merged_into_tag_id=? WHERE tag_id=?", tag.merged, tag.id)
		}
	}
	execTag(t, db, "INSERT INTO dlsite_genre_name(genre_id,language,name) VALUES (101,'zh-cn','阿尔法'),(102,'en-us','Beta'),(104,'ja-jp','Delta')")
	execTag(t, db, "INSERT INTO work_dlsite_genre(work_id,genre_id) VALUES (1,102),(1,103),(2,101),(3,999)")
	execTag(t, db, "INSERT INTO work_tag_override(work_id,tag_id,action) VALUES (1,16,'add'),(2,12,'remove'),(5,16,'add')")

	editions := []metadatatags.EditionTags{
		{WorkID: 1, SourceID: 1, Legacy: []string{"Ignored beside genres"}},
		{WorkID: 2, SourceID: 2},
		{WorkID: 3, SourceID: 3, Legacy: []string{"Ignored beside genres"}},
		{WorkID: 4, SourceID: 4, Legacy: []string{" beta ", "Unknown name", "", "Delta"}},
		{WorkID: 5, SourceID: 1},
		{WorkID: 6, SourceID: 6},
	}
	want := map[string][][]string{
		"stored":  {{"Alpha", "Custom"}, {}, {}, {"Alpha", "Unknown name"}, {"Alpha", "Custom"}, {}},
		"chinese": {{"阿尔法", "Custom"}, {}, {}, {"阿尔法", "Unknown name"}, {"阿尔法", "Custom"}, {}},
	}
	for name, priorities := range map[string][]string{"stored": nil, "chinese": {"zh-cn"}} {
		together, err := metadatatags.PresentEditions(ctx, db, editions, priorities)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(together, want[name]) {
			t.Errorf("%s tags = %v, want %v", name, together, want[name])
		}
		for index, edition := range editions {
			alone, err := metadatatags.Presentation(ctx, db, edition.WorkID, edition.SourceID, edition.Legacy, priorities)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(together[index], alone) {
				t.Errorf("%s tags of work %d = %v together and %v alone", name, edition.WorkID, together[index], alone)
			}
		}
	}
}
