package httpapi

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	// Vite emits content-hashed file names under /assets/, so a URL never
	// changes meaning and may be cached for a year.
	staticImmutableCacheControl = "public, max-age=31536000, immutable"
	// The app shell, service worker, and manifest must be revalidated so a
	// deploy is picked up on the next navigation.
	staticRevalidateCacheControl = "no-cache"
	staticDefaultCacheControl    = "public, max-age=3600"
)

func staticCacheControl(requestPath string) string {
	switch {
	case strings.HasPrefix(requestPath, "/assets/"):
		return staticImmutableCacheControl
	case requestPath == "/sw.js", requestPath == "/theme-bootstrap.js", requestPath == "/manifest.webmanifest", strings.HasSuffix(requestPath, ".html"):
		return staticRevalidateCacheControl
	default:
		return staticDefaultCacheControl
	}
}

func (s *Server) staticAppHandler(apiHandler http.Handler) http.Handler {
	staticRoot := strings.TrimSpace(s.cfg.StaticDir)
	indexPath := filepath.Join(staticRoot, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || strings.HasPrefix(r.URL.Path, "/api/") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", appContentSecurityPolicy)

		requestPath := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		relPath := strings.TrimPrefix(requestPath, "/")
		candidate, err := safeStaticPath(staticRoot, relPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			w.Header().Set("Cache-Control", staticCacheControl(requestPath))
			if path.Ext(requestPath) == ".webmanifest" {
				w.Header().Set("Content-Type", "application/manifest+json")
			}
			http.ServeFile(w, r, candidate)
			return
		}
		// A missing hashed asset is a stale or mistyped URL, not an app route;
		// answering with the HTML shell would be cached as a script or style.
		if strings.HasPrefix(requestPath, "/assets/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", staticRevalidateCacheControl)
		http.ServeFile(w, r, indexPath)
	})
}

func safeStaticPath(root string, relPath string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(filepath.Join(absRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes static root")
	}
	return absPath, nil
}
