package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/mailer"
	"fluentread-cloud/internal/service"
	"fluentread-cloud/internal/store"
)

const (
	adminSessionCookieName = "fr_admin_session"
	adminCookiePath        = "/api/admin"
	adminCSRFHeaderName    = "X-Requested-With"
	adminCSRFHeaderValue   = "FluentRead-Admin"
	minCustomQuotaBytes    = 64 * 1024          // 64 KiB
	maxCustomQuotaBytes    = 1024 * 1024 * 1024 // 1 GiB
	auditTimeLayout        = "2006-01-02T15:04:05.000000000Z"
)

type adminSessionPayload struct {
	SID string `json:"sid"`
	Exp int64  `json:"exp"`
	Iat int64  `json:"iat"`
}

func adminSessionFromContext(ctx context.Context) (adminSessionPayload, bool) {
	v, ok := ctx.Value(ctxKeyAdminSession).(adminSessionPayload)
	return v, ok
}

type lockoutRecord struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
	lastSeen    time.Time
}

// adminLoginLockout enforces consecutive-failure per-IP lockouts with bounded memory.
type adminLoginLockout struct {
	mu           sync.Mutex
	entries      map[string]*lockoutRecord
	maxFailures  int
	window       time.Duration
	lockDuration time.Duration
	maxKeys      int
}

func newAdminLoginLockout(maxFailures int, window, lockDuration time.Duration, maxKeys int) *adminLoginLockout {
	if maxFailures < 1 {
		maxFailures = 5
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	if lockDuration <= 0 {
		lockDuration = 15 * time.Minute
	}
	if maxKeys < 10 {
		maxKeys = 2000
	}
	return &adminLoginLockout{
		entries:      make(map[string]*lockoutRecord),
		maxFailures:  maxFailures,
		window:       window,
		lockDuration: lockDuration,
		maxKeys:      maxKeys,
	}
}

func (l *adminLoginLockout) Check(ip string, now time.Time) (locked bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rec, ok := l.entries[ip]
	if !ok {
		return false, 0
	}
	if now.Before(rec.lockedUntil) {
		rem := rec.lockedUntil.Sub(now)
		if rem < time.Second {
			rem = time.Second
		}
		return true, rem
	}
	if now.Sub(rec.windowStart) > l.window {
		delete(l.entries, ip)
	}
	return false, 0
}

// RecordFailure increments consecutive failures for ip. Returns (justLocked, retryAfter).
func (l *adminLoginLockout) RecordFailure(ip string, now time.Time) (justLocked bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) >= l.maxKeys {
		l.pruneLocked(now)
	}
	rec, ok := l.entries[ip]
	if !ok || now.Sub(rec.windowStart) > l.window || (!rec.lockedUntil.IsZero() && !now.Before(rec.lockedUntil)) {
		rec = &lockoutRecord{
			failures:    0,
			windowStart: now,
		}
		l.entries[ip] = rec
	}
	rec.lastSeen = now
	rec.failures++
	if rec.failures >= l.maxFailures {
		rec.lockedUntil = now.Add(l.lockDuration)
		return true, l.lockDuration
	}
	return false, 0
}

func (l *adminLoginLockout) Reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, ip)
}

func (l *adminLoginLockout) pruneLocked(now time.Time) {
	for k, rec := range l.entries {
		if now.After(rec.lockedUntil) && now.Sub(rec.windowStart) > l.window {
			delete(l.entries, k)
		}
	}
	if len(l.entries) >= l.maxKeys {
		// Evict oldest seen entry to keep memory strictly bounded.
		var oldestKey string
		var oldestTime time.Time
		for k, rec := range l.entries {
			if oldestKey == "" || rec.lastSeen.Before(oldestTime) {
				oldestKey = k
				oldestTime = rec.lastSeen
			}
		}
		if oldestKey != "" {
			delete(l.entries, oldestKey)
		}
	}
}

func sanitizeOperatorReason(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	lastSpace := false
	for _, r := range trimmed {
		if r == '\r' || r == '\n' || r == '\t' {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
		lastSpace = r == ' '
	}
	cleaned := strings.TrimSpace(b.String())
	runes := []rune(cleaned)
	if len(runes) > 240 {
		return string(runes[:240])
	}
	return cleaned
}

func appendAuditReason(detail, reason string) string {
	r := sanitizeOperatorReason(reason)
	if r == "" {
		return detail
	}
	if detail == "" {
		return "reason: " + r
	}
	return detail + " | reason: " + r
}

func sanitizeUserAgent(raw string) string {
	return sanitizeOperatorReason(raw)
}

// optionalNullableInt64 distinguishes an omitted JSON key from an explicit null or integer value.
type optionalNullableInt64 struct {
	Set bool
	Val *int64
}

func (o *optionalNullableInt64) UnmarshalJSON(data []byte) error {
	o.Set = true
	if strings.TrimSpace(string(data)) == "null" {
		o.Val = nil
		return nil
	}
	var v int64
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	o.Val = &v
	return nil
}

func (s *Server) adminEnabled() bool {
	return strings.TrimSpace(s.cfg.AdminToken) != ""
}

func (s *Server) verifyAdminToken(candidate string) bool {
	if !s.adminEnabled() {
		return false
	}
	a := sha256.Sum256([]byte(strings.TrimSpace(candidate)))
	b := sha256.Sum256([]byte(strings.TrimSpace(s.cfg.AdminToken)))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

func (s *Server) isTrustedForwardedHTTPS(r *http.Request) bool {
	if r == nil || len(s.trustedProxies) == 0 {
		return false
	}
	remoteAddr, ok := parseIPFromRemoteAddr(r.RemoteAddr)
	if !ok || !isTrustedIP(remoteAddr, s.trustedProxies) {
		return false
	}
	for _, headerName := range []string{"X-Forwarded-Proto", "X-Forwarded-Scheme", "X-Scheme"} {
		val := strings.TrimSpace(r.Header.Get(headerName))
		if idx := strings.IndexByte(val, ','); idx >= 0 {
			val = strings.TrimSpace(val[:idx])
		}
		if strings.EqualFold(val, "https") {
			return true
		}
	}
	return false
}

func (s *Server) matchesHTTPSPublicURLHost(r *http.Request) bool {
	if r == nil || strings.TrimSpace(s.cfg.PublicURL) == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(s.cfg.PublicURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, strings.TrimSpace(r.Host))
}

func (s *Server) requestWireScheme(r *http.Request) string {
	if r != nil {
		if r.TLS != nil || s.isTrustedForwardedHTTPS(r) || strings.EqualFold(r.URL.Scheme, "https") || s.matchesHTTPSPublicURLHost(r) {
			return "https"
		}
	}
	return "http"
}

func (s *Server) isHTTPSRequest(r *http.Request) bool {
	if s.requestWireScheme(r) == "https" {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(s.cfg.PublicURL)), "https://")
}

func (s *Server) issueAdminCookieValue(now time.Time) (string, adminSessionPayload, error) {
	var randBytes [16]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		return "", adminSessionPayload{}, err
	}
	ttl := s.cfg.AdminSessionTTL
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	p := adminSessionPayload{
		SID: hex.EncodeToString(randBytes[:]),
		Iat: now.Unix(),
		Exp: now.Add(ttl).Unix(),
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", adminSessionPayload{}, err
	}
	encPayload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, s.adminSignKey)
	mac.Write([]byte(encPayload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encPayload + "." + sig, p, nil
}

func (s *Server) parseAdminCookie(r *http.Request) (adminSessionPayload, bool) {
	if !s.adminEnabled() {
		return adminSessionPayload{}, false
	}
	cookie, err := r.Cookie(adminSessionCookieName)
	if err != nil || cookie.Value == "" {
		return adminSessionPayload{}, false
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return adminSessionPayload{}, false
	}
	mac := hmac.New(sha256.New, s.adminSignKey)
	mac.Write([]byte(parts[0]))
	expectedSig := mac.Sum(nil)

	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || subtle.ConstantTimeCompare(gotSig, expectedSig) != 1 {
		return adminSessionPayload{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return adminSessionPayload{}, false
	}
	var p adminSessionPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.SID == "" {
		return adminSessionPayload{}, false
	}
	now := time.Now().UTC()
	if now.Unix() >= p.Exp {
		return adminSessionPayload{}, false
	}
	revoked, err := s.store.IsAdminSessionRevoked(r.Context(), p.SID, now)
	if err != nil || revoked {
		return adminSessionPayload{}, false
	}
	return p, true
}

func (s *Server) setAdminCookie(w http.ResponseWriter, r *http.Request, value string, maxAgeSec int) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookieName,
		Value:    value,
		Path:     adminCookiePath,
		HttpOnly: true,
		Secure:   s.cfg.Env == config.EnvProd || s.isHTTPSRequest(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAgeSec,
	})
}

