package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/record"
)

func TestRecordFavoriteAnswersWithTheFavoritesOfTheItemsFolder(t *testing.T) {
	t.Parallel()
	server := newRecordTestServer(t)
	put := func(path, body string, permissions ...string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		request.SetPathValue("id", strings.Split(path, "/")[4])
		request = request.WithContext(context.WithValue(request.Context(), currentUserKey, currentUser{ID: 1, Permissions: permissions}))
		response := httptest.NewRecorder()
		if strings.Contains(path, "/folders/") {
			server.server.setRecordFolderFavorite(response, request)
		} else {
			server.server.setRecordAssetFavorite(response, request)
		}
		return response
	}
	var trip int64
	if err := server.server.db.QueryRow(`SELECT id FROM record_folder WHERE name='trip'`).Scan(&trip); err != nil {
		t.Fatal(err)
	}
	clip := "/api/records/assets/" + strconv.FormatInt(server.ids["Day 1.mp4"], 10) + "/favorite"
	folder := "/api/records/folders/" + strconv.FormatInt(trip, 10) + "/favorite"

	for _, refused := range []struct {
		path, body string
		permission string
		code       int
	}{
		{clip, `{"favorite":true}`, "library:read", http.StatusForbidden},
		{clip, `{}`, "favorites:write", http.StatusBadRequest},
		{"/api/records/assets/0/favorite", `{"favorite":true}`, "favorites:write", http.StatusBadRequest},
		{"/api/records/assets/999999/favorite", `{"favorite":true}`, "favorites:write", http.StatusNotFound},
		{"/api/records/folders/999999/favorite", `{"favorite":true}`, "favorites:write", http.StatusNotFound},
	} {
		if response := put(refused.path, refused.body, refused.permission); response.Code != refused.code {
			t.Fatalf("PUT %s %s with %s = %d, want %d", refused.path, refused.body, refused.permission, response.Code, refused.code)
		}
	}

	type answer struct {
		FolderID  int64            `json:"folderId"`
		Favorites record.Favorites `json:"favorites"`
	}
	mark := func(path string) (out answer) {
		t.Helper()
		response := put(path, `{"favorite":true}`, "favorites:write")
		if err := json.Unmarshal(response.Body.Bytes(), &out); err != nil || response.Code != http.StatusOK {
			t.Fatalf("PUT %s = %d %s, %v", path, response.Code, response.Body.String(), err)
		}
		return out
	}
	if got := mark(clip); got.FolderID != trip || len(got.Favorites.Videos) != 1 || got.Favorites.Videos[0].StreamURL == "" || got.Favorites.Videos[0].ThumbnailURL == "" {
		t.Fatalf("marking a video = %+v, want it with its URLs in folder %d", got, trip)
	}
	if got := mark(folder); got.FolderID != 0 || len(got.Favorites.Folders) != 1 || got.Favorites.Folders[0].ID != trip {
		t.Fatalf("marking a folder of the root = %+v", got)
	}

	var listing answer
	response := server.get("/api/records/tree?folderId="+strconv.FormatInt(trip, 10), true)
	if err := json.Unmarshal(response.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	if len(listing.Favorites.Videos) != 1 || listing.Favorites.Videos[0].StreamURL == "" || listing.Favorites.Photos == nil {
		t.Fatalf("listed favorites = %+v", listing.Favorites)
	}
}
