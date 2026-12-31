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
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/metasync"
)

type previewDLsiteClient struct {
	product dlsite.Product
}

func (c previewDLsiteClient) FetchProduct(context.Context, string) (dlsite.Product, error) {
	return c.product, nil
}

func (previewDLsiteClient) DownloadCover(context.Context, dlsite.Product, string) (string, error) {
	return "", nil
}

func TestWorkMetadataPreviewDoesNotWriteProviderState(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	result, err := db.Exec(`INSERT INTO work (primary_code, title, description) VALUES ('RJ00000000', 'Current title', 'Current description')`)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := result.LastInsertId()
	server.dlsiteClient = previewDLsiteClient{product: dlsite.Product{
		WorkNo: "RJ00000000", ProductName: "Fetched title", IntroShort: "Fetched description",
		RegistDate: "2026-10-11", MakerName: "Example Circle", MakerID: "RG00001",
		Genres: []dlsite.Genre{{Name: "Example genre"}}, Creators: dlsite.Creators{"voice_by": {{Name: "Example Voice"}}},
		LanguageEditions: []dlsite.LanguageEdition{{WorkNo: "RJ00000000", DisplayOrder: 1, Label: "日本語", Lang: "JPN"}},
	}}
	request := httptest.NewRequest(http.MethodPost, "/api/works/"+strconv.FormatInt(workID, 10)+"/metadata-preview", strings.NewReader(`{}`))
	request = request.WithContext(context.WithValue(request.Context(), currentUserKey, currentUser{ID: 1, Permissions: []string{"metadata:sync"}}))
	request.SetPathValue("id", strconv.FormatInt(workID, 10))
	response := httptest.NewRecorder()
	server.createWorkMetadataPreview(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("preview status = %d, body = %s", response.Code, response.Body.String())
	}
	var payload workMetadataPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Current.Title != "Current title" || payload.Fetched.Title != "Fetched title" || payload.Fetched.Circle != "Example Circle" {
		t.Fatalf("preview values = %+v", payload)
	}
	var snapshots int
	if err := db.QueryRow("SELECT COUNT(*) FROM metadata_snapshot WHERE work_id = ?", workID).Scan(&snapshots); err != nil {
		t.Fatal(err)
	}
	if snapshots != 0 {
		t.Fatalf("preview wrote %d snapshots", snapshots)
	}
}