func (s *Server) checkAdminReadOrigin(r *http.Request) error {
	if secFetch := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); secFetch != "" {
		if strings.EqualFold(secFetch, "cross-site") {
			return domain.ErrForbidden("cross-site admin requests are forbidden")
		}
	}
	return nil
}

func (s *Server) checkAdminCSRF(r *http.Request) error {
	if r.Header.Get(adminCSRFHeaderName) != adminCSRFHeaderValue {
		return domain.ErrForbidden("missing required X-Requested-With header")
	}
	if secFetch := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); secFetch != "" {
		if !strings.EqualFold(secFetch, "same-origin") {
			return domain.ErrForbidden("cross-origin admin mutations are forbidden")
		}
	}
	expectedScheme := s.requestWireScheme(r)
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) || !strings.EqualFold(u.Scheme, expectedScheme) {
			return domain.ErrForbidden("cross-origin admin mutations are forbidden")
		}
	} else if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		u, err := url.Parse(referer)
		if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) || !strings.EqualFold(u.Scheme, expectedScheme) {
			return domain.ErrForbidden("cross-origin admin mutations are forbidden")
		}
	}
	return nil
}

func (s *Server) withAdminAuth(next http.HandlerFunc, requireCSRF bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.adminEnabled() {
			s.writeError(w, r, domain.ErrAdminDisabled())
			return
		}
		if requireCSRF {
			if err := s.checkAdminCSRF(r); err != nil {
				s.writeError(w, r, err)
				return
			}
		} else {
			if err := s.checkAdminReadOrigin(r); err != nil {
				s.writeError(w, r, err)
				return
			}
		}
		p, ok := s.parseAdminCookie(r)
		if !ok {
			s.writeError(w, r, domain.ErrUnauthorized("admin authentication required"))
			return
		}
		_ = s.store.TouchAdminSession(r.Context(), p.SID, time.Now().UTC())
		ctx := context.WithValue(r.Context(), ctxKeyAdminSession, p)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) recordAudit(r *http.Request, actor, action, target, status, detail string) {
	s.recordAuditForUser(r, actor, action, target, "", status, detail)
}

func (s *Server) recordAuditForUser(r *http.Request, actor, action, target, userID, status, detail string) {
	_ = s.store.RecordAuditLog(r.Context(), domain.AuditLogEntry{
		CreatedAt: time.Now().UTC().Format(auditTimeLayout),
		Actor:     actor,
		ActorType: actor,
		Action:    action,
		Target:    target,
		Status:    status,
		Detail:    detail,
		UserID:    userID,
	})
}

func maskEmailAddress(email string) string {
	parts := strings.Split(strings.TrimSpace(email), "@")
	if len(parts) != 2 || parts[0] == "" {
		return "***"
	}
	local := []rune(parts[0])
	if len(local) <= 2 {
		return string(local[:1]) + "***@" + parts[1]
	}
	return string(local[:2]) + "***@" + parts[1]
}

// --- Public Instance Info (Safe Non-Sensitive Portal Metadata) ---

func (s *Server) handlePublicInfo(w http.ResponseWriter, _ *http.Request) {
	regMode := s.cfg.RegistrationMode
	if regMode == "" {
		regMode = config.RegistrationOpen
	}
	uptimeSec := int64(time.Since(s.startedAt).Seconds())
	if uptimeSec < 0 {
		uptimeSec = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":            "ok",
		"site_name":         s.cfg.SiteName,
		"version":           s.cfg.Version,
		"env":               s.cfg.Env,
		"public_url":        s.cfg.PublicURL,
		"docs_url":          s.cfg.DocsURL,
		"homepage_url":      s.cfg.HomepageURL,
		"uptime_sec":        uptimeSec,
		"admin_enabled":     s.adminEnabled(),
		"show_admin_link":   s.cfg.PortalShowAdminLink,
		"registration_mode": regMode,
		"zero_knowledge":    true,
		"limits": map[string]any{
			"max_user_storage_bytes": s.cfg.MaxUserStorageBytes,
			"max_payload_bytes":      s.cfg.MaxPayloadBytes,
			"max_snapshots_per_slot": s.cfg.MaxSnapshotsPerSlot,
			"max_slots_per_user":     s.cfg.MaxSlotsPerUser,
			"max_sessions_per_user":  s.cfg.MaxSessionsPerUser,
		},
	})
}

// --- Admin Authentication ---

