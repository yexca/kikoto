package httpapi

import (
	"net/http"

	"github.com/yexca/kikoto/backend/internal/buildinfo"
)

// The API levels tell a client that is released on its own, such as a native
// app, whether it and this server work together. contract/api.json records
// them with every route; docs/development/api-compatibility.md has the rules
// for raising them.
const (
	apiLevel          = 2
	minClientAPILevel = 1
)

type healthResponse struct {
	Status            string `json:"status"`
	Version           string `json:"version"`
	APILevel          int    `json:"apiLevel"`
	MinClientAPILevel int    `json:"minClientApiLevel"`
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{
		Status:            "ok",
		Version:           buildinfo.Version,
		APILevel:          apiLevel,
		MinClientAPILevel: minClientAPILevel,
	})
}
