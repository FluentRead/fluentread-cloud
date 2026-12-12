package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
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
		if _, ok := s.parseAdminCookie(r); !ok {
			s.writeError(w, r, domain.ErrUnauthorized("admin authentication required"))
			return
		}
		next(w, r)
	}
}

func (s *Server) recordAudit(r *http.Request, actor, action, target, status, detail string) {
	_ = s.store.RecordAuditLog(r.Context(), domain.AuditLogEntry{
		CreatedAt: time.Now().UTC().Format(auditTimeLayout),
		Actor:     actor,
		Action:    action,
		Target:    target,
		Status:    status,
		Detail:    detail,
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
	writeJSON(w, http.StatusOK, map[string]any{
		"status":            "ok",
		"site_name":         s.cfg.SiteName,
		"version":           s.cfg.Version,
		"env":               s.cfg.Env,
		"public_url":        s.cfg.PublicURL,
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
	ip := s.clientIP(r)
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
		s.recordAudit(r, "admin", "admin_login", "console", "failed", "invalid admin token")
		s.writeError(w, r, domain.ErrUnauthorized("invalid admin token"))
		return
	}

	now := time.Now().UTC()
	cookieVal, payload, err := s.issueAdminCookieValue(now)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	maxAge := int(payload.Exp - now.Unix())
	s.setAdminCookie(w, r, cookieVal, maxAge)
	s.recordAudit(r, "admin", "admin_login", "console", "ok", "admin session established")

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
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

// --- Admin Overview & Telemetry ---

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	stats, err := s.store.GetAdminOverview(r.Context(), now, s.cfg.MaxUserStorageBytes)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	stats.MaxUsers = s.cfg.MaxUsers
	stats.MaxTotalStorageBytes = s.cfg.MaxTotalStorageBytes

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
	})
}

// --- Admin Users, Status, Sessions, Vault Reset & Per-User Quota Management ---

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	filter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("filter")))
	page := parsePositiveInt(r.URL.Query().Get("page"), 1)
	limit := parsePositiveInt(r.URL.Query().Get("limit"), 20)
	if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit

	users, total, err := s.store.ListAdminUsers(r.Context(), q, filter, limit, offset, time.Now().UTC(), s.cfg.MaxUserStorageBytes)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"users":         users,
		"total":         total,
		"page":          page,
		"limit":         limit,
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
	s.recordAudit(r, "admin", "admin_quota_update", maskEmailAddress(user.Email), "ok", detailStr)

	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":               userID,
		"custom_quota_bytes":    req.QuotaBytes.Val,
		"effective_quota_bytes": effective,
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
		s.recordAudit(r, "admin", "admin_suspend_user", maskEmailAddress(user.Email), "ok", "account suspended and active sessions revoked")
	} else {
		s.recordAudit(r, "admin", "admin_unsuspend_user", maskEmailAddress(user.Email), "ok", "account re-enabled")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":     userID,
		"status":      status,
		"disabled_at": disabledAtStr,
	})
}

func (s *Server) handleAdminRevokeUserSessions(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("user id is required", nil))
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
	s.recordAudit(r, "admin", "admin_revoke_sessions", maskEmailAddress(user.Email), "ok", "all device sessions revoked")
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
	s.recordAudit(r, "admin", "admin_revoke_session", maskEmailAddress(user.Email), "ok", "single device session revoked")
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

	s.recordAudit(r, "admin", "admin_reset_vault", maskEmailAddress(user.Email), "ok", fmt.Sprintf("vault wiped and all sessions revoked (next_vv=%d)", nextVV))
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
	s.recordAudit(r, "admin", "admin_delete_user", maskEmailAddress(user.Email), "ok", "account and encrypted vault purged")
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

func (s *Server) handleAdminRunGC(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.PurgeExpired(r.Context(), time.Now().UTC())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	totalPurged := stats.OTPChallengesDeleted + stats.SessionsDeleted + stats.RefreshTokensDeleted + stats.IdempotencyKeysDeleted + stats.GraceTokensScrubbed + stats.AuditLogsDeleted + stats.AdminRevokedDeleted
	s.recordAudit(r, "admin", "admin_gc_run", "sqlite", "ok", fmt.Sprintf("reclaimed %d expired rows", totalPurged))
	writeJSON(w, http.StatusOK, map[string]any{
		"reclaimed": stats,
		"ran_at":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAdminCheckpointWAL(w http.ResponseWriter, r *http.Request) {
	sizes, err := s.store.CheckpointWAL(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.recordAudit(r, "admin", "admin_wal_checkpoint", "sqlite", "ok", fmt.Sprintf("main=%d wal=%d", sizes.MainBytes, sizes.WalBytes))
	writeJSON(w, http.StatusOK, map[string]any{
		"db_main_bytes":     sizes.MainBytes,
		"db_wal_bytes":      sizes.WalBytes,
		"db_shm_bytes":      sizes.ShmBytes,
		"db_file_bytes":     sizes.FileBytes,
		"db_freelist_bytes": sizes.FreelistBytes,
		"ran_at":            time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAdminBackupDB(w http.ResponseWriter, r *http.Request) {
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

	s.recordAudit(r, "admin", "admin_db_backup", "sqlite", "ok", fmt.Sprintf("downloaded %d byte backup", info.Size()))

	filename := fmt.Sprintf("fluentread-cloud-backup-%s.db", time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

// --- Admin Audit Log, Sanitized Runtime Config & Mailer Test ---

func (s *Server) handleAdminAuditLogs(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	page := parsePositiveInt(r.URL.Query().Get("page"), 1)
	limit := parsePositiveInt(r.URL.Query().Get("limit"), 25)
	if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit

	entries, total, err := s.store.ListAuditLogs(r.Context(), action, status, limit, offset)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"total":   total,
		"page":    page,
		"limit":   limit,
	})
}

func (s *Server) handleAdminConfig(w http.ResponseWriter, _ *http.Request) {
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
	})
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

	msg := fmt.Sprintf(
		"This is a test email from your %s instance (%s mode) sent at %s.\n\n"+
			"Your email delivery pipeline is working properly for passwordless OTP sign-in and security alerts.",
		s.cfg.SiteName, s.cfg.MailerMode, time.Now().UTC().Format(time.RFC3339),
	)
	if err := s.auth.SendSecurityAlert(r.Context(), normalized, "mailer_test", msg); err != nil {
		safeReason := mailer.SanitizeError(err)
		s.recordAudit(r, "admin", "mailer_test", maskEmailAddress(normalized), "failed", safeReason)
		s.writeError(w, r, domain.NewAPIError(http.StatusBadGateway, "MAILER_DELIVERY_FAILED", "failed to deliver test email: "+safeReason, nil))
		return
	}

	s.recordAudit(r, "admin", "mailer_test", maskEmailAddress(normalized), "ok", "mode="+s.cfg.MailerMode)
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":        true,
		"mailer_mode": s.cfg.MailerMode,
		"to":          normalized,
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