func (s *Server) handleAdminSession(w http.ResponseWriter, r *http.Request) {
	if err := s.checkAdminReadOrigin(r); err != nil {
		s.writeError(w, r, err)
		return
	}
	ip := s.clientIP(r)
	if ok, retryAfter := s.adminSessionLimiter.Allow(ip); !ok {
		sec := int(retryAfter.Seconds())
		if sec < 1 {
			sec = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(sec))
		s.writeError(w, r, domain.ErrRateLimited(sec))
		return
	}
	if !s.adminEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{
			"admin_enabled": false,
			"authenticated": false,
		})
		return
	}
	p, ok := s.parseAdminCookie(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"admin_enabled": true,
			"authenticated": false,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"admin_enabled": true,
		"authenticated": true,
		"expires_at":    time.Unix(p.Exp, 0).UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if !s.adminEnabled() {
		s.writeError(w, r, domain.ErrAdminDisabled())
		return
	}
	if err := s.checkAdminCSRF(r); err != nil {
		s.writeError(w, r, err)
		return
	}

	ip := s.clientIP(r)
	now := time.Now().UTC()

	// Strict per-IP consecutive-failure lockout (5 failures in 15m -> 15m lock).
	// NEVER write SQLite audit_logs on subsequent 429s while locked (prevents write-lock DoS).
	if locked, retryAfter := s.adminLoginLockout.Check(ip, now); locked {
		sec := int(retryAfter.Seconds())
		if sec < 1 {
			sec = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(sec))
		s.writeError(w, r, domain.ErrRateLimited(sec))
		return
	}

	// Global + per-IP brute-force limiters; NEVER write SQLite audit_logs on 429 (prevents write-lock DoS).
	if ok, retryAfter := s.adminLoginGlobalLimiter.Allow("global"); !ok {
		sec := int(retryAfter.Seconds())
		if sec < 1 {
			sec = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(sec))
		if s.logger != nil {
			s.logger.Warn("admin_login_rate_limited", slog.String("scope", "global"), slog.Int("retry_after_sec", sec))
		}
		s.writeError(w, r, domain.ErrRateLimited(sec))
		return
	}
	if ok, retryAfter := s.adminLoginLimiter.Allow(ip); !ok {
		sec := int(retryAfter.Seconds())
		if sec < 1 {
			sec = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(sec))
		if s.logger != nil {
			s.logger.Warn("admin_login_rate_limited", slog.String("scope", "ip"), slog.Int("retry_after_sec", sec))
		}
		s.writeError(w, r, domain.ErrRateLimited(sec))
		return
	}

	var req struct {
		Token string `json:"token"`
	}
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if !s.verifyAdminToken(req.Token) {
		justLocked, lockRetry := s.adminLoginLockout.RecordFailure(ip, now)
		if justLocked {
			sec := int(lockRetry.Seconds())
			if sec < 1 {
				sec = 1
			}
			s.recordAudit(r, "admin", "admin_login_locked", "console", "warn", fmt.Sprintf("ip=%s locked for %ds after 5 consecutive failed attempts", ip, sec))
			w.Header().Set("Retry-After", strconv.Itoa(sec))
			s.writeError(w, r, domain.ErrRateLimited(sec))
			return
		}
		s.recordAudit(r, "admin", "admin_login", "console", "failed", "invalid admin token")
		s.writeError(w, r, domain.ErrUnauthorized("invalid admin token"))
		return
	}

	s.adminLoginLockout.Reset(ip)

	cookieVal, payload, err := s.issueAdminCookieValue(now)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if err := s.store.CreateAdminSession(r.Context(), domain.AdminSessionRecord{
		ID:         payload.SID,
		IP:         ip,
		UserAgent:  sanitizeUserAgent(r.UserAgent()),
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  time.Unix(payload.Exp, 0).UTC(),
	}); err != nil {
		s.writeError(w, r, err)
		return
	}
	maxAge := int(payload.Exp - now.Unix())
	s.setAdminCookie(w, r, cookieVal, maxAge)
	s.recordAudit(r, "admin", "admin_login", "console", "ok", "admin session established")

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"session_id":    payload.SID,
		"expires_at":    time.Unix(payload.Exp, 0).UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.checkAdminCSRF(r); err != nil {
		s.writeError(w, r, err)
		return
	}
	if p, ok := s.parseAdminCookie(r); ok {
		_ = s.store.RevokeAdminSession(r.Context(), p.SID, time.Unix(p.Exp, 0).UTC())
		s.recordAudit(r, "admin", "admin_logout", "console", "ok", "admin session revoked")
	}
	s.setAdminCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminListSessions(w http.ResponseWriter, r *http.Request) {
	current, _ := adminSessionFromContext(r.Context())
	records, err := s.store.ListActiveAdminSessions(r.Context(), time.Now().UTC())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	sessions := make([]domain.AdminSessionInfo, 0, len(records))
	for _, rec := range records {
		sessions = append(sessions, domain.AdminSessionInfo{
			ID:         rec.ID,
			IsCurrent:  rec.ID == current.SID,
			IP:         rec.IP,
			UserAgent:  rec.UserAgent,
			CreatedAt:  rec.CreatedAt.UTC().Format(time.RFC3339),
			LastSeenAt: rec.LastSeenAt.UTC().Format(time.RFC3339),
			ExpiresAt:  rec.ExpiresAt.UTC().Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions": sessions,
		"total":    len(sessions),
	})
}

func (s *Server) handleAdminRevokeSessionByID(w http.ResponseWriter, r *http.Request) {
	sid := strings.TrimSpace(r.PathValue("id"))
	if sid == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("session id is required", nil))
		return
	}
	current, _ := adminSessionFromContext(r.Context())
	if err := s.store.RevokeAdminSessionByID(r.Context(), sid, time.Now().UTC()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("admin session not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}
	if sid == current.SID {
		s.setAdminCookie(w, r, "", -1)
	}
	s.recordAudit(r, "admin", "admin_session_revoke", "console", "ok", fmt.Sprintf("revoked admin session %s", sid))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	current, _ := adminSessionFromContext(r.Context())
	includeCurrent := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("include_current")), "true") ||
		strings.TrimSpace(r.URL.Query().Get("include_current")) == "1"

	keepSID := current.SID
	if includeCurrent {
		keepSID = ""
	}
	revokedCount, err := s.store.RevokeOtherAdminSessions(r.Context(), keepSID, time.Now().UTC())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if includeCurrent {
		s.setAdminCookie(w, r, "", -1)
		s.recordAudit(r, "admin", "admin_sessions_revoke_all", "console", "ok", fmt.Sprintf("revoked all %d active admin sessions", revokedCount))
	} else {
		s.recordAudit(r, "admin", "admin_sessions_revoke_others", "console", "ok", fmt.Sprintf("revoked %d other admin sessions", revokedCount))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked_count":   revokedCount,
		"include_current": includeCurrent,
	})
}

