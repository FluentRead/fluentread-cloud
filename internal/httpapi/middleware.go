package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/service"
)

type ctxKey string

const (
	ctxKeyRequestID ctxKey = "request_id"
	ctxKeyPrincipal ctxKey = "principal"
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
	status int
	bytes  int
	userID string
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	if sr.status == 0 {
		sr.status = http.StatusOK
	}
	n, err := sr.ResponseWriter.Write(b)
	sr.bytes += n
	return n, err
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
		if strings.HasPrefix(r.URL.Path, "/v1/") || strings.HasPrefix(r.URL.Path, "/api/admin/") {
			h.Set("Cache-Control", "no-store")
			h.Set("Pragma", "no-cache")
			h.Set("X-Frame-Options", "DENY")
		}
		if s.cfg.Env == config.EnvProd {
			h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
					)
				}
				s.writeError(w, r, domain.NewAPIError(http.StatusInternalServerError, domain.ErrCodeInternal, "internal server error", nil))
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

		if sr, ok := w.(*statusRecorder); ok {
			sr.userID = principal.UserID
		}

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
	if err != nil {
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
