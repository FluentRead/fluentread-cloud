package httpapi

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/service"
)

type ctxKey string

const (
	ctxKeyRequestID    ctxKey = "request_id"
	ctxKeyPrincipal    ctxKey = "principal"
	ctxKeyAdminSession ctxKey = "admin_session"
)

func requestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID).(string); ok {
		return v
	}
	return ""
}

func principalFromContext(ctx context.Context) (service.AuthPrincipal, bool) {
	v, ok := ctx.Value(ctxKeyPrincipal).(service.AuthPrincipal)
	return v, ok
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int
	userID      string
	wroteHeader bool
}

func (sr *statusRecorder) WriteHeader(code int) {
	if !sr.wroteHeader {
		sr.status = code
		sr.wroteHeader = true
		sr.ResponseWriter.WriteHeader(code)
	}
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	if !sr.wroteHeader {
		sr.status = http.StatusOK
		sr.wroteHeader = true
	}
	n, err := sr.ResponseWriter.Write(b)
	sr.bytes += n
	return n, err
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func setLoggedUserID(w http.ResponseWriter, userID string) {
	for w != nil {
		if sr, ok := w.(*statusRecorder); ok {
			sr.userID = userID
			return
		}
		if u, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			w = u.Unwrap()
		} else {
			return
		}
	}
}

func hasWrittenHeader(w http.ResponseWriter) bool {
	for w != nil {
		if sr, ok := w.(*statusRecorder); ok {
			return sr.wroteHeader
		}
		if gw, ok := w.(*gzipResponseWriter); ok {
			return gw.wroteHeader
		}
		if u, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			w = u.Unwrap()
		} else {
			return false
		}
	}
	return false
}

func (s *Server) requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := sanitizeRequestID(r.Header.Get("X-Request-Id"))
		if reqID == "" {
			var b [12]byte
			_, _ = rand.Read(b[:])
			reqID = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Request-Id", reqID)
		ctx := context.WithValue(r.Context(), ctxKeyRequestID, reqID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func sanitizeRequestID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) == 0 || len(trimmed) > 64 {
		return ""
	}
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !ok {
			return ""
		}
	}
	return trimmed
}