// --- Admin Overview & Telemetry ---

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	days := parseAnalyticsDays(r.URL.Query().Get("days"))

	stats, err := s.store.GetAdminOverview(r.Context(), now, s.cfg.MaxUserStorageBytes)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	stats.MaxUsers = s.cfg.MaxUsers
	stats.MaxTotalStorageBytes = s.cfg.MaxTotalStorageBytes

	analytics, err := s.store.GetAdminAnalytics(r.Context(), now, days, s.cfg.MaxUserStorageBytes)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	regMode := s.cfg.RegistrationMode
	if regMode == "" {
		regMode = config.RegistrationOpen
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"stats": stats,
		"runtime": map[string]any{
			"version":           s.cfg.Version,
			"env":               s.cfg.Env,
			"site_name":         s.cfg.SiteName,
			"go_version":        runtime.Version(),
			"uptime_sec":        int64(time.Since(s.startedAt).Seconds()),
			"mailer_mode":       s.cfg.MailerMode,
			"default_quota":     s.cfg.MaxUserStorageBytes,
			"registration_mode": regMode,
			"zero_knowledge":    true,
		},
		"security": map[string]any{
			"zero_knowledge_e2ee": true,
			"secure_delete":       true,
			"hsts_enabled":        s.cfg.Env == config.EnvProd,
			"https_request":       s.isHTTPSRequest(r),
			"trusted_proxies":     len(s.cfg.TrustedProxies),
			"cors_origins":        len(s.cfg.CORSOrigins),
			"janitor_enabled":     s.cfg.Env != config.EnvTest && s.cfg.JanitorInterval > 0,
			"janitor_interval_m":  int(s.cfg.JanitorInterval.Minutes()),
			"mailer_production":   s.cfg.MailerMode == "smtp" || s.cfg.MailerMode == "resend",
		},
		"analytics": analytics,
	})
}

func (s *Server) handleAdminAnalytics(w http.ResponseWriter, r *http.Request) {
	days := parseAnalyticsDays(r.URL.Query().Get("days"))
	analytics, err := s.store.GetAdminAnalytics(r.Context(), time.Now().UTC(), days, s.cfg.MaxUserStorageBytes)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, analytics)
}

// --- Admin Users, Status, Sessions, Vault Reset & Per-User Quota Management ---

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	filter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("filter")))
	if filter == "" {
		filter = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	}
	if filter == "all" {
		filter = ""
	}
	sortKey := parseUserSort(r.URL.Query().Get("sort"))
	page := parsePositiveInt(r.URL.Query().Get("page"), 1)
	limit := parsePositiveInt(r.URL.Query().Get("limit"), 20)
	if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit

	users, total, err := s.store.ListAdminUsers(r.Context(), q, filter, sortKey, limit, offset, time.Now().UTC(), s.cfg.MaxUserStorageBytes)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"users":         users,
		"total":         total,
		"page":          page,
		"limit":         limit,
		"has_more":      int64(offset+len(users)) < total,
		"sort":          sortKey,
		"default_quota": s.cfg.MaxUserStorageBytes,
	})
}

func (s *Server) handleAdminGetUser(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
		return
	}
	detail, err := s.store.GetAdminUserDetail(r.Context(), userID, time.Now().UTC(), s.cfg.MaxUserStorageBytes)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("user not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleAdminUpdateUserQuota(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
		return
	}
	var req struct {
		QuotaBytes optionalNullableInt64 `json:"quota_bytes"`
	}
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if !req.QuotaBytes.Set {
		s.writeError(w, r, domain.ErrInvalidRequest("quota_bytes field is required (integer or null)", nil))
		return
	}
	if req.QuotaBytes.Val != nil {
		if *req.QuotaBytes.Val < minCustomQuotaBytes || *req.QuotaBytes.Val > maxCustomQuotaBytes {
			s.writeError(w, r, domain.ErrInvalidRequest(
				fmt.Sprintf("quota_bytes must be between %d (64 KiB) and %d (1 GiB), or null to use server default", minCustomQuotaBytes, maxCustomQuotaBytes),
				nil,
			))
			return
		}
	}

	user, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("user not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}

	if err := s.store.SetUserQuotaOverride(r.Context(), userID, req.QuotaBytes.Val, time.Now().UTC()); err != nil {
		s.writeError(w, r, err)
		return
	}

	detailStr := "reset to server default"
	effective := s.cfg.MaxUserStorageBytes
	if req.QuotaBytes.Val != nil {
		effective = *req.QuotaBytes.Val
		detailStr = fmt.Sprintf("custom quota set to %d bytes", *req.QuotaBytes.Val)
	}
	s.recordAuditForUser(r, "admin", "admin_quota_update", maskEmailAddress(user.Email), userID, "ok", detailStr)

	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":               userID,
		"custom_quota_bytes":    req.QuotaBytes.Val,
		"effective_quota_bytes": effective,
	})
}

func (s *Server) applyUserSuspensionStatus(w http.ResponseWriter, r *http.Request, userID, status, reason string) {
	user, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("user not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}

	suspended := status == "suspended"
	disabledAt, err := s.store.SetUserSuspended(r.Context(), userID, suspended, time.Now().UTC())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("user not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}

	var disabledAtStr *string
	if disabledAt != nil {
		v := disabledAt.UTC().Format(auditTimeLayout)
		disabledAtStr = &v
	}

	if suspended {
		detail := appendAuditReason("account suspended and active sessions revoked", reason)
		s.recordAuditForUser(r, "admin", "admin_suspend_user", maskEmailAddress(user.Email), userID, "ok", detail)
	} else {
		detail := appendAuditReason("account re-enabled", reason)
		s.recordAuditForUser(r, "admin", "admin_unsuspend_user", maskEmailAddress(user.Email), userID, "ok", detail)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":     userID,
		"status":      status,
		"disabled_at": disabledAtStr,
	})
}

func (s *Server) handleAdminUpdateUserStatus(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
		return
	}
	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status != "active" && status != "suspended" {
		s.writeError(w, r, domain.ErrInvalidRequest(`status must be "active" or "suspended"`, nil))
		return
	}
	s.applyUserSuspensionStatus(w, r, userID, status, req.Reason)
}

func (s *Server) handleAdminSuspendUser(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeOptionalJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	s.applyUserSuspensionStatus(w, r, userID, "suspended", req.Reason)
}

func (s *Server) handleAdminUnsuspendUser(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeOptionalJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	s.applyUserSuspensionStatus(w, r, userID, "active", req.Reason)
}

func (s *Server) handleAdminRevokeUserSessions(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeOptionalJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	user, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("user not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}
	if err := s.store.RevokeAllUserSessions(r.Context(), userID, time.Now().UTC()); err != nil {
		s.writeError(w, r, err)
		return
	}
	s.recordAuditForUser(r, "admin", "admin_revoke_sessions", maskEmailAddress(user.Email), userID, "ok", appendAuditReason("all device sessions revoked", req.Reason))
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": userID,
		"revoked": true,
	})
}

