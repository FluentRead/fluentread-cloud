package httpapi

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"fluentread-cloud/internal/domain"
	"fluentread-cloud/web"
)

const webUICSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func resolveWebDistFS() fs.FS {
	if embedded, err := web.DistFS(); err == nil {
		if f, err := embedded.Open("index.html"); err == nil {
			_ = f.Close()
			return embedded
		}
	}
	// Fallback for local dev when assets were built to ./web/dist after compiling Go.
	diskFS := os.DirFS("web/dist")
	if f, err := diskFS.Open("index.html"); err == nil {
		_ = f.Close()
		return diskFS
	}
	return nil
}

func (s *Server) handleWebUI(w http.ResponseWriter, r *http.Request) {
	// Never return HTML for unknown API endpoints.
	if strings.HasPrefix(r.URL.Path, "/v1/") || strings.HasPrefix(r.URL.Path, "/api/") {
		s.writeError(w, r, domain.ErrNotFound("endpoint not found"))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Security-Policy", webUICSP)
	w.Header().Set("X-Frame-Options", "DENY")

	dist := s.webDistFS
	if dist == nil {
		dist = resolveWebDistFS()
	}
	if dist == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"service":        s.cfg.SiteName,
			"status":         "ok",
			"version":        s.cfg.Version,
			"env":            s.cfg.Env,
			"zero_knowledge": true,
			"web_ui":         "not built — run `make web-build` or use the Docker image to enable the built-in web console",
		})
		return
	}

	cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleanPath != "" && cleanPath != "." {
		if f, err := dist.Open(cleanPath); err == nil {
			stat, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !stat.IsDir() {
				if strings.HasPrefix(cleanPath, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.FileServer(http.FS(dist)).ServeHTTP(w, r)
				return
			}
		}
	}

	// SPA history fallback -> index.html
	indexBytes, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		s.writeError(w, r, domain.NewAPIError(http.StatusInternalServerError, domain.ErrCodeInternal, "web console index unavailable", nil))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(indexBytes)
	}
}