func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		h.Set("X-Permitted-Cross-Domain-Policies", "none")
		if strings.HasPrefix(r.URL.Path, "/v1/") || strings.HasPrefix(r.URL.Path, "/api/admin/") {
			h.Set("Cache-Control", "no-store")
			h.Set("Pragma", "no-cache")
		}
		if s.cfg.Env == config.EnvProd {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hard-skip ALL CORS headers on /api/admin/* and reject cross-origin preflights.
		if strings.HasPrefix(r.URL.Path, "/api/admin/") || r.URL.Path == "/api/admin" {
			if r.Method == http.MethodOptions && strings.TrimSpace(r.Header.Get("Origin")) != "" {
				s.writeError(w, r, domain.ErrForbidden("cross-origin preflight to admin API is forbidden"))
				return
			}
			next.ServeHTTP(w, r)
			return
		}

		// Always advertise Vary: Origin so shared caches never mix CORS responses across origins.
		w.Header().Add("Vary", "Origin")

		origin := r.Header.Get("Origin")
		if origin != "" && matchCORSOrigin(origin, s.cfg.CORSOrigins, s.cfg.Env) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, PUT, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, If-Match, If-None-Match, X-Vault-Version, Idempotency-Key, X-Request-Id")
			w.Header().Set("Access-Control-Expose-Headers", "ETag, X-Vault-Version, X-Vault-Revision, X-Request-Id, Retry-After")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return w
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	useGzip     bool
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func (g *gzipResponseWriter) decideCompression(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	if code == http.StatusNoContent || code == http.StatusNotModified || (code >= 100 && code < 200) {
		g.ResponseWriter.WriteHeader(code)
		return
	}
	if g.Header().Get("Content-Encoding") != "" {
		g.ResponseWriter.WriteHeader(code)
		return
	}
	ct := strings.ToLower(g.Header().Get("Content-Type"))
	if isCompressibleContentType(ct) {
		g.useGzip = true
		g.Header().Set("Content-Encoding", "gzip")
		g.Header().Add("Vary", "Accept-Encoding")
		g.Header().Del("Content-Length")
		gz := gzipWriterPool.Get().(*gzip.Writer)
		gz.Reset(g.ResponseWriter)
		g.gz = gz
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	g.decideCompression(code)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.decideCompression(http.StatusOK)
	}
	if g.useGzip && g.gz != nil {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzipResponseWriter) Close() {
	if g.gz != nil {
		_ = g.gz.Close()
		g.gz.Reset(io.Discard)
		gzipWriterPool.Put(g.gz)
		g.gz = nil
	}
}

func isCompressibleContentType(ct string) bool {
	if ct == "" {
		return false
	}
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	return strings.HasPrefix(ct, "text/") ||
		ct == "application/json" ||
		ct == "application/javascript" ||
		ct == "application/x-javascript" ||
		ct == "image/svg+xml"
}

func acceptsGzip(r *http.Request) bool {
	ae := r.Header.Get("Accept-Encoding")
	if ae == "" {
		return false
	}
	for _, part := range strings.Split(ae, ",") {
		item := strings.TrimSpace(strings.ToLower(part))
		if item == "gzip" {
			return true
		}
		if strings.HasPrefix(item, "gzip;") {
			// Respect explicit q=0 opt-out.
			if strings.Contains(item, "q=0") && !strings.Contains(item, "q=0.") {
				return false
			}
			return true
		}
	}
	return false
}

func (s *Server) gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.Method == http.MethodOptions ||
			r.URL.Path == "/api/admin/maintenance/backup" || !acceptsGzip(r) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: w}
		defer gw.Close()
		next.ServeHTTP(gw, r)
	})
}

// matchCORSOrigin validates origin strictly by parsed scheme and host (no naive prefix wildcards).
// Extension wildcards and localhost:* patterns are honored ONLY in dev/test environments.
func matchCORSOrigin(origin string, allowed []string, env string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Hostname() == "" {
		return false
	}
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}

	isNonProd := env == config.EnvDev || env == config.EnvTest

	for _, pattern := range allowed {
		if pattern == "" {
			continue
		}
		if pattern == origin {
			return true
		}
		if !isNonProd {
			continue
		}
		switch pattern {
		case "chrome-extension://*":
			if u.Scheme == "chrome-extension" {
				return true
			}
		case "moz-extension://*":
			if u.Scheme == "moz-extension" {
				return true
			}
		case "safari-web-extension://*":
			if u.Scheme == "safari-web-extension" {
				return true
			}
		case "http://localhost:*":
			if u.Scheme == "http" && u.Hostname() == "localhost" {
				return true
			}
		case "http://127.0.0.1:*":
			if u.Scheme == "http" && u.Hostname() == "127.0.0.1" {
				return true
			}
		}
	}
	return false
}

// accessLogMiddleware emits zero-knowledge structured logs (never logging Authorization, tokens, emails, IPs, or bodies).
func (s *Server) accessLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sr, r)

		if s.logger != nil {
			attrs := []any{
				slog.String("request_id", requestIDFromContext(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", sr.status),
				slog.Int("bytes", sr.bytes),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			}
			if sr.userID != "" {
				attrs = append(attrs, slog.String("user_id", sr.userID))
			}
			s.logger.Info("http_request", attrs...)
		}
	})
}

func (s *Server) recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if s.logger != nil {
					s.logger.Error("http_panic_recovered",
						slog.String("request_id", requestIDFromContext(r.Context())),
						slog.String("method", r.Method),
						slog.String("path", r.URL.Path),
						slog.Any("panic", rec),
					)
				}
				if !hasWrittenHeader(w) {
					s.writeError(w, r, domain.NewAPIError(http.StatusInternalServerError, domain.ErrCodeInternal, "internal server error", nil))
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withAuthIPRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := s.clientIP(r)
		if ok, retryAfter := s.authIPLimiter.Allow(ip); !ok {
			sec := int(retryAfter.Seconds())
			if sec < 1 {
				sec = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(sec))
			s.writeError(w, r, domain.ErrRateLimited(sec))
			return
		}
		next(w, r)
	}
}

func (s *Server) withReadyzIPRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := s.clientIP(r)
		if ok, retryAfter := s.readyzIPLimiter.Allow(ip); !ok {
			sec := int(retryAfter.Seconds())
			if sec < 1 {
				sec = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(sec))
			s.writeError(w, r, domain.ErrRateLimited(sec))
			return
		}
		next(w, r)
	}
}

func (s *Server) withBearerAuth(next http.HandlerFunc, applySyncLimit bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Coarse IP rate limiter runs BEFORE JWT verification and SQLite session lookup.
		ip := s.clientIP(r)
		if ok, retryAfter := s.apiIPLimiter.Allow(ip); !ok {
			sec := int(retryAfter.Seconds())
			if sec < 1 {
				sec = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(sec))
			s.writeError(w, r, domain.ErrRateLimited(sec))
			return
		}

		authz := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(authz) < 8 || !strings.EqualFold(authz[:7], "Bearer ") {
			s.writeError(w, r, domain.ErrUnauthorized("missing or invalid Authorization Bearer header"))
			return
		}
		token := strings.TrimSpace(authz[7:])
		if token == "" {
			s.writeError(w, r, domain.ErrUnauthorized("missing bearer token"))
			return
		}

		principal, err := s.auth.VerifyAccessToken(r.Context(), token)
		if err != nil {
			s.writeError(w, r, err)
			return
		}

		setLoggedUserID(w, principal.UserID)

		if applySyncLimit {
			if ok, retryAfter := s.syncUserLimiter.Allow(principal.UserID); !ok {
				sec := int(retryAfter.Seconds())
				if sec < 1 {
					sec = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(sec))
				s.writeError(w, r, domain.ErrRateLimited(sec))
				return
			}
		}

		ctx := context.WithValue(r.Context(), ctxKeyPrincipal, principal)
		next(w, r.WithContext(ctx))
	}
}

// clientIP extracts the rate-limiting client key:
// - NEVER trusts X-Forwarded-For unless r.RemoteAddr matches a configured TRUSTED_PROXIES CIDR.
// - When r.RemoteAddr is trusted, walks X-Forwarded-For from right to left and picks the
//   rightmost untrusted IP (ignoring spoofed left entries).
// - Buckets IPv6 addresses to their /64 prefix to prevent per-host address rotation bypasses.
func (s *Server) clientIP(r *http.Request) string {
	remoteAddr, ok := parseIPFromRemoteAddr(r.RemoteAddr)
	if !ok {
		return strings.TrimSpace(r.RemoteAddr)
	}

	resolved := remoteAddr
	if len(s.trustedProxies) > 0 && isTrustedIP(remoteAddr, s.trustedProxies) {
		if xffIP, found := extractRightmostUntrustedXFF(r.Header.Values("X-Forwarded-For"), s.trustedProxies); found {
			resolved = xffIP
		}
	}

	return bucketIPForRateLimit(resolved)
}

func parseIPFromRemoteAddr(raw string) (netip.Addr, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return netip.Addr{}, false
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil && host != "" {
		trimmed = host
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func extractRightmostUntrustedXFF(headerValues []string, trusted []netip.Prefix) (netip.Addr, bool) {
	if len(headerValues) == 0 {
		return netip.Addr{}, false
	}
	var tokens []string
	for _, hv := range headerValues {
		for _, part := range strings.Split(hv, ",") {
			t := strings.TrimSpace(part)
			if t != "" {
				tokens = append(tokens, t)
			}
		}
	}
	if len(tokens) == 0 {
		return netip.Addr{}, false
	}

	var leftmostValid netip.Addr
	hasValid := false
	for i := len(tokens) - 1; i >= 0; i-- {
		addr, ok := parseIPFromRemoteAddr(tokens[i])
		if !ok {
			// Stop walking on malformed header content so spoofed garbage cannot bypass extraction.
			break
		}
		leftmostValid = addr
		hasValid = true
		if !isTrustedIP(addr, trusted) {
			return addr, true
		}
	}
	if hasValid {
		return leftmostValid, true
	}
	return netip.Addr{}, false
}

func isTrustedIP(addr netip.Addr, trusted []netip.Prefix) bool {
	unmapped := addr.Unmap()
	for _, p := range trusted {
		if p.Contains(unmapped) {
			return true
		}
	}
	return false
}

func bucketIPForRateLimit(addr netip.Addr) string {
	unmapped := addr.Unmap()
	if unmapped.Is6() {
		return netip.PrefixFrom(unmapped, 64).Masked().String()
	}
	return unmapped.String()
}