func (s *Server) handleAdminRevokeSingleSession(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	sessionID := strings.TrimSpace(r.PathValue("sessionId"))
	if userID == "" || sessionID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id and session id are required", nil))
		return
	}
	user, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("user not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}
	if err := s.store.RevokeSessionForUser(r.Context(), userID, sessionID, time.Now().UTC()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("session not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}
	s.recordAuditForUser(r, "admin", "admin_revoke_session", maskEmailAddress(user.Email), userID, "ok", "single device session revoked")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminResetUserVault(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
		return
	}
	var req struct {
		ConfirmEmail string `json:"confirm_email"`
		Reason       string `json:"reason"`
	}
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}

	user, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("user not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}
	if !strings.EqualFold(strings.TrimSpace(req.ConfirmEmail), user.Email) {
		s.writeError(w, r, domain.ErrInvalidRequest("confirm_email does not match target user email", nil))
		return
	}

	meta, _, err := s.store.GetVaultMeta(r.Context(), user.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	now := time.Now().UTC()
	// Empty keepSessionID revokes ALL active sessions for the user.
	nextVV, err := s.store.ResetVault(r.Context(), user.ID, "", meta.VaultVersion, now)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	alertMsg := fmt.Sprintf(
		"Your FluentRead Cloud vault was reset by a server administrator at %s (next vault version: %d).\n\n"+
			"All encrypted cloud backups were deleted and all active sessions were revoked.\n"+
			"Sign in again to initialize a fresh vault.",
		now.Format(time.RFC3339), nextVV,
	)
	if s.cfg.Env == config.EnvTest {
		alertCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = s.auth.SendSecurityAlert(alertCtx, user.Email, "vault_reset", alertMsg)
		cancel()
	} else {
		go func(toEmail, msg string) {
			alertCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = s.auth.SendSecurityAlert(alertCtx, toEmail, "vault_reset", msg)
		}(user.Email, alertMsg)
	}

	detail := appendAuditReason(fmt.Sprintf("vault wiped and all sessions revoked (next_vv=%d)", nextVV), req.Reason)
	s.recordAuditForUser(r, "admin", "admin_reset_vault", maskEmailAddress(user.Email), user.ID, "ok", detail)
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":            user.ID,
		"reset":              true,
		"next_vault_version": nextVV,
	})
}

func (s *Server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeOptionalJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	user, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, r, domain.ErrNotFound("user not found"))
			return
		}
		s.writeError(w, r, err)
		return
	}
	if err := s.store.DeleteUserAccount(r.Context(), user.ID, user.Email); err != nil {
		s.writeError(w, r, err)
		return
	}
	s.recordAuditForUser(r, "admin", "admin_delete_user", maskEmailAddress(user.Email), user.ID, "ok", appendAuditReason("account and encrypted vault purged", req.Reason))
	w.WriteHeader(http.StatusNoContent)
}

// --- Admin Storage & Maintenance ---

func (s *Server) handleAdminStorage(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.GetAdminStorageStats(r.Context(), time.Now().UTC())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	stats.MaxTotalStorageBytes = s.cfg.MaxTotalStorageBytes
	writeJSON(w, http.StatusOK, stats)
}

func purgeTotalRows(stats store.PurgeStats) int64 {
	return stats.OTPChallengesDeleted +
		stats.SessionsDeleted +
		stats.RefreshTokensDeleted +
		stats.IdempotencyKeysDeleted +
		stats.GraceTokensScrubbed +
		stats.AuditLogsDeleted +
		stats.AdminRevokedDeleted
}

func (s *Server) handleAdminPreviewGC(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	stats, estBytes, err := s.store.PreviewPurgeExpired(r.Context(), now)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dry_run":                 true,
		"reclaimed":               stats,
		"total_rows":              purgeTotalRows(stats),
		"estimated_reclaim_bytes": estBytes,
		"checked_at":              now.Format(time.RFC3339),
	})
}

func (s *Server) handleAdminRunGC(w http.ResponseWriter, r *http.Request) {
	dryRun := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("dry_run")), "true") ||
		strings.TrimSpace(r.URL.Query().Get("dry_run")) == "1"
	if dryRun {
		s.handleAdminPreviewGC(w, r)
		return
	}

	now := time.Now().UTC()
	before := s.store.GetDBSizeStats(r.Context())
	stats, err := s.store.PurgeExpired(r.Context(), now)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	after := s.store.GetDBSizeStats(r.Context())
	totalPurged := purgeTotalRows(stats)
	s.recordAudit(r, "admin", "admin_gc_run", "sqlite", "ok", fmt.Sprintf("reclaimed %d expired rows", totalPurged))
	writeJSON(w, http.StatusOK, map[string]any{
		"dry_run":         false,
		"reclaimed":       stats,
		"total_rows":      totalPurged,
		"ran_at":          time.Now().UTC().Format(time.RFC3339),
		"db_sizes_before": before,
		"db_sizes_after":  after,
	})
}

