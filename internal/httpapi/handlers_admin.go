package httpapi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/store"
)

const (
	adminSessionCookieName = "fr_admin_session"
	adminCSRFHeaderName    = "X-Requested-With"
	adminCSRFHeaderValue   = "FluentRead-Admin"
	minCustomQuotaBytes    = 64 * 1024          // 64 KiB
	maxCustomQuotaBytes    = 1024 * 1024 * 1024 // 1 GiB
)

type adminSessionPayload struct {
	SID string `json:"sid"`
	Exp int64  `json:"exp"`
	Iat int64  `json:"iat"`
}

type adminRevocationStore struct {
	mu      sync.Mutex
	revoked map[string]time.Time
}

func newAdminRevocationStore() *adminRevocationStore {
	return &adminRevocationStore{revoked: make(map[string]time.Time)}
}

func (r *adminRevocationStore) Revoke(sid string, exp time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	for k, v := range r.revoked {
		if now.After(v) {
			delete(r.revoked, k)
		}
	}
	r.revoked[sid] = exp
}

func (r *adminRevocationStore) IsRevoked(sid string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	exp, ok := r.revoked[sid]
	if !ok {
		return false
	}
	if time.Now().UTC().After(exp) {
		delete(r.revoked, sid)
		return false
	}
	return true
}

func (s *Server) adminEnabled() bool {
	return strings.TrimSpace(s.cfg.AdminToken) != ""
}

func (s *Server) adminSigningKey() []byte {
	sum := sha256.Sum256([]byte(s.cfg.JWTSecret + "|admin-session-v1|" + s.cfg.AdminToken))
	return sum[:]
}

func (s *Server) verifyAdminToken(candidate string) bool {
	if !s.adminEnabled() {
		return false
	}
	a := sha256.Sum256([]byte(strings.TrimSpace(candidate)))
	b := sha256.Sum256([]byte(strings.TrimSpace(s.cfg.AdminToken)))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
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
	mac := hmac.New(sha256.New, s.adminSigningKey())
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
	mac := hmac.New(sha256.New, s.adminSigningKey())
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
	if time.Now().UTC().Unix() >= p.Exp {
		return adminSessionPayload{}, false
	}
	if s.adminRevoked != nil && s.adminRevoked.IsRevoked(p.SID) {
		return adminSessionPayload{}, false
	}
	return p, true
}

func (s *Server) setAdminCookie(w http.ResponseWriter, value string, maxAgeSec int) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cfg.Env == config.EnvProd,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAgeSec,
	})
}

