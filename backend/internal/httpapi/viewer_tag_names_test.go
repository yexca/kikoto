package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// seedViewerTagGenre teaches DLsite genre 1 a Japanese and a Chinese name and
// returns its shared tag. Account 1 reads metadata in Chinese, account 2 has
// no preference.
func seedViewerTagGenre(t *testing.T, db *sqlutil.DB) int64 {
	t.Helper()
	metadataReviewExec(t, db, "INSERT INTO user_account (id, username, role) VALUES (1, 'synthetic-chinese', 'admin'), (2, 'synthetic-origin', 'admin')")
	setUserMetadataLanguages(t, db, 1, `["zh-cn"]`)
	metadataReviewExec(t, db, "INSERT INTO dlsite_genre_name (genre_id, language, name) VALUES (1, 'ja-jp', '合成日本語タグ'), (1, 'zh-cn', '合成中文标签')")
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	id, err := metadatatags.EnsureGenreTx(context.Background(), tx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := metadatatags.RefreshNamesTx(context.Background(), tx, metadatatags.StoredLanguages, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return id
}

var viewerTagNames = map[int64]string{1: "合成中文标签", 2: "合成日本語タグ"}

func viewerTagActor(id int64) account.User {
	return account.User{ID: id, Role: "admin", Permissions: account.PermissionsForRole("admin")}
}

// The fetched side of a metadata preview names its tags in the viewer's
// languages, as the current side does, whatever language the provider
// answered in, so merging both lists a shared tag once.
func TestMetadataPreviewNamesFetchedTagsForTheViewer(t *testing.T) {
	t.Parallel()
	f := newRemoteFallbackFixture(t, 61, nil)
	tag := seedViewerTagGenre(t, f.db)
	metadataReviewExec(t, f.db, "INSERT INTO work_tag (work_id, tag_id, source) VALUES (?, ?, 'test')", f.workID, tag)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 7, "source_id": f.code, "title": "Example Work 61",
			"tags": []any{
				map[string]any{"id": 9, "name": "来源标签", "i18n": map[string]any{"ja-jp": map[string]any{"name": "合成日本語タグ"}}},
				map[string]any{"id": 10, "name": "其他标签", "i18n": map[string]any{
					"ja-jp": map[string]any{"name": "他のタグ"}, "zh-cn": map[string]any{"name": "其他标签"}}},
			},
		})
	}))
	defer remote.Close()
	sourceID := f.addSource(t, "A", 10, remote.URL)
	f.server.dlsiteClient = previewDLsiteClient{product: dlsite.Product{
		WorkNo: f.code, ProductName: "Example Work 61", Genres: []dlsite.Genre{{ID: 1, Name: "合成日本語タグ"}, {ID: 2, Name: "他のタグ"}},
	}}
	other := map[int64]string{1: "其他标签", 2: "他のタグ"}
	for viewer, name := range viewerTagNames {
		for provider, test := range map[string]struct {
			body string
			want []string
		}{
			"remote": {`{"sourceId":` + strconv.FormatInt(sourceID, 10) + `}`, []string{name, other[viewer]}},
			// Nothing has taught the library genre 2 another name.
			"dlsite": {`{}`, []string{name, "他のタグ"}},
		} {
			request := httptest.NewRequest(http.MethodPost, "/api/works/"+strconv.FormatInt(f.workID, 10)+"/metadata-preview", strings.NewReader(test.body))
			request = request.WithContext(context.WithValue(request.Context(), currentUserKey, viewerTagActor(viewer)))
			request.SetPathValue("id", strconv.FormatInt(f.workID, 10))
			response := httptest.NewRecorder()
			f.server.createWorkMetadataPreview(response, request)
			var preview workMetadataPreviewResponse
			if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil || response.Code != http.StatusOK {
				t.Fatalf("%s preview for account %d = %d %s", provider, viewer, response.Code, response.Body.String())
			}
			if !reflect.DeepEqual(preview.Fetched.Tags, test.want) || !reflect.DeepEqual(preview.Current.Tags, []string{name}) {
				t.Errorf("%s preview for account %d: fetched %v, current %v; want %v", provider, viewer, preview.Fetched.Tags, preview.Current.Tags, test.want)
			}
		}
	}
}