func (s *Server) handleAdminCheckpointWAL(w http.ResponseWriter, r *http.Request) {
	before := s.store.GetDBSizeStats(r.Context())
	after, err := s.store.CheckpointWAL(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	now := time.Now().UTC()
	_ = s.store.SetSystemMeta(r.Context(), "last_checkpoint_at", now.Format(time.RFC3339), now)
	reclaimedWAL := before.WalBytes - after.WalBytes
	if reclaimedWAL < 0 {
		reclaimedWAL = 0
	}
	s.recordAudit(r, "admin", "admin_wal_checkpoint", "sqlite", "ok", fmt.Sprintf("main=%d wal=%d reclaimed_wal=%d", after.MainBytes, after.WalBytes, reclaimedWAL))
	writeJSON(w, http.StatusOK, map[string]any{
		"db_main_bytes":       after.MainBytes,
		"db_wal_bytes":        after.WalBytes,
		"db_shm_bytes":        after.ShmBytes,
		"db_file_bytes":       after.FileBytes,
		"db_freelist_bytes":   after.FreelistBytes,
		"before":              before,
		"after":               after,
		"reclaimed_wal_bytes": reclaimedWAL,
		"ran_at":              now.Format(time.RFC3339),
	})
}

func (s *Server) handleAdminBackupDB(w http.ResponseWriter, r *http.Request) {
	// Extend write deadline for large SQLite backup streams while keeping strict defaults elsewhere.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Minute))

	tmpFile, err := os.CreateTemp("", "fluentread-backup-*.db")
	if err != nil {
		s.writeError(w, r, fmt.Errorf("create backup temp path: %w", err))
		return
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	// SQLite VACUUM INTO requires the destination file to not exist.
	_ = os.Remove(tmpPath)
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if err := s.store.BackupToFile(r.Context(), tmpPath); err != nil {
		s.writeError(w, r, err)
		return
	}

	f, err := os.Open(tmpPath)
	if err != nil {
		s.writeError(w, r, fmt.Errorf("open backup snapshot: %w", err))
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		s.writeError(w, r, fmt.Errorf("stat backup snapshot: %w", err))
		return
	}

	now := time.Now().UTC()
	_ = s.store.SetSystemMeta(r.Context(), "last_backup_at", now.Format(time.RFC3339), now)
	s.recordAudit(r, "admin", "admin_backup_download", "sqlite", "ok", fmt.Sprintf("downloaded %d byte backup from ip=%s", info.Size(), s.clientIP(r)))

	filename := fmt.Sprintf("fluentread-cloud-backup-%s.db", now.Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

// --- Admin Audit Log, Export, Sanitized Runtime Config & Mailer Test ---

func parseAuditFilterFromRequest(r *http.Request) domain.AuditLogFilter {
	q := r.URL.Query()
	actorType := strings.TrimSpace(q.Get("actor_type"))
	if actorType == "" {
		actorType = strings.TrimSpace(q.Get("actor"))
	}
	return domain.AuditLogFilter{
		Query:     strings.TrimSpace(q.Get("q")),
		ActorType: strings.ToLower(actorType),
		Action:    strings.TrimSpace(q.Get("action")),
		Status:    strings.ToLower(strings.TrimSpace(q.Get("status"))),
		From:      strings.TrimSpace(q.Get("from")),
		To:        strings.TrimSpace(q.Get("to")),
	}
}

func (s *Server) handleAdminAuditLogs(w http.ResponseWriter, r *http.Request) {
	filter := parseAuditFilterFromRequest(r)
	page := parsePositiveInt(r.URL.Query().Get("page"), 1)
	limit := parsePositiveInt(r.URL.Query().Get("limit"), 25)
	if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit
	filter.Limit = limit
	filter.Offset = offset

	entries, total, summary, err := s.store.ListAuditLogs(r.Context(), filter)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries":  entries,
		"total":    total,
		"page":     page,
		"limit":    limit,
		"has_more": int64(offset+len(entries)) < total,
		"summary":  summary,
	})
}

func sanitizeCSVCell(v string) string {
	if v == "" {
		return ""
	}
	check := strings.TrimLeft(v, " ")
	if len(check) > 0 {
		switch check[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + v
		}
	}
	if v[0] == '\t' || v[0] == '\r' || v[0] == '\n' {
		return "'" + v
	}
	return v
}

func (s *Server) handleAdminAuditExport(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(2 * time.Minute))

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" {
		s.writeError(w, r, domain.ErrInvalidRequest(`format must be "csv" or "json"`, nil))
		return
	}

	limit := parsePositiveInt(r.URL.Query().Get("limit"), 5000)
	if limit > 10000 {
		limit = 10000
	}

	filter := parseAuditFilterFromRequest(r)
	filter.Limit = limit
	filter.Offset = 0

	entries, _, _, err := s.store.ListAuditLogs(r.Context(), filter)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	now := time.Now().UTC()
	var filterParts []string
	if filter.Query != "" {
		filterParts = append(filterParts, "q="+sanitizeOperatorReason(filter.Query))
	}
	if filter.ActorType != "" {
		filterParts = append(filterParts, "actor="+filter.ActorType)
	}
	if filter.Action != "" {
		filterParts = append(filterParts, "action="+filter.Action)
	}
	if filter.Status != "" {
		filterParts = append(filterParts, "status="+filter.Status)
	}
	if filter.From != "" {
		filterParts = append(filterParts, "from="+filter.From)
	}
	if filter.To != "" {
		filterParts = append(filterParts, "to="+filter.To)
	}
	filterDesc := "none"
	if len(filterParts) > 0 {
		filterDesc = strings.Join(filterParts, ",")
	}
	s.recordAudit(r, "admin", "admin_audit_export", "audit_logs", "ok", fmt.Sprintf("format=%s rows=%d filters=%s ip=%s", format, len(entries), filterDesc, s.clientIP(r)))

	ts := now.Format("20060102-150405")
	if format == "json" {
		filename := fmt.Sprintf("fluentread-audit-%s.json", ts)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"exported_at": now.Format(time.RFC3339),
			"count":       len(entries),
			"filters": map[string]string{
				"q":          filter.Query,
				"actor_type": filter.ActorType,
				"action":     filter.Action,
				"status":     filter.Status,
				"from":       filter.From,
				"to":         filter.To,
			},
			"entries": entries,
		})
		return
	}

	filename := fmt.Sprintf("fluentread-audit-%s.csv", ts)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"id", "created_at", "actor", "action", "target", "status", "detail"})
	for _, e := range entries {
		_ = cw.Write([]string{
			strconv.FormatInt(e.ID, 10),
			sanitizeCSVCell(e.CreatedAt),
			sanitizeCSVCell(e.Actor),
			sanitizeCSVCell(e.Action),
			sanitizeCSVCell(e.Target),
			sanitizeCSVCell(e.Status),
			sanitizeCSVCell(e.Detail),
		})
	}
	cw.Flush()
}

