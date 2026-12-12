package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/web"
)

const webUICSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func resolveWebDistFS(env string) fs.FS {
	if embedded, err := web.DistFS(); err == nil {
		if f, err := embedded.Open("index.html"); err == nil {
			_ = f.Close()
			return embedded
		}
	}
	// Disk fallback is strictly restricted to APP_ENV=dev so production never serves loose disk files.
	if env == config.EnvDev {
		diskFS := os.DirFS("web/dist")
		if f, err := diskFS.Open("index.html"); err == nil {
			_ = f.Close()
			return diskFS
		}
	}
	return nil
}

func hasHiddenPathSegment(p string) bool {
	trimmed := strings.TrimPrefix(p, "/")
	if trimmed == "" {
		return false
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func computeETag(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:12]) + `"`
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

	// Block any path segment starting with "." (e.g., /.gitkeep, /.env, /.well-known/..).
	if hasHiddenPathSegment(r.URL.Path) || hasHiddenPathSegment(path.Clean("/"+r.URL.Path)) {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Security-Policy", webUICSP)
	w.Header().Set("X-Frame-Options", "DENY")

	dist := s.webDistFS
	fileSrv := s.webFileServer
	if dist == nil && s.cfg.Env == config.EnvDev {
		dist = resolveWebDistFS(s.cfg.Env)
		if dist != nil {
			fileSrv = http.FileServer(http.FS(dist))
		}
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
				fileSrv.ServeHTTP(w, r)
				return
			}
		}
	}

	// SPA history fallback -> index.html with ETag / 304 Not Modified support.
	indexBytes := s.webIndexBytes
	indexETag := s.webIndexETag
	if len(indexBytes) == 0 || s.cfg.Env == config.EnvDev {
		b, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			s.writeError(w, r, domain.NewAPIError(http.StatusInternalServerError, domain.ErrCodeInternal, "web console index unavailable", nil))
			return
		}
		indexBytes = b
		indexETag = computeETag(b)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", indexETag)
	if matchesIfNoneMatch(r.Header.Get("If-None-Match"), indexETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(indexBytes)
	}
}