// A For you reason names a tag as the card below it does.
func TestForYouReasonNamesATagForTheViewer(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	tag := seedViewerTagGenre(t, db)
	metadataReviewExec(t, db, "INSERT INTO file_source (id, code, display_name, source_type) VALUES (1, 'example_local', 'Example Local', 'local_folder')")
	for id := 1; id <= 6; id++ {
		metadataReviewExec(t, db, "INSERT INTO work (id, primary_code, title) VALUES (?, ?, 'Example Work')", id, "RJ0000000"+strconv.Itoa(id))
		metadataReviewExec(t, db, "INSERT INTO work_source_presence (work_id, file_source_id, presence_type, availability) VALUES (?, 1, 'local', 'available')", id)
		if id <= 2 {
			metadataReviewExec(t, db, "INSERT INTO work_tag (work_id, tag_id, source) VALUES (?, ?, 'test')", id, tag)
		}
	}
	metadataReviewExec(t, db, "INSERT INTO user_work_state (user_id, work_id, listening_status, rating) VALUES (1, 1, 'finished', 5), (2, 1, 'finished', 5)")
	publishRecommendationTestCatalog(t, server)
	for viewer, name := range viewerTagNames {
		request := httptest.NewRequest(http.MethodPost, "/api/for-you/draw", strings.NewReader(`{"columns":["maybe_like"]}`))
		response := httptest.NewRecorder()
		server.drawForYou(response, request.WithContext(context.WithValue(request.Context(), currentUserKey, viewerTagActor(viewer))))
		var draw forYouResponse
		if err := json.Unmarshal(response.Body.Bytes(), &draw); err != nil || response.Code != http.StatusOK {
			t.Fatalf("draw = %d %s", response.Code, response.Body.String())
		}
		found := false
		for _, item := range draw.Columns[0].Items {
			if item.Reason.Kind == "liked_tag" {
				found = true
				if item.Reason.Name != name || !reflect.DeepEqual(item.Work.Tags, []string{name}) {
					t.Errorf("account %d: reason names %q, card %v; want %q", viewer, item.Reason.Name, item.Work.Tags, name)
				}
			}
		}
		if !found {
			t.Errorf("account %d drew no work for its tag: %s", viewer, response.Body.String())
		}
	}
}

// The cards of works outside the library, of a folder source and of
// discovery, name their tags for the viewer, and the name shown finds them.
func TestCardsOutsideTheLibraryNameTagsForTheViewer(t *testing.T) {
	t.Parallel()
	_, server, _, sourceID := indexedOpenListSource(t)
	seedViewerTagGenre(t, server.db)
	card := codeCardFromProduct("RJ00000002", dlsite.Product{WorkName: "Synthetic Title", Genres: []dlsite.Genre{{ID: 1, Name: "合成日本語タグ"}}})
	if err := codecard.Save(t.Context(), server.db, card, time.Now()); err != nil {
		t.Fatal(err)
	}
	for viewer, name := range viewerTagNames {
		actor := viewerTagActor(viewer)
		shown := []string{}
		for _, work := range listFolderCards(t, server, actor, sourceID).Works {
			if work.RemoteCode == "RJ00000002" {
				shown = work.Tags
			}
		}
		if !reflect.DeepEqual(shown, []string{name}) {
			t.Errorf("account %d: folder card tags = %v, want %s", viewer, shown, name)
		}
		if _, _, codes, _ := searchOpenListSourceWorks(t, server, actor, sourceID, "tag:"+name); !reflect.DeepEqual(codes, []string{"RJ00000002"}) {
			t.Errorf("account %d: codes by the shown tag = %v", viewer, codes)
		}
		items, err := server.dltreeWorkItems(context.WithValue(t.Context(), currentUserKey, actor), actor, []string{"RJ00000002"})
		if err != nil || len(items) != 1 || !reflect.DeepEqual(items[0].Fallback.Tags, []string{name}) {
			t.Errorf("account %d: listed card = %+v, %v; want %s", viewer, items, err, name)
		}
	}
}