func TestWorkMetadataPreviewApplyAcceptsProviderValueWithoutManualOverride(t *testing.T) {
	t.Parallel()
	db := openMigratedTestDB(t)
	server := NewServer(db, config.Config{})
	result, err := db.Exec(`INSERT INTO work (primary_code, title) VALUES ('RJ00000001', 'Current title')`)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := result.LastInsertId()
	if _, err := db.Exec(`INSERT INTO user_account (id, username, display_name, role) VALUES (1, 'preview-user', 'Preview User', 'admin')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO work_manual_override(work_id, field_name, language, value_json) VALUES (?, 'title', '', '"Old manual title"')`, workID); err != nil {
		t.Fatal(err)
	}
	server.dlsiteClient = previewDLsiteClient{product: dlsite.Product{WorkNo: "RJ00000001", ProductName: "Fetched title"}}
	var baseUpdatedAt string
	if err := db.QueryRow("SELECT updated_at FROM work WHERE id = ?", workID).Scan(&baseUpdatedAt); err != nil {
		t.Fatal(err)
	}
	previewProduct := dlsite.Product{WorkNo: "RJ00000001", ProductName: "Fetched title"}
	previewID := server.storeMetadataPreview(metadataPreviewRecord{
		WorkID: workID, UserID: 1, PrimaryCode: "RJ00000001", BaseUpdatedAt: baseUpdatedAt,
		Product:   &previewProduct,
		CreatedAt: time.Now().UTC(),
	})
	body := `{"previewId":` + mustJSON(previewID) + `,"baseUpdatedAt":` + mustJSON(baseUpdatedAt) + `,"selections":{"title":"fetched","description":"manual","releaseDate":"manual","ageRating":"manual"},"values":{"title":"Fetched title","titleLanguage":"origin","description":"Authored description","releaseDate":"2026-10-11","ageRating":"general"}}`
	request := httptest.NewRequest(http.MethodPost, "/api/works/"+strconv.FormatInt(workID, 10)+"/metadata-preview/apply", strings.NewReader(body))
	request = request.WithContext(context.WithValue(request.Context(), currentUserKey, account.User{ID: 1, Permissions: []string{"library:write", "metadata:sync"}}))
	request.SetPathValue("id", strconv.FormatInt(workID, 10))
	response := httptest.NewRecorder()
	server.applyWorkMetadataPreview(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("apply status = %d, body = %s", response.Code, response.Body.String())
	}
	var title string
	if err := db.QueryRow("SELECT title FROM work WHERE id = ?", workID).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "Fetched title" {
		t.Fatalf("stored title = %q", title)
	}
	var description, releaseDate, ageRating string
	if err := db.QueryRow(`SELECT
		(SELECT value_json FROM work_manual_override WHERE work_id = ? AND field_name = 'description'),
		(SELECT value_json FROM work_manual_override WHERE work_id = ? AND field_name = 'release_date'),
		(SELECT value_json FROM work_manual_override WHERE work_id = ? AND field_name = 'age_rating')`, workID, workID, workID).Scan(&description, &releaseDate, &ageRating); err != nil {
		t.Fatal(err)
	}
	if description != `"Authored description"` || releaseDate != `"2026-10-11"` || ageRating != `"general"` {
		t.Fatalf("scalar manual overrides = %q/%q/%q", description, releaseDate, ageRating)
	}
	var manualCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM work_manual_override WHERE work_id = ? AND field_name = 'title'", workID).Scan(&manualCount); err != nil {
		t.Fatal(err)
	}
	if manualCount != 0 {
		t.Fatalf("provider selection left %d manual title overrides", manualCount)
	}
}