func (s *Server) checkAdminCSRF(r *http.Request) error {
	if r.Header.Get(adminCSRFHeaderName) != adminCSRFHeaderValue {
		return domain.ErrForbidden("missing required X-Requested-With header")
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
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
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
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
	local := parts[0]
	if len(local) <= 2 {
		return local[:1] + "***@" + parts[1]
	}
	return local[:2] + "***@" + parts[1]
}

// --- Public Instance Info (Safe Non-Sensitive Portal Metadata) ---

func (s *Server) handlePublicInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"site_name":      s.cfg.SiteName,
		"version":        s.cfg.Version,
		"env":            s.cfg.Env,
		"public_url":     s.cfg.PublicURL,
		"admin_enabled":  s.adminEnabled(),
		"zero_knowledge": true,
		"mailer_mode":    s.cfg.MailerMode,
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
	if ok, retryAfter := s.adminLoginLimiter.Allow(ip); !ok {
		sec := int(retryAfter.Seconds())
		if sec < 1 {
			sec = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(sec))
		s.recordAudit(r, "admin", "admin_login", "console", "rate_limited", "brute-force rate limit triggered")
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
	s.setAdminCookie(w, cookieVal, maxAge)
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
	if p, ok := s.parseAdminCookie(r); ok && s.adminRevoked != nil {
		s.adminRevoked.Revoke(p.SID, time.Unix(p.Exp, 0).UTC())
		s.recordAudit(r, "admin", "admin_logout", "console", "ok", "admin session revoked")
	}
	s.setAdminCookie(w, "", -1)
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
	writeJSON(w, http.StatusOK, map[string]any{
		"stats": stats,
		"runtime": map[string]any{
			"version":        s.cfg.Version,
			"env":            s.cfg.Env,
			"site_name":      s.cfg.SiteName,
			"go_version":     runtime.Version(),
			"uptime_sec":     int64(time.Since(s.startedAt).Seconds()),
			"mailer_mode":    s.cfg.MailerMode,
			"default_quota":  s.cfg.MaxUserStorageBytes,
			"zero_knowledge": true,
		},
		"security": map[string]any{
			"zero_knowledge_e2ee": true,
			"secure_delete":       true,
			"hsts_enabled":        s.cfg.Env == config.EnvProd,
			"trusted_proxies":     len(s.cfg.TrustedProxies),
			"cors_origins":        len(s.cfg.CORSOrigins),
			"janitor_enabled":     s.cfg.Env != config.EnvTest && s.cfg.JanitorInterval > 0,
			"janitor_interval_m":  int(s.cfg.JanitorInterval.Minutes()),
			"mailer_production":   s.cfg.MailerMode == "smtp" || s.cfg.MailerMode == "resend",
		},
	})
}

// --- Admin Users & Per-User Quota Management ---

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page := parsePositiveInt(r.URL.Query().Get("page"), 1)
	limit := parsePositiveInt(r.URL.Query().Get("limit"), 20)
	if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit

	users, total, err := s.store.ListAdminUsers(r.Context(), q, limit, offset, time.Now().UTC(), s.cfg.MaxUserStorageBytes)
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
		QuotaBytes *int64 `json:"quota_bytes"`
	}
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if req.QuotaBytes != nil {
		if *req.QuotaBytes < minCustomQuotaBytes || *req.QuotaBytes > maxCustomQuotaBytes {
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

	if err := s.store.SetUserQuotaOverride(r.Context(), userID, req.QuotaBytes, time.Now().UTC()); err != nil {
		s.writeError(w, r, err)
		return
	}

	detailStr := "reset to server default"
	effective := s.cfg.MaxUserStorageBytes
	if req.QuotaBytes != nil {
		effective = *req.QuotaBytes
		detailStr = fmt.Sprintf("custom quota set to %d bytes", *req.QuotaBytes)
	}
	s.recordAudit(r, "admin", "admin_quota_update", maskEmailAddress(user.Email), "ok", detailStr)

	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":               userID,
		"custom_quota_bytes":    req.QuotaBytes,
		"effective_quota_bytes": effective,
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
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleAdminRunGC(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.PurgeExpired(r.Context(), time.Now().UTC())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	totalPurged := stats.OTPChallengesDeleted + stats.SessionsDeleted + stats.RefreshTokensDeleted + stats.IdempotencyKeysDeleted + stats.GraceTokensScrubbed + stats.AuditLogsDeleted
	s.recordAudit(r, "admin", "admin_gc_run", "sqlite", "ok", fmt.Sprintf("reclaimed %d expired rows", totalPurged))
	writeJSON(w, http.StatusOK, map[string]any{
		"reclaimed": stats,
		"ran_at":    time.Now().UTC().Format(time.RFC3339),
	})
}

// --- Admin Audit Log, Sanitized Runtime Config & Mailer Test ---

func (s *Server) handleAdminAuditLogs(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	page := parsePositiveInt(r.URL.Query().Get("page"), 1)
	limit := parsePositiveInt(r.URL.Query().Get("limit"), 25)
	if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit

	entries, total, err := s.store.ListAuditLogs(r.Context(), action, limit, offset)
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

func (s *Server) handleAdminConfig(w http.ResponseWriter, r *http.Request) {
	corsList := s.cfg.CORSOrigins
	if corsList == nil {
		corsList = []string{}
	}
	proxyList := s.cfg.TrustedProxies
	if proxyList == nil {
		proxyList = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runtime": map[string]any{
			"env":                s.cfg.Env,
			"version":            s.cfg.Version,
			"site_name":          s.cfg.SiteName,
			"public_url":         s.cfg.PublicURL,
			"http_addr":          s.cfg.HTTPAddr,
			"db_dsn_kind":        dbDSNKind(s.cfg.DBDSN),
			"janitor_interval_m": int(s.cfg.JanitorInterval.Minutes()),
		},
		"quotas": map[string]any{
			"max_user_storage_bytes": s.cfg.MaxUserStorageBytes,
			"max_payload_bytes":      s.cfg.MaxPayloadBytes,
			"max_snapshots_per_slot": s.cfg.MaxSnapshotsPerSlot,
			"max_slots_per_user":     s.cfg.MaxSlotsPerUser,
			"max_sessions_per_user":  s.cfg.MaxSessionsPerUser,
		},
		"rate_limits": map[string]any{
			"auth_ip_rpm":          s.cfg.RateLimitAuthIPRPM,
			"sync_user_rpm":        s.cfg.RateLimitSyncUserRPM,
			"otp_verify_email_rpm": s.cfg.RateLimitOTPVerifyEmailRPM,
			"otp_email_cooldown_s": int(s.cfg.OTPEmailCooldown.Seconds()),
			"otp_email_max_hour":   s.cfg.OTPEmailMaxPerHour,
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
	trimmed := strings.ToLower(strings.TrimSpace(req.Email))
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed || !strings.Contains(trimmed, "@") {
		s.writeError(w, r, domain.ErrInvalidEmail("invalid recipient email address"))
		return
	}

	msg := fmt.Sprintf(
		"This is a test email from your %s instance (%s mode) sent at %s.\n\n"+
			"Your email delivery pipeline is working properly for passwordless OTP sign-in and security alerts.",
		s.cfg.SiteName, s.cfg.MailerMode, time.Now().UTC().Format(time.RFC3339),
	)
	if err := s.auth.SendSecurityAlert(r.Context(), trimmed, "mailer_test", msg); err != nil {
		s.recordAudit(r, "admin", "mailer_test", maskEmailAddress(trimmed), "failed", err.Error())
		s.writeError(w, r, domain.NewAPIError(http.StatusBadGateway, "MAILER_DELIVERY_FAILED", "failed to deliver test email: "+err.Error(), nil))
		return
	}

	s.recordAudit(r, "admin", "mailer_test", maskEmailAddress(trimmed), "ok", "mode="+s.cfg.MailerMode)
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":        true,
		"mailer_mode": s.cfg.MailerMode,
		"to":          trimmed,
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