func (s *Server) buildSecurityChecklist(r *http.Request) []domain.SecurityCheckItem {
	checks := make([]domain.SecurityCheckItem, 0, 10)

	// 1. Environment mode
	if s.cfg.Env == config.EnvProd {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "prod_mode", Category: "runtime", Status: "pass",
			Detail: "Running in hardened production mode (APP_ENV=prod)", Value: s.cfg.Env,
		})
	} else {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "prod_mode", Category: "runtime", Status: "warn",
			Detail: "Not running in prod mode; HSTS and strict prod checks are relaxed", Value: s.cfg.Env,
		})
	}

	// 2. Cryptographic secrets
	isDevSecret := s.cfg.JWTSecret == config.DefaultDevJWTSecret || s.cfg.OTPPepper == config.DefaultDevOTPPepper
	shortSecret := len(s.cfg.JWTSecret) < 32 || len(s.cfg.OTPPepper) < 32
	if isDevSecret || shortSecret {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "secrets_hardened", Category: "secrets", Status: "fail",
			Detail: "JWT_SECRET or OTP_PEPPER uses dev default or is shorter than 32 bytes", Value: "weak",
		})
	} else {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "secrets_hardened", Category: "secrets", Status: "pass",
			Detail: "JWT_SECRET and OTP_PEPPER are custom secrets (>=32 bytes)", Value: "strong",
		})
	}

	// 3. Admin token
	if !s.adminEnabled() {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "admin_token", Category: "secrets", Status: "pass",
			Detail: "Admin console disabled (ADMIN_TOKEN unset)", Value: "disabled",
		})
	} else if len(s.cfg.AdminToken) < 24 {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "admin_token", Category: "secrets", Status: "warn",
			Detail: "ADMIN_TOKEN should be at least 24 characters", Value: "short",
		})
	} else {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "admin_token", Category: "secrets", Status: "pass",
			Detail: "Strong ADMIN_TOKEN configured (>=24 characters)", Value: "configured",
		})
	}

	// 4. HTTPS & Public URL
	publicURL := strings.TrimSpace(s.cfg.PublicURL)
	hasHTTPSPublic := strings.HasPrefix(strings.ToLower(publicURL), "https://")
	if hasHTTPSPublic && s.isHTTPSRequest(r) {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "https_public_url", Category: "network", Status: "pass",
			Detail: "HTTPS active and PUBLIC_URL uses https://", Value: publicURL,
		})
	} else if publicURL != "" && !hasHTTPSPublic {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "https_public_url", Category: "network", Status: "warn",
			Detail: "PUBLIC_URL uses plain HTTP; use https:// in production", Value: publicURL,
		})
	} else if hasHTTPSPublic || s.isHTTPSRequest(r) {
		val := publicURL
		if val == "" {
			val = "https"
		}
		checks = append(checks, domain.SecurityCheckItem{
			ID: "https_public_url", Category: "network", Status: "warn",
			Detail: "Set PUBLIC_URL=https://... and serve behind TLS termination", Value: val,
		})
	} else {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "https_public_url", Category: "network", Status: "warn",
			Detail: "PUBLIC_URL is unset and current request is plain HTTP", Value: "http",
		})
	}

	// 5. CORS origins pinned
	hasWildcardCORS := false
	for _, o := range s.cfg.CORSOrigins {
		if strings.Contains(o, "*") {
			hasWildcardCORS = true
			break
		}
	}
	if len(s.cfg.CORSOrigins) == 0 {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "cors_pinned", Category: "network", Status: "warn",
			Detail: "No CORS_ORIGINS configured; browser extensions will be blocked cross-origin", Value: "0 origins",
		})
	} else if hasWildcardCORS {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "cors_pinned", Category: "network", Status: "warn",
			Detail: "CORS_ORIGINS contains wildcard entries (allowed in dev only)", Value: fmt.Sprintf("%d origins (wildcard)", len(s.cfg.CORSOrigins)),
		})
	} else {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "cors_pinned", Category: "network", Status: "pass",
			Detail: "Exact CORS_ORIGINS pinned without wildcards", Value: fmt.Sprintf("%d pinned", len(s.cfg.CORSOrigins)),
		})
	}

	// 6. Mailer production readiness
	switch s.cfg.MailerMode {
	case "smtp":
		if s.cfg.SMTPHost != "" && s.cfg.SMTPPort > 0 {
			checks = append(checks, domain.SecurityCheckItem{
				ID: "mailer_production", Category: "mailer", Status: "pass",
				Detail: "SMTP mailer configured with TLS enforcement", Value: fmt.Sprintf("smtp (%s:%d)", s.cfg.SMTPHost, s.cfg.SMTPPort),
			})
		} else {
			checks = append(checks, domain.SecurityCheckItem{
				ID: "mailer_production", Category: "mailer", Status: "fail",
				Detail: "SMTP_HOST or SMTP_PORT missing", Value: "smtp (incomplete)",
			})
		}
	case "resend":
		if s.cfg.MailerAPIKey != "" {
			checks = append(checks, domain.SecurityCheckItem{
				ID: "mailer_production", Category: "mailer", Status: "pass",
				Detail: "Resend API mailer configured", Value: "resend",
			})
		} else {
			checks = append(checks, domain.SecurityCheckItem{
				ID: "mailer_production", Category: "mailer", Status: "fail",
				Detail: "MAILER_API_KEY is missing for resend mode", Value: "resend (no key)",
			})
		}
	default:
		checks = append(checks, domain.SecurityCheckItem{
			ID: "mailer_production", Category: "mailer", Status: "warn",
			Detail: "Non-production mailer mode active; real OTP emails will not be delivered", Value: s.cfg.MailerMode,
		})
	}

	// 7. Trusted proxies
	if len(s.cfg.TrustedProxies) > 0 {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "trusted_proxies", Category: "network", Status: "pass",
			Detail: "TRUSTED_PROXIES allowlist configured for X-Forwarded-For extraction", Value: fmt.Sprintf("%d CIDRs", len(s.cfg.TrustedProxies)),
		})
	} else {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "trusted_proxies", Category: "network", Status: "warn",
			Detail: "TRUSTED_PROXIES empty; configure proxy CIDR if behind Caddy/Nginx/Traefik", Value: "none",
		})
	}

	// 8. SQLite persistence & hardening
	if config.IsInMemorySQLiteDSN(s.cfg.DBDSN) {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "sqlite_hardened", Category: "storage", Status: "warn",
			Detail: "In-memory SQLite active; data will not persist across restarts", Value: "in-memory",
		})
	} else {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "sqlite_hardened", Category: "storage", Status: "pass",
			Detail: "File-backed SQLite with WAL, secure_delete=ON, and 0600 permissions", Value: "WAL + 0600",
		})
	}

	// 9. Background janitor
	if s.cfg.Env != config.EnvTest && s.cfg.JanitorInterval > 0 {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "janitor_active", Category: "storage", Status: "pass",
			Detail: "Background GC janitor automatically purges expired metadata", Value: fmt.Sprintf("every %dm", int(s.cfg.JanitorInterval.Minutes())),
		})
	} else {
		checks = append(checks, domain.SecurityCheckItem{
			ID: "janitor_active", Category: "storage", Status: "warn",
			Detail: "Background GC janitor disabled", Value: "off",
		})
	}

	// 10. Registration policy
	regMode := s.cfg.RegistrationMode
	if regMode == "" {
		regMode = config.RegistrationOpen
	}
	regStatus := "pass"
	regDetail := "Registration policy explicitly restricted"
	if regMode == config.RegistrationOpen && s.cfg.MaxUsers == 0 && s.cfg.MaxTotalStorageBytes == 0 {
		regStatus = "warn"
		regDetail = "Open registration with unlimited users/storage; consider setting MAX_USERS or MAX_TOTAL_STORAGE_BYTES"
	} else if regMode == config.RegistrationOpen {
		regDetail = "Open registration protected by global capacity caps"
	}
	checks = append(checks, domain.SecurityCheckItem{
		ID: "registration_policy", Category: "access", Status: regStatus,
		Detail: regDetail, Value: regMode,
	})

	return checks
}