// applyFetchedPreview previews the work's metadata and saves the fetched title
// with the given tag selection, returning both tag lists as the editor does.
func applyFetchedPreview(t *testing.T, server *Server, workID int64, options, tagSelection string) {
	t.Helper()
	call := func(handler http.HandlerFunc, target, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/works/"+strconv.FormatInt(workID, 10)+target, strings.NewReader(body))
		request = request.WithContext(context.WithValue(request.Context(), currentUserKey, account.User{ID: 1, Role: "admin", Permissions: account.PermissionsForRole("admin")}))
		request.SetPathValue("id", strconv.FormatInt(workID, 10))
		response := httptest.NewRecorder()
		handler(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", target, response.Code, response.Body.String())
		}
		return response
	}
	var preview workMetadataPreviewResponse
	if err := json.Unmarshal(call(server.createWorkMetadataPreview, "/metadata-preview", options).Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	call(server.applyWorkMetadataPreview, "/metadata-preview/apply", mustJSON(workMetadataPreviewApplyRequest{
		PreviewID: preview.PreviewID, BaseUpdatedAt: preview.BaseUpdatedAt,
		Selections: map[string]string{"title": "fetched", "tags": tagSelection},
		Values:     preview.Fetched, CurrentTags: preview.Current.TagItems, FetchedTags: preview.Fetched.TagItems,
	}))
}

// Keeping or merging the current tags adds by hand only those the provider
// does not give: a tag both sides have stays the provider's, and a manual tag
// stays even when its id equals the DLsite genre id of a fetched tag. A tag
// removed by hand stays removed unless the merge lists it again.
func TestMetadataPreviewKeepsOnlyTagsTheProviderDoesNotGive(t *testing.T) {
	t.Parallel()
	for ordinal, test := range []struct {
		provider, selection string
	}{{"dlsite", "merged"}, {"dlsite", "current"}, {"remote", "merged"}, {"remote", "current"}} {
		t.Run(test.provider+" "+test.selection, func(t *testing.T) {
			t.Parallel()
			f := newRemoteFallbackFixture(t, 70+ordinal, nil)
			metadataReviewExec(t, f.db, "INSERT INTO user_account (id, username, role) VALUES (1, 'synthetic-admin', 'admin')")
			var genres []dlsite.Genre
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				tags := []any{}
				for _, genre := range genres {
					tags = append(tags, map[string]any{"id": genre.ID, "name": genre.Name})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "source_id": f.code, "title": "Example Work", "tags": tags})
			}))
			defer remote.Close()
			metadataReviewExec(t, f.db, "INSERT INTO dlsite_genre_name (genre_id, language, name) VALUES (9001, 'ja-jp', 'Shared Tag'), (9002, 'ja-jp', 'Dropped Tag'), (9003, 'ja-jp', 'Removed Tag')")
			options := `{}`
			if test.provider == "remote" {
				source := f.addSource(t, "A", 10, remote.URL)
				f.enable(t, source)
				options = `{"sourceId":` + strconv.FormatInt(source, 10) + `}`
			}
			refresh := func(selection string, fetched ...dlsite.Genre) {
				t.Helper()
				genres = fetched
				f.server.dlsiteClient = previewDLsiteClient{product: dlsite.Product{WorkNo: f.code, ProductName: "Example Work", Genres: fetched}}
				applyFetchedPreview(t, f.server, f.workID, options, selection)
			}
			shared, removed := dlsite.Genre{ID: 9001, Name: "Shared Tag"}, dlsite.Genre{ID: 9003, Name: "Removed Tag"}
			refresh("fetched", shared, dlsite.Genre{ID: 9002, Name: "Dropped Tag"}, removed)
			var removedID int64
			if err := f.db.QueryRow("SELECT tag_id FROM metadata_tag WHERE dlsite_genre_id = 9003").Scan(&removedID); err != nil {
				t.Fatal(err)
			}

			tx, err := f.db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback() }()
			manual, err := metadatatags.CreateTx(t.Context(), tx, "Manual Tag", 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := metadatatags.SetOverridesTx(t.Context(), tx, f.workID, []metadatatags.Override{{TagID: manual, Action: "add"}, {TagID: removedID, Action: "remove"}}, 1); err != nil {
				t.Fatal(err)
			}
			if err := metasync.ProjectWorkMetadataTagsTx(t.Context(), tx, f.workID, nil); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			metadataReviewExec(t, f.db, "INSERT INTO dlsite_genre_name (genre_id, language, name) VALUES (?, 'ja-jp', 'New Tag')", manual)
			refresh(test.selection, shared, removed, dlsite.Genre{ID: dlsite.GenreID(manual), Name: "New Tag"})

			tags, err := metadatatags.Read(t.Context(), f.db, f.workID)
			if err != nil {
				t.Fatal(err)
			}
			names := map[int64]string{removedID: "Removed Tag"}
			shown := map[string]bool{}
			wantShown := map[string]bool{"Shared Tag": true, "Dropped Tag": true, "Manual Tag": true, "New Tag": true}
			wantManual := map[string]string{"Dropped Tag": "add", "Manual Tag": "add"}
			if test.selection == "merged" {
				wantShown["Removed Tag"] = true
			} else {
				wantManual["Removed Tag"] = "remove"
			}
			for _, tag := range tags {
				names[tag.ID], shown[tag.DisplayName] = tag.DisplayName, true
			}
			if !reflect.DeepEqual(shown, wantShown) {
				t.Errorf("tags = %v, want %v", shown, wantShown)
			}
			overrides, err := metadatatags.Overrides(t.Context(), f.db, f.workID)
			if err != nil {
				t.Fatal(err)
			}
			manualTags := map[string]string{}
			for _, override := range overrides {
				manualTags[names[override.TagID]] = override.Action
			}
			if !reflect.DeepEqual(manualTags, wantManual) {
				t.Errorf("manual tags = %v, want %v", manualTags, wantManual)
			}
		})
	}
}