func (s *Server) handleAdminConfig(w http.ResponseWriter, r *http.Request) {
	corsList := s.cfg.CORSOrigins
	if corsList == nil {
		corsList = []string{}
	}
	proxyList := s.cfg.TrustedProxies
	if proxyList == nil {
		proxyList = []string{}
	}
	domainList := s.cfg.AllowedEmailDomains
	if domainList == nil {
		domainList = []string{}
	}
	regMode := s.cfg.RegistrationMode
	if regMode == "" {
		regMode = config.RegistrationOpen
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runtime": map[string]any{
			"env":                   s.cfg.Env,
			"version":               s.cfg.Version,
			"site_name":             s.cfg.SiteName,
			"public_url":            s.cfg.PublicURL,
			"docs_url":              s.cfg.DocsURL,
			"homepage_url":          s.cfg.HomepageURL,
			"http_addr":             s.cfg.HTTPAddr,
			"db_dsn_kind":           dbDSNKind(s.cfg.DBDSN),
			"janitor_interval_m":    int(s.cfg.JanitorInterval.Minutes()),
			"registration_mode":     regMode,
			"show_admin_link":       s.cfg.PortalShowAdminLink,
			"allowed_emails_count":  len(s.cfg.AllowedEmails),
			"allowed_email_domains": domainList,
		},
		"quotas": map[string]any{
			"max_users":               s.cfg.MaxUsers,
			"max_total_storage_bytes": s.cfg.MaxTotalStorageBytes,
			"max_user_storage_bytes":  s.cfg.MaxUserStorageBytes,
			"max_payload_bytes":       s.cfg.MaxPayloadBytes,
			"max_snapshots_per_slot":  s.cfg.MaxSnapshotsPerSlot,
			"max_slots_per_user":      s.cfg.MaxSlotsPerUser,
			"max_sessions_per_user":   s.cfg.MaxSessionsPerUser,
		},
		"rate_limits": map[string]any{
			"auth_ip_rpm":          s.cfg.RateLimitAuthIPRPM,
			"sync_user_rpm":        s.cfg.RateLimitSyncUserRPM,
			"otp_verify_email_rpm": s.cfg.RateLimitOTPVerifyEmailRPM,
			"otp_email_cooldown_s": int(s.cfg.OTPEmailCooldown.Seconds()),
			"otp_email_max_hour":   s.cfg.OTPEmailMaxPerHour,
			"global_otp_max_hour":  s.cfg.GlobalOTPMaxPerHour,
		},
		"network": map[string]any{
			"cors_origins":    corsList,
			"trusted_proxies": proxyList,
		},
		"mailer": map[string]any{
			"mode":                  s.cfg.MailerMode,
			"from":                  s.cfg.MailerFrom,
			"smtp_host":             s.cfg.SMTPHost,
			"smtp_port":             s.cfg.SMTPPort,
			"smtp_user_configured":  s.cfg.SMTPUser != "",
			"smtp_pass_configured":  s.cfg.SMTPPass != "",
			"resend_key_configured": s.cfg.MailerAPIKey != "",
		},
		"secrets": map[string]any{
			"jwt_secret_configured":  s.cfg.JWTSecret != "",
			"jwt_secret_is_dev":      s.cfg.JWTSecret == config.DefaultDevJWTSecret,
			"otp_pepper_configured":  s.cfg.OTPPepper != "",
			"otp_pepper_is_dev":      s.cfg.OTPPepper == config.DefaultDevOTPPepper,
			"admin_token_configured": s.adminEnabled(),
		},
		"checklist": s.buildSecurityChecklist(r),
	})
}

func (s *Server) buildMailerDiagnostics() map[string]any {
	tlsMode := "none"
	authConfigured := false
	switch s.cfg.MailerMode {
	case "smtp":
		if s.cfg.SMTPPort == 465 {
			tlsMode = "implicit_tls"
		} else {
			tlsMode = "starttls"
		}
		authConfigured = s.cfg.SMTPUser != "" && s.cfg.SMTPPass != ""
	case "resend":
		tlsMode = "https"
		authConfigured = s.cfg.MailerAPIKey != ""
	}
	return map[string]any{
		"mode":            s.cfg.MailerMode,
		"from":            s.cfg.MailerFrom,
		"smtp_host":       s.cfg.SMTPHost,
		"smtp_port":       s.cfg.SMTPPort,
		"tls_mode":        tlsMode,
		"auth_configured": authConfigured,
	}
}

func (s *Server) handleAdminMailerTest(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if ok, retryAfter := s.adminMailerLimiter.Allow(ip); !ok {
		sec := int(retryAfter.Seconds())
		if sec < 1 {
			sec = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(sec))
		s.writeError(w, r, domain.ErrRateLimited(sec))
		return
	}

	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	normalized, err := service.NormalizeEmail(req.Email)
	if err != nil {
		s.writeError(w, r, domain.ErrInvalidEmail("invalid recipient email address"))
		return
	}

	now := time.Now().UTC()
	msg := fmt.Sprintf(
		"This is a test email from your %s instance (%s mode) sent at %s.\n\n"+
			"Your email delivery pipeline is working properly for passwordless OTP sign-in and security alerts.",
		s.cfg.SiteName, s.cfg.MailerMode, now.Format(time.RFC3339),
	)
	diag := s.buildMailerDiagnostics()
	start := time.Now()
	if err := s.auth.SendSecurityAlert(r.Context(), normalized, "mailer_test", msg); err != nil {
		latencyMs := time.Since(start).Milliseconds()
		safeReason := mailer.SanitizeError(err)
		s.recordAudit(r, "admin", "mailer_test", maskEmailAddress(normalized), "failed", fmt.Sprintf("%s (%dms)", safeReason, latencyMs))
		s.writeError(w, r, domain.NewAPIError(http.StatusBadGateway, "MAILER_DELIVERY_FAILED", "failed to deliver test email: "+safeReason, map[string]any{
			"latency_ms":  latencyMs,
			"tested_at":   time.Now().UTC().Format(time.RFC3339),
			"diagnostics": diag,
		}))
		return
	}
	latencyMs := time.Since(start).Milliseconds()

	s.recordAudit(r, "admin", "mailer_test", maskEmailAddress(normalized), "ok", fmt.Sprintf("mode=%s latency=%dms", s.cfg.MailerMode, latencyMs))
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":        true,
		"mailer_mode": s.cfg.MailerMode,
		"to":          normalized,
		"latency_ms":  latencyMs,
		"tested_at":   time.Now().UTC().Format(time.RFC3339),
		"diagnostics": diag,
	})
}

func dbDSNKind(dsn string) string {
	if config.IsInMemorySQLiteDSN(dsn) {
		return "sqlite (in-memory)"
	}
	return "sqlite (file-backed, mode 0600, WAL + secure_delete)"
}

func parsePositiveInt(raw string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

func parseAnalyticsDays(raw string) int {
	switch strings.TrimSpace(raw) {
	case "7":
		return 7
	case "30":
		return 30
	default:
		return 14
	}
}

func parseUserSort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "storage_asc":
		return "storage_asc"
	case "last_active_desc":
		return "last_active_desc"
	case "created_desc":
		return "created_desc"
	case "snapshots_desc":
		return "snapshots_desc"
	default:
		return "storage_desc"
	}
}
