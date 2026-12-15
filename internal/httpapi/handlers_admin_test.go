package httpapi_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/httpapi"
	"fluentread-cloud/internal/mailer"
	"fluentread-cloud/internal/service"
	"fluentread-cloud/internal/store/sqlite"
)

func setupAdminTestServer(t *testing.T, adminToken string) (http.Handler, *mailer.StubMailer, func()) {
	t.Helper()
	ctx := context.Background()
	cfg := config.DefaultForEnv(config.EnvTest)
	cfg.AdminToken = adminToken
	cfg.SiteName = "My FluentRead Cloud"
	cfg.PublicURL = "https://cloud.example.com"

	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	m := mailer.NewStubMailer()
	authSvc := service.NewAuthService(cfg, st, m)
	vaultSvc := service.NewVaultService(cfg, st, authSvc)
	srv := httpapi.NewServer(cfg, st, authSvc, vaultSvc, nil)
	return srv.Handler(), m, func() {
		_ = st.Close()
	}
}

func doJSONReq(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string, cookies []*http.Cookie) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, "http://cloud.local"+path, &buf)
	req.RemoteAddr = "127.0.0.1:42424"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Result()
}

func TestAdminDisabledByDefault(t *testing.T) {
	h, _, cleanup := setupAdminTestServer(t, "")
	defer cleanup()

	// Public info reports admin_enabled=false and zero sensitive fields.
	resp := doJSONReq(t, h, http.MethodGet, "/api/public/info", nil, nil, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var info map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&info)
	if info["admin_enabled"] != false {
		t.Fatalf("expected admin_enabled=false, got %v", info["admin_enabled"])
	}
	if info["zero_knowledge"] != true {
		t.Fatalf("expected zero_knowledge=true")
	}
	if _, hasMailerMode := info["mailer_mode"]; hasMailerMode {
		t.Fatalf("public info must not expose mailer_mode, got %v", info["mailer_mode"])
	}
	if info["show_admin_link"] != true || info["registration_mode"] != "open" {
		t.Fatalf("expected show_admin_link=true & registration_mode=open, got %+v", info)
	}

	// Dotfile path (e.g. /.gitkeep) must return 404, never 200!
	dotResp := doJSONReq(t, h, http.MethodGet, "/.gitkeep", nil, nil, nil)
	dotResp.Body.Close()
	if dotResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for /.gitkeep, got %d", dotResp.StatusCode)
	}

	// Admin login returns 503 ADMIN_DISABLED.
	loginResp := doJSONReq(t, h, http.MethodPost, "/api/admin/login", map[string]string{"token": "anything"}, map[string]string{
		"X-Requested-With": "FluentRead-Admin",
	}, nil)
	defer loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when ADMIN_TOKEN unset, got %d", loginResp.StatusCode)
	}

	// Unknown /api/* returns JSON 404 (not HTML).
	nfResp := doJSONReq(t, h, http.MethodGet, "/api/does-not-exist", nil, nil, nil)
	defer nfResp.Body.Close()
	if nfResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", nfResp.StatusCode)
	}
	if !strings.Contains(nfResp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("expected JSON 404, got content-type %q", nfResp.Header.Get("Content-Type"))
	}
}

func TestAdminFullLifecycleAndPerUserQuotaEnforcement(t *testing.T) {
	const adminToken = "super-secret-admin-token-for-testing-123456"
	h, m, cleanup := setupAdminTestServer(t, adminToken)
	defer cleanup()

	csrf := map[string]string{"X-Requested-With": "FluentRead-Admin"}

	// 1. CSRF required on login.
	noCSRF := doJSONReq(t, h, http.MethodPost, "/api/admin/login", map[string]string{"token": adminToken}, nil, nil)
	noCSRF.Body.Close()
	if noCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF header, got %d", noCSRF.StatusCode)
	}

	// 2. Wrong token rejected.
	badTok := doJSONReq(t, h, http.MethodPost, "/api/admin/login", map[string]string{"token": "wrong"}, csrf, nil)
	badTok.Body.Close()
	if badTok.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong token, got %d", badTok.StatusCode)
	}

	// 3. Valid login sets HttpOnly SameSite=Strict cookie.
	loginResp := doJSONReq(t, h, http.MethodPost, "/api/admin/login", map[string]string{"token": adminToken}, csrf, nil)
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on admin login, got %d", loginResp.StatusCode)
	}
	cookies := loginResp.Cookies()
	loginResp.Body.Close()
	if len(cookies) == 0 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/api/admin" || !cookies[0].Secure {
		t.Fatalf("expected HttpOnly Secure Path=/api/admin SameSite=Strict session cookie, got %+v", cookies)
	}

	// 3b. Verify CSRF checks reject cross-site Sec-Fetch-Site, scheme mismatch, and cross-site GETs!
	badFetch := doJSONReq(t, h, http.MethodPost, "/api/admin/maintenance/gc", nil, map[string]string{
		"X-Requested-With": "FluentRead-Admin",
		"Sec-Fetch-Site":   "cross-site",
	}, cookies)
	badFetch.Body.Close()
	if badFetch.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site: cross-site, got %d", badFetch.StatusCode)
	}
	badGet := doJSONReq(t, h, http.MethodGet, "/api/admin/overview", nil, map[string]string{
		"Sec-Fetch-Site": "cross-site",
	}, cookies)
	badGet.Body.Close()
	if badGet.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site admin GET, got %d", badGet.StatusCode)
	}
	badOriginScheme := doJSONReq(t, h, http.MethodPost, "/api/admin/maintenance/gc", nil, map[string]string{
		"X-Requested-With": "FluentRead-Admin",
		"Origin":           "https://cloud.local", // wire request is http://cloud.local
	}, cookies)
	badOriginScheme.Body.Close()
	if badOriginScheme.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on Origin scheme mismatch, got %d", badOriginScheme.StatusCode)
	}
	badReferer := doJSONReq(t, h, http.MethodPost, "/api/admin/maintenance/gc", nil, map[string]string{
		"X-Requested-With": "FluentRead-Admin",
		"Referer":          "http://evil.example/admin",
	}, cookies)
	badReferer.Body.Close()
	if badReferer.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin Referer, got %d", badReferer.StatusCode)
	}

	// 4. Create a normal user via OTP login + initialize vault + upload slot.
	otpReq := doJSONReq(t, h, http.MethodPost, "/v1/auth/otp/request", map[string]string{"email": "alice@example.com"}, nil, nil)
	otpReq.Body.Close()
	sent, ok := m.LastFor("alice@example.com")
	if !ok {
		t.Fatalf("expected OTP sent to alice@example.com")
	}
	verifyResp := doJSONReq(t, h, http.MethodPost, "/v1/auth/otp/verify", map[string]string{
		"email":       "alice@example.com",
		"code":        sent.Code,
		"device_name": "Chrome macOS",
		"platform":    "chrome",
	}, nil, nil)
	var authRes struct {
		User        struct{ ID string `json:"id"` } `json:"user"`
		AccessToken string                         `json:"access_token"`
	}
	_ = json.NewDecoder(verifyResp.Body).Decode(&authRes)
	verifyResp.Body.Close()
	bearer := map[string]string{"Authorization": "Bearer " + authRes.AccessToken}

	// Initialize vault meta
	metaResp := doJSONReq(t, h, http.MethodPut, "/v1/vault/meta", map[string]any{
		"format":           "fluentread-vault-meta",
		"version":          1,
		"vault_id":         "vault_alice_001",
		"vault_version":    1,
		"key_wrap_version": 1,
		"kdf": map[string]any{
			"alg":        "pbkdf2-sha256",
			"iterations": 600000,
			"salt_b64":   base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 32)),
		},
		"wrapped_vmk": map[string]any{
			"cipher":         "AES-256-GCM",
			"iv_b64":         base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 12)),
			"ciphertext_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 48)),
		},
	}, map[string]string{"Authorization": "Bearer " + authRes.AccessToken, "If-None-Match": "*"}, nil)
	metaResp.Body.Close()
	if metaResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 vault init, got %d", metaResp.StatusCode)
	}

	// Upload a slot
	slotResp := doJSONReq(t, h, http.MethodPut, "/v1/vault/slots/settings", map[string]any{
		"format":         "fluentread-e2ee-slot",
		"version":        1,
		"vault_id":       "vault_alice_001",
		"vault_version":  1,
		"slot":           "settings",
		"schema_version": 1,
		"revision":       1,
		"encoding":       "json",
		"kdf_subkey":     "hkdf-sha256",
		"kdf_info":       "fluentread:slot:settings",
		"hkdf_salt_b64":  base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x44}, 32)),
		"cipher":         "AES-256-GCM",
		"iv_b64":         base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x55}, 12)),
		"ciphertext_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x66}, 64)),
	}, map[string]string{
		"Authorization":   "Bearer " + authRes.AccessToken,
		"X-Vault-Version": "1",
		"If-None-Match":   "*",
	}, nil)
	slotResp.Body.Close()
	if slotResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 slot create, got %d", slotResp.StatusCode)
	}

	// 5. Overview, Users, Detail, Storage, Config, Audit
	ovResp := doJSONReq(t, h, http.MethodGet, "/api/admin/overview", nil, nil, cookies)
	var ov struct {
		Stats struct {
			TotalUsers        int64 `json:"total_users"`
			InitializedVaults int64 `json:"initialized_vaults"`
			TotalSlots        int64 `json:"total_slots"`
		} `json:"stats"`
	}
	_ = json.NewDecoder(ovResp.Body).Decode(&ov)
	ovResp.Body.Close()
	if ov.Stats.TotalUsers != 1 || ov.Stats.InitializedVaults != 1 || ov.Stats.TotalSlots != 1 {
		t.Fatalf("unexpected overview stats: %+v", ov.Stats)
	}

	// 6. Quota patch rejects empty {} body, accepts explicit value and explicit null.
	emptyQuota := doJSONReq(t, h, http.MethodPatch, "/api/admin/users/"+authRes.User.ID+"/quota", map[string]any{}, csrf, cookies)
	emptyQuota.Body.Close()
	if emptyQuota.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty {} quota patch, got %d", emptyQuota.StatusCode)
	}
	customQuota := int64(2 * 1024 * 1024)
	qPatch := doJSONReq(t, h, http.MethodPatch, "/api/admin/users/"+authRes.User.ID+"/quota", map[string]any{
		"quota_bytes": customQuota,
	}, csrf, cookies)
	qPatch.Body.Close()
	if qPatch.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on quota patch, got %d", qPatch.StatusCode)
	}
	userQuotaResp := doJSONReq(t, h, http.MethodGet, "/v1/vault/quota", nil, bearer, nil)
	var userQuota struct {
		MaxStorageBytes int64 `json:"max_storage_bytes"`
	}
	_ = json.NewDecoder(userQuotaResp.Body).Decode(&userQuota)
	userQuotaResp.Body.Close()
	if userQuota.MaxStorageBytes != customQuota {
		t.Fatalf("expected effective quota %d, got %d", customQuota, userQuota.MaxStorageBytes)
	}

	// 7. Config endpoint never leaks secret values.
	cfgResp := doJSONReq(t, h, http.MethodGet, "/api/admin/config", nil, nil, cookies)
	var cfgBuf bytes.Buffer
	_, _ = cfgBuf.ReadFrom(cfgResp.Body)
	cfgResp.Body.Close()
	if strings.Contains(cfgBuf.String(), adminToken) || strings.Contains(cfgBuf.String(), config.DefaultDevJWTSecret) {
		t.Fatalf("admin config endpoint leaked secret material!")
	}

	// 8. Test mailer endpoint works and sends via stub mailer.
	mailTest := doJSONReq(t, h, http.MethodPost, "/api/admin/mailer/test", map[string]string{
		"email": "ops@example.com",
	}, csrf, cookies)
	mailTest.Body.Close()
	if mailTest.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on mailer test, got %d", mailTest.StatusCode)
	}
	if _, found := m.LastAlertFor("ops@example.com"); !found {
		t.Fatalf("expected mailer_test alert captured by stub mailer")
	}

	// 9. Run GC endpoint succeeds.
	gcResp := doJSONReq(t, h, http.MethodPost, "/api/admin/maintenance/gc", nil, csrf, cookies)
	gcResp.Body.Close()
	if gcResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on GC, got %d", gcResp.StatusCode)
	}

	// 10. Revoke sessions invalidates Alice's active JWT immediately.
	revResp := doJSONReq(t, h, http.MethodPost, "/api/admin/users/"+authRes.User.ID+"/revoke-sessions", nil, csrf, cookies)
	revResp.Body.Close()
	if revResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on revoke sessions, got %d", revResp.StatusCode)
	}
	afterRevoke := doJSONReq(t, h, http.MethodGet, "/v1/vault/quota", nil, bearer, nil)
	afterRevoke.Body.Close()
	if afterRevoke.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after admin session revoke, got %d", afterRevoke.StatusCode)
	}

	// 11. Delete user purges account cleanly.
	delResp := doJSONReq(t, h, http.MethodDelete, "/api/admin/users/"+authRes.User.ID, nil, csrf, cookies)
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on admin user delete, got %d", delResp.StatusCode)
	}

	// 12. Audit log contains recorded events and masks email addresses.
	auditResp := doJSONReq(t, h, http.MethodGet, "/api/admin/audit?limit=50", nil, nil, cookies)
	var auditBuf bytes.Buffer
	_, _ = auditBuf.ReadFrom(auditResp.Body)
	auditResp.Body.Close()
	if auditResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on audit list, got %d", auditResp.StatusCode)
	}
	if strings.Contains(auditBuf.String(), "alice@example.com") {
		t.Fatalf("audit log should mask email addresses, got: %s", auditBuf.String())
	}
	if !strings.Contains(auditBuf.String(), "al***@example.com") {
		t.Fatalf("expected masked email in audit log, got: %s", auditBuf.String())
	}

	// 13. Logout revokes admin cookie immediately.
	logoutResp := doJSONReq(t, h, http.MethodPost, "/api/admin/logout", nil, csrf, cookies)
	logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on logout, got %d", logoutResp.StatusCode)
	}
	afterLogout := doJSONReq(t, h, http.MethodGet, "/api/admin/overview", nil, nil, cookies)
	afterLogout.Body.Close()
	if afterLogout.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with revoked admin cookie, got %d", afterLogout.StatusCode)
	}
}

func TestAdminV12SuspendResetVaultSingleSessionCheckpointBackupAndPersistentLogout(t *testing.T) {
	const adminToken = "v12-super-secret-admin-token-for-testing-9999"
	ctx := context.Background()
	cfg := config.DefaultForEnv(config.EnvTest)
	cfg.AdminToken = adminToken
	cfg.MaxUsers = 25
	cfg.MaxTotalStorageBytes = 50 * 1024 * 1024
	cfg.SiteName = "FluentRead v1.2"
	cfg.DBDSN = t.TempDir() + "/admin-v12.db"

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	m := mailer.NewStubMailer()
	authSvc := service.NewAuthService(cfg, st, m)
	vaultSvc := service.NewVaultService(cfg, st, authSvc)
	srv := httpapi.NewServer(cfg, st, authSvc, vaultSvc, nil)
	h := srv.Handler()
	csrf := map[string]string{"X-Requested-With": "FluentRead-Admin"}

	// Login as admin.
	loginResp := doJSONReq(t, h, http.MethodPost, "/api/admin/login", map[string]string{"token": adminToken}, csrf, nil)
	cookies := loginResp.Cookies()
	loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK || len(cookies) == 0 {
		t.Fatalf("admin login failed: %d", loginResp.StatusCode)
	}

	// Create user with 2 sessions and initialized vault.
	loginUser := func(email, device string) (string, string, string) {
		r1 := doJSONReq(t, h, http.MethodPost, "/v1/auth/otp/request", map[string]string{"email": email}, nil, nil)
		r1.Body.Close()
		sent, _ := m.LastFor(email)
		r2 := doJSONReq(t, h, http.MethodPost, "/v1/auth/otp/verify", map[string]string{
			"email": email, "code": sent.Code, "device_name": device, "platform": "chrome",
		}, nil, nil)
		var out struct {
			User        struct{ ID string `json:"id"` } `json:"user"`
			AccessToken string                         `json:"access_token"`
			SessionID   string                         `json:"session_id"`
		}
		_ = json.NewDecoder(r2.Body).Decode(&out)
		r2.Body.Close()
		return out.User.ID, out.AccessToken, out.SessionID
	}

	userID, tok1, sess1 := loginUser("bob@example.com", "Mac")
	_, tok2, sess2 := loginUser("bob@example.com", "Linux")
	_, tokOther, _ := loginUser("carol@example.com", "Windows")

	// Initialize Bob's vault.
	initResp := doJSONReq(t, h, http.MethodPut, "/v1/vault/meta", map[string]any{
		"format": "fluentread-vault-meta", "version": 1, "vault_id": "vault_bob_0001", "vault_version": 1, "key_wrap_version": 1,
		"kdf":         map[string]any{"alg": "pbkdf2-sha256", "iterations": 600000, "salt_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 32))},
		"wrapped_vmk": map[string]any{"cipher": "AES-256-GCM", "iv_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 12)), "ciphertext_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 48))},
	}, map[string]string{"Authorization": "Bearer " + tok1, "If-None-Match": "*"}, nil)
	initResp.Body.Close()
	if initResp.StatusCode != http.StatusCreated {
		t.Fatalf("init vault failed: %d", initResp.StatusCode)
	}

	// 1. Client DELETE /v1/auth/sessions/{id}: Carol cannot revoke Bob's session (404); Bob can revoke sess2 (204).
	crossRev := doJSONReq(t, h, http.MethodDelete, "/v1/auth/sessions/"+sess2, nil, map[string]string{"Authorization": "Bearer " + tokOther}, nil)
	crossRev.Body.Close()
	if crossRev.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when revoking another user's session, got %d", crossRev.StatusCode)
	}
	selfRev := doJSONReq(t, h, http.MethodDelete, "/v1/auth/sessions/"+sess2, nil, map[string]string{"Authorization": "Bearer " + tok1}, nil)
	selfRev.Body.Close()
	if selfRev.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on self session revoke, got %d", selfRev.StatusCode)
	}
	checkSess2 := doJSONReq(t, h, http.MethodGet, "/v1/vault/quota", nil, map[string]string{"Authorization": "Bearer " + tok2}, nil)
	checkSess2.Body.Close()
	if checkSess2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on revoked sess2, got %d", checkSess2.StatusCode)
	}

	// 2. Admin single-session revoke DELETE /api/admin/users/{id}/sessions/{sessionId}.
	adminRevOne := doJSONReq(t, h, http.MethodDelete, "/api/admin/users/"+userID+"/sessions/"+sess1, nil, csrf, cookies)
	adminRevOne.Body.Close()
	if adminRevOne.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on admin single-session revoke, got %d", adminRevOne.StatusCode)
	}

	// Re-login Bob so he has an active session before admin vault reset.
	_, tok3, _ := loginUser("bob@example.com", "iPad")

	// 3. Admin reset vault (mismatch email 400, matching email 200 -> revokes ALL sessions + sends alert!).
	badReset := doJSONReq(t, h, http.MethodPost, "/api/admin/users/"+userID+"/reset-vault", map[string]string{"confirm_email": "wrong@example.com"}, csrf, cookies)
	badReset.Body.Close()
	if badReset.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on mismatched confirm_email, got %d", badReset.StatusCode)
	}
	okReset := doJSONReq(t, h, http.MethodPost, "/api/admin/users/"+userID+"/reset-vault", map[string]string{"confirm_email": "bob@example.com"}, csrf, cookies)
	var resetOut struct {
		NextVaultVersion int `json:"next_vault_version"`
	}
	_ = json.NewDecoder(okReset.Body).Decode(&resetOut)
	okReset.Body.Close()
	if okReset.StatusCode != http.StatusOK || resetOut.NextVaultVersion != 2 {
		t.Fatalf("expected 200 next_vault_version=2, got %d %+v", okReset.StatusCode, resetOut)
	}
	afterAdminReset := doJSONReq(t, h, http.MethodGet, "/v1/vault/quota", nil, map[string]string{"Authorization": "Bearer " + tok3}, nil)
	afterAdminReset.Body.Close()
	if afterAdminReset.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected admin vault reset to revoke ALL user sessions (401), got %d", afterAdminReset.StatusCode)
	}

	// 4. Suspend user + filter users by status + overview suspended_users count.
	suspResp := doJSONReq(t, h, http.MethodPatch, "/api/admin/users/"+userID+"/status", map[string]string{"status": "suspended"}, csrf, cookies)
	suspResp.Body.Close()
	if suspResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on suspend, got %d", suspResp.StatusCode)
	}
	filtResp := doJSONReq(t, h, http.MethodGet, "/api/admin/users?filter=suspended", nil, nil, cookies)
	var filtOut struct {
		Total int64 `json:"total"`
		Users []struct {
			Email  string `json:"email"`
			Status string `json:"status"`
		} `json:"users"`
	}
	_ = json.NewDecoder(filtResp.Body).Decode(&filtOut)
	filtResp.Body.Close()
	if filtOut.Total != 1 || len(filtOut.Users) != 1 || filtOut.Users[0].Status != "suspended" {
		t.Fatalf("unexpected suspended filter result: %+v", filtOut)
	}

	// 5. WAL Checkpoint & SQLite Backup download.
	cpResp := doJSONReq(t, h, http.MethodPost, "/api/admin/maintenance/checkpoint", nil, csrf, cookies)
	var cpOut map[string]any
	_ = json.NewDecoder(cpResp.Body).Decode(&cpOut)
	cpResp.Body.Close()
	if cpResp.StatusCode != http.StatusOK || cpOut["ran_at"] == nil {
		t.Fatalf("unexpected checkpoint response: %d %+v", cpResp.StatusCode, cpOut)
	}

	bkResp := doJSONReq(t, h, http.MethodGet, "/api/admin/maintenance/backup", nil, nil, cookies)
	var bkBuf bytes.Buffer
	_, _ = bkBuf.ReadFrom(bkResp.Body)
	bkResp.Body.Close()
	if bkResp.StatusCode != http.StatusOK || !bytes.HasPrefix(bkBuf.Bytes(), []byte("SQLite format 3\x00")) {
		t.Fatalf("expected valid SQLite backup download, got status=%d len=%d", bkResp.StatusCode, bkBuf.Len())
	}

	// 6. Audit status filter.
	auditOk := doJSONReq(t, h, http.MethodGet, "/api/admin/audit?status=ok&limit=50", nil, nil, cookies)
	auditOk.Body.Close()
	if auditOk.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on audit status filter, got %d", auditOk.StatusCode)
	}

	// 7. Persistent admin session revocation survives server restart!
	logoutResp := doJSONReq(t, h, http.MethodPost, "/api/admin/logout", nil, csrf, cookies)
	logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout failed: %d", logoutResp.StatusCode)
	}
	// Construct a brand-new Server instance pointing to the same SQLite store (simulating restart).
	srvAfterRestart := httpapi.NewServer(cfg, st, authSvc, vaultSvc, nil)
	resurrected := doJSONReq(t, srvAfterRestart.Handler(), http.MethodGet, "/api/admin/overview", nil, nil, cookies)
	resurrected.Body.Close()
	if resurrected.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked admin cookie MUST stay revoked after server restart, got %d", resurrected.StatusCode)
	}
}

func TestAdminCSRFReverseProxySchemes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := config.DefaultForEnv(config.EnvTest)
	cfg.AdminToken = "test-admin-proxy-token-secret-2026"
	cfg.TrustedProxies = []string{"127.0.0.1/32"}
	cfg.PublicURL = "https://cloud.example.com"

	authSvc := service.NewAuthService(cfg, st, mailer.NewStubMailer())
	vaultSvc := service.NewVaultService(cfg, st, authSvc)
	h := httpapi.NewServer(cfg, st, authSvc, vaultSvc, nil).Handler()

	// 1. Trusted proxy sending X-Scheme: https (e.g. Baota/Nginx) allows https Origin and sets Secure cookie.
	req := httptest.NewRequest(http.MethodPost, "http://cloud.example.com/api/admin/login", strings.NewReader(`{"token":"test-admin-proxy-token-secret-2026"}`))
	req.RemoteAddr = "127.0.0.1:43210"
	req.Host = "cloud.example.com"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "FluentRead-Admin")
	req.Header.Set("X-Scheme", "https")
	req.Header.Set("Origin", "https://cloud.example.com")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for trusted X-Scheme: https, got %d: %s", rr.Code, rr.Body.String())
	}
	if setCookie := rr.Header().Get("Set-Cookie"); !strings.Contains(setCookie, "Secure") || !strings.Contains(setCookie, "Path=/api/admin") {
		t.Fatalf("expected Secure Path=/api/admin cookie, got %q", setCookie)
	}

	// 2. Downgrade attack (http Origin on https site) must be rejected with 403.
	req2 := httptest.NewRequest(http.MethodPost, "http://cloud.example.com/api/admin/login", strings.NewReader(`{"token":"test-admin-proxy-token-secret-2026"}`))
	req2.RemoteAddr = "127.0.0.1:43211"
	req2.Host = "cloud.example.com"
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Requested-With", "FluentRead-Admin")
	req2.Header.Set("X-Scheme", "https")
	req2.Header.Set("Origin", "http://cloud.example.com")
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for http Origin on https endpoint, got %d", rr2.Code)
	}

	// 3. Local loopback Host (not matching PUBLIC_URL) stays http wire scheme for CSRF Origin check.
	req3 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/admin/login", strings.NewReader(`{"token":"test-admin-proxy-token-secret-2026"}`))
	req3.RemoteAddr = "127.0.0.1:43212"
	req3.Host = "127.0.0.1:8787"
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("X-Requested-With", "FluentRead-Admin")
	req3.Header.Set("Origin", "http://127.0.0.1:8787")
	rr3 := httptest.NewRecorder()
	h.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusOK {
		t.Fatalf("expected 200 for local loopback http Origin, got %d: %s", rr3.Code, rr3.Body.String())
	}
}

func TestAdminV13AnalyticsAuditExportUsersSortGCDryRunAndChecklist(t *testing.T) {
	const adminToken = "v13-super-secret-admin-token-for-testing-88888"
	ctx := context.Background()
	cfg := config.DefaultForEnv(config.EnvTest)
	cfg.AdminToken = adminToken
	cfg.SiteName = "FluentRead v1.3"
	cfg.PublicURL = "https://cloud.example.com"
	cfg.DocsURL = "https://fluentread.github.io/fluentread-cloud"
	cfg.HomepageURL = "https://fluentread.app"
	cfg.MaxUsers = 100
	cfg.MaxTotalStorageBytes = 10 * 1024 * 1024
	cfg.DBDSN = t.TempDir() + "/admin-v13.db"

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	m := mailer.NewStubMailer()
	authSvc := service.NewAuthService(cfg, st, m)
	vaultSvc := service.NewVaultService(cfg, st, authSvc)
	srv := httpapi.NewServer(cfg, st, authSvc, vaultSvc, nil)
	h := srv.Handler()
	csrf := map[string]string{"X-Requested-With": "FluentRead-Admin"}

	// 1. Public /api/status alias & security headers.
	statusResp := doJSONReq(t, h, http.MethodGet, "/api/status", nil, nil, nil)
	var statusBody map[string]any
	_ = json.NewDecoder(statusResp.Body).Decode(&statusBody)
	statusResp.Body.Close()
	if statusResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /api/status, got %d", statusResp.StatusCode)
	}
	if statusBody["docs_url"] != cfg.DocsURL || statusBody["homepage_url"] != cfg.HomepageURL {
		t.Fatalf("expected docs_url and homepage_url on /api/status, got %+v", statusBody)
	}
	if _, hasMailer := statusBody["mailer_mode"]; hasMailer {
		t.Fatalf("/api/status must not expose mailer_mode")
	}
	if statusResp.Header.Get("Permissions-Policy") == "" || statusResp.Header.Get("X-Permitted-Cross-Domain-Policies") != "none" {
		t.Fatalf("expected hardened security headers, got %+v", statusResp.Header)
	}

	// Admin login.
	loginResp := doJSONReq(t, h, http.MethodPost, "/api/admin/login", map[string]string{"token": adminToken}, csrf, nil)
	cookies := loginResp.Cookies()
	loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK || len(cookies) == 0 {
		t.Fatalf("admin login failed: %d", loginResp.StatusCode)
	}

	// Seed 2 users with vaults & slot uploads (generating snapshots + daily_metrics).
	loginUser := func(email string) (string, string) {
		r1 := doJSONReq(t, h, http.MethodPost, "/v1/auth/otp/request", map[string]string{"email": email}, nil, nil)
		r1.Body.Close()
		sent, _ := m.LastFor(email)
		r2 := doJSONReq(t, h, http.MethodPost, "/v1/auth/otp/verify", map[string]string{
			"email": email, "code": sent.Code, "device_name": "Chrome", "platform": "chrome",
		}, nil, nil)
		var out struct {
			User        struct{ ID string `json:"id"` } `json:"user"`
			AccessToken string                         `json:"access_token"`
		}
		_ = json.NewDecoder(r2.Body).Decode(&out)
		r2.Body.Close()
		return out.User.ID, out.AccessToken
	}

	uid1, tok1 := loginUser("alpha@example.com")
	uid2, tok2 := loginUser("beta@example.com")

	initVault := func(tok, vid string) {
		resp := doJSONReq(t, h, http.MethodPut, "/v1/vault/meta", map[string]any{
			"format": "fluentread-vault-meta", "version": 1, "vault_id": vid, "vault_version": 1, "key_wrap_version": 1,
			"kdf":         map[string]any{"alg": "pbkdf2-sha256", "iterations": 600000, "salt_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 32))},
			"wrapped_vmk": map[string]any{"cipher": "AES-256-GCM", "iv_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 12)), "ciphertext_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 48))},
		}, map[string]string{"Authorization": "Bearer " + tok, "If-None-Match": "*"}, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("init vault %s failed: %d", vid, resp.StatusCode)
		}
	}
	putSlot := func(tok, vid, slot string, rev int, size int, ifMatch string) string {
		headers := map[string]string{"Authorization": "Bearer " + tok, "X-Vault-Version": "1"}
		if ifMatch == "" {
			headers["If-None-Match"] = "*"
		} else {
			headers["If-Match"] = ifMatch
		}
		resp := doJSONReq(t, h, http.MethodPut, "/v1/vault/slots/"+slot, map[string]any{
			"format": "fluentread-e2ee-slot", "version": 1, "vault_id": vid, "vault_version": 1,
			"slot": slot, "schema_version": 1, "revision": rev, "encoding": "json",
			"kdf_subkey": "hkdf-sha256", "kdf_info": "fluentread:slot:" + slot,
			"hkdf_salt_b64":  base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x44}, 32)),
			"cipher":         "AES-256-GCM",
			"iv_b64":         base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x55}, 12)),
			"ciphertext_b64": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x66}, size)),
		}, headers, nil)
		etag := resp.Header.Get("ETag")
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
			t.Fatalf("putSlot %s rev %d failed: %d", slot, rev, resp.StatusCode)
		}
		return etag
	}

	initVault(tok1, "vault_alpha_001")
	initVault(tok2, "vault_beta_0001")
	etag1 := putSlot(tok1, "vault_alpha_001", "settings", 1, 2048, "")
	_ = putSlot(tok1, "vault_alpha_001", "settings", 2, 2048, etag1) // creates snapshot!
	_ = putSlot(tok2, "vault_beta_0001", "settings", 1, 128, "")

	// Suspend beta and seed a custom CSV-injection audit log + expired OTP for GC dry-run.
	susp := doJSONReq(t, h, http.MethodPatch, "/api/admin/users/"+uid2+"/status", map[string]string{"status": "suspended"}, csrf, cookies)
	susp.Body.Close()

	_ = st.RecordAuditLog(ctx, domain.AuditLogEntry{
		CreatedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z"),
		Actor:     "system",
		Action:    "security_probe",
		Target:    "=CMD|' /C calc'!A0",
		Status:    "warn",
		Detail:    "+SUM(1,2) formula test",
		UserID:    uid1,
	})
	_ = st.CreateOTPChallenge(ctx, domain.OTPChallenge{
		ID:          "expired-otp-1",
		Email:       "old@example.com",
		Purpose:     domain.OTPPurposeLogin,
		CodeHash:    "deadbeef",
		MaxAttempts: 5,
		ExpiresAt:   time.Now().UTC().Add(-48 * time.Hour),
		CreatedAt:   time.Now().UTC().Add(-49 * time.Hour),
	})

	// 2. Overview & standalone Analytics (7d and 30d).
	ovResp := doJSONReq(t, h, http.MethodGet, "/api/admin/overview?days=7", nil, nil, cookies)
	var ov struct {
		Stats     domain.AdminOverviewStats `json:"stats"`
		Analytics domain.AdminAnalytics     `json:"analytics"`
	}
	_ = json.NewDecoder(ovResp.Body).Decode(&ov)
	ovResp.Body.Close()
	if ovResp.StatusCode != http.StatusOK {
		t.Fatalf("overview failed: %d", ovResp.StatusCode)
	}
	if len(ov.Analytics.Trends) != 7 || ov.Analytics.Days != 7 {
		t.Fatalf("expected 7 trend points, got %d", len(ov.Analytics.Trends))
	}
	todayTrend := ov.Analytics.Trends[len(ov.Analytics.Trends)-1]
	if todayTrend.NewUsers < 2 || todayTrend.Logins < 2 || todayTrend.SyncUploads < 3 {
		t.Fatalf("unexpected today trend: %+v", todayTrend)
	}
	if ov.Stats.ActiveUsers24h < 2 || ov.Stats.TableRowCounts["users"] != 2 || ov.Stats.DBPageSize <= 0 {
		t.Fatalf("unexpected enriched overview stats: %+v", ov.Stats)
	}
	if len(ov.Analytics.QuotaBuckets) != 5 {
		t.Fatalf("expected 5 quota buckets, got %d", len(ov.Analytics.QuotaBuckets))
	}
	var bucketUsers int64
	for _, b := range ov.Analytics.QuotaBuckets {
		bucketUsers += b.UserCount
	}
	if bucketUsers != 2 {
		t.Fatalf("expected quota buckets to sum to 2 users, got %d", bucketUsers)
	}

	anResp := doJSONReq(t, h, http.MethodGet, "/api/admin/analytics?days=30", nil, nil, cookies)
	var an domain.AdminAnalytics
	_ = json.NewDecoder(anResp.Body).Decode(&an)
	anResp.Body.Close()
	if anResp.StatusCode != http.StatusOK || len(an.Trends) != 30 {
		t.Fatalf("expected 30d analytics, got status=%d len=%d", anResp.StatusCode, len(an.Trends))
	}

	// 3. Users sorting, status alias, pagination, has_more, and user detail recent_audit.
	uAscResp := doJSONReq(t, h, http.MethodGet, "/api/admin/users?sort=storage_asc&limit=1&page=1", nil, nil, cookies)
	var uList struct {
		Users   []domain.AdminUserSummary `json:"users"`
		Total   int64                     `json:"total"`
		HasMore bool                      `json:"has_more"`
		Sort    string                    `json:"sort"`
	}
	_ = json.NewDecoder(uAscResp.Body).Decode(&uList)
	uAscResp.Body.Close()
	if uList.Total != 2 || !uList.HasMore || uList.Sort != "storage_asc" || len(uList.Users) != 1 || uList.Users[0].ID != uid2 {
		t.Fatalf("unexpected storage_asc user list: %+v", uList)
	}
	if uList.Users[0].LastActiveAt == nil {
		t.Fatalf("expected last_active_at populated on user summary")
	}

	uSnapResp := doJSONReq(t, h, http.MethodGet, "/api/admin/users?sort=snapshots_desc", nil, nil, cookies)
	var uSnap struct {
		Users []domain.AdminUserSummary `json:"users"`
	}
	_ = json.NewDecoder(uSnapResp.Body).Decode(&uSnap)
	uSnapResp.Body.Close()
	if len(uSnap.Users) != 2 || uSnap.Users[0].ID != uid1 || uSnap.Users[0].SnapshotCount != 1 {
		t.Fatalf("expected alpha first by snapshots_desc, got %+v", uSnap.Users)
	}

	uStatusResp := doJSONReq(t, h, http.MethodGet, "/api/admin/users?status=suspended", nil, nil, cookies)
	var uSusp struct {
		Users []domain.AdminUserSummary `json:"users"`
	}
	_ = json.NewDecoder(uStatusResp.Body).Decode(&uSusp)
	uStatusResp.Body.Close()
	if len(uSusp.Users) != 1 || uSusp.Users[0].ID != uid2 {
		t.Fatalf("expected status=suspended alias to return beta, got %+v", uSusp.Users)
	}

	detailResp := doJSONReq(t, h, http.MethodGet, "/api/admin/users/"+uid1, nil, nil, cookies)
	var detail domain.AdminUserDetail
	_ = json.NewDecoder(detailResp.Body).Decode(&detail)
	detailResp.Body.Close()
	if detailResp.StatusCode != http.StatusOK || len(detail.RecentAudit) == 0 {
		t.Fatalf("expected recent_audit in user detail, got status=%d audit_len=%d", detailResp.StatusCode, len(detail.RecentAudit))
	}

	// 4. Audit search, filters, summary, and CSV/JSON export with CSV injection protection.
	auditResp := doJSONReq(t, h, http.MethodGet, "/api/admin/audit?q=formula&actor_type=system&status=warn", nil, nil, cookies)
	var auditRes struct {
		Entries []domain.AuditLogEntry `json:"entries"`
		Total   int64                  `json:"total"`
		HasMore bool                   `json:"has_more"`
		Summary domain.AuditLogSummary `json:"summary"`
	}
	_ = json.NewDecoder(auditResp.Body).Decode(&auditRes)
	auditResp.Body.Close()
	if auditResp.StatusCode != http.StatusOK || auditRes.Total != 1 || len(auditRes.Entries) != 1 || auditRes.Entries[0].ActorType != "system" {
		t.Fatalf("unexpected filtered audit result: %+v", auditRes)
	}
	if len(auditRes.Summary.AvailableActions) == 0 || auditRes.Summary.ByStatus["warn"] != 1 {
		t.Fatalf("unexpected audit summary: %+v", auditRes.Summary)
	}

	csvResp := doJSONReq(t, h, http.MethodGet, "/api/admin/audit/export?format=csv&actor_type=system", nil, nil, cookies)
	csvRecords, err := csv.NewReader(csvResp.Body).ReadAll()
	csvResp.Body.Close()
	if csvResp.StatusCode != http.StatusOK || err != nil || len(csvRecords) < 2 {
		t.Fatalf("CSV export failed: status=%d err=%v rows=%d", csvResp.StatusCode, err, len(csvRecords))
	}
	// Verify formula injection neutralization on target (=CMD...) and detail (+SUM...).
	if !strings.HasPrefix(csvRecords[1][4], "'=") || !strings.HasPrefix(csvRecords[1][6], "'+") {
		t.Fatalf("CSV formula injection NOT neutralized: target=%q detail=%q", csvRecords[1][4], csvRecords[1][6])
	}

	jsonExpResp := doJSONReq(t, h, http.MethodGet, "/api/admin/audit/export?format=json&actor_type=system", nil, nil, cookies)
	var jsonExp struct {
		Count   int                    `json:"count"`
		Entries []domain.AuditLogEntry `json:"entries"`
	}
	_ = json.NewDecoder(jsonExpResp.Body).Decode(&jsonExp)
	jsonExpResp.Body.Close()
	if jsonExpResp.StatusCode != http.StatusOK || jsonExp.Count != 1 {
		t.Fatalf("JSON export failed: status=%d count=%d", jsonExpResp.StatusCode, jsonExp.Count)
	}

	// 5. Storage metrics, GC dry-run preview (does NOT delete), live GC (deletes & updates last_gc_at), checkpoint delta.
	previewResp := doJSONReq(t, h, http.MethodPost, "/api/admin/gc?dry_run=true", nil, csrf, cookies)
	var previewOut struct {
		DryRun                bool  `json:"dry_run"`
		TotalRows             int64 `json:"total_rows"`
		EstimatedReclaimBytes int64 `json:"estimated_reclaim_bytes"`
	}
	_ = json.NewDecoder(previewResp.Body).Decode(&previewOut)
	previewResp.Body.Close()
	if previewResp.StatusCode != http.StatusOK || !previewOut.DryRun || previewOut.TotalRows < 1 || previewOut.EstimatedReclaimBytes <= 0 {
		t.Fatalf("unexpected GC dry-run preview: status=%d out=%+v", previewResp.StatusCode, previewOut)
	}

	// Confirm dry-run did not delete the expired OTP.
	preview2Resp := doJSONReq(t, h, http.MethodGet, "/api/admin/maintenance/gc/preview", nil, nil, cookies)
	var preview2Out struct {
		TotalRows int64 `json:"total_rows"`
	}
	_ = json.NewDecoder(preview2Resp.Body).Decode(&preview2Out)
	preview2Resp.Body.Close()
	if preview2Out.TotalRows != previewOut.TotalRows {
		t.Fatalf("dry-run mutated database! before=%d after=%d", previewOut.TotalRows, preview2Out.TotalRows)
	}

	liveGCResp := doJSONReq(t, h, http.MethodPost, "/api/admin/maintenance/gc", nil, csrf, cookies)
	var liveGCOut struct {
		DryRun    bool  `json:"dry_run"`
		TotalRows int64 `json:"total_rows"`
	}
	_ = json.NewDecoder(liveGCResp.Body).Decode(&liveGCOut)
	liveGCResp.Body.Close()
	if liveGCResp.StatusCode != http.StatusOK || liveGCOut.DryRun || liveGCOut.TotalRows < 1 {
		t.Fatalf("unexpected live GC response: status=%d out=%+v", liveGCResp.StatusCode, liveGCOut)
	}

	cpResp := doJSONReq(t, h, http.MethodPost, "/api/admin/maintenance/checkpoint", nil, csrf, cookies)
	var cpOut struct {
		Before domain.DBSizeStats `json:"before"`
		After  domain.DBSizeStats `json:"after"`
		RanAt  string             `json:"ran_at"`
	}
	_ = json.NewDecoder(cpResp.Body).Decode(&cpOut)
	cpResp.Body.Close()
	if cpResp.StatusCode != http.StatusOK || cpOut.After.PageSize <= 0 || cpOut.RanAt == "" {
		t.Fatalf("unexpected checkpoint response: status=%d out=%+v", cpResp.StatusCode, cpOut)
	}

	storResp := doJSONReq(t, h, http.MethodGet, "/api/admin/storage", nil, nil, cookies)
	var stor domain.AdminStorageStats
	_ = json.NewDecoder(storResp.Body).Decode(&stor)
	storResp.Body.Close()
	if storResp.StatusCode != http.StatusOK || stor.SQLite.PageSize <= 0 || stor.TableRowCounts["users"] != 2 || stor.Maintenance.LastGCAt == nil || stor.Maintenance.LastCheckpointAt == nil {
		t.Fatalf("unexpected storage stats: status=%d stor=%+v", storResp.StatusCode, stor)
	}

	// 6. Config security checklist.
	cfgResp := doJSONReq(t, h, http.MethodGet, "/api/admin/config", nil, nil, cookies)
	var cfgOut struct {
		Runtime   map[string]any             `json:"runtime"`
		Checklist []domain.SecurityCheckItem `json:"checklist"`
	}
	_ = json.NewDecoder(cfgResp.Body).Decode(&cfgOut)
	cfgResp.Body.Close()
	if cfgResp.StatusCode != http.StatusOK || len(cfgOut.Checklist) != 10 || cfgOut.Runtime["docs_url"] != cfg.DocsURL {
		t.Fatalf("unexpected config checklist: status=%d len=%d runtime=%+v", cfgResp.StatusCode, len(cfgOut.Checklist), cfgOut.Runtime)
	}

	// 7. Mailer test latency + diagnostics (success and failure paths).
	mailOK := doJSONReq(t, h, http.MethodPost, "/api/admin/mailer/test", map[string]string{"email": "ops@example.com"}, csrf, cookies)
	var mailOKOut map[string]any
	_ = json.NewDecoder(mailOK.Body).Decode(&mailOKOut)
	mailOK.Body.Close()
	if mailOK.StatusCode != http.StatusOK || mailOKOut["diagnostics"] == nil || mailOKOut["tested_at"] == nil {
		t.Fatalf("expected mailer test diagnostics, got status=%d out=%+v", mailOK.StatusCode, mailOKOut)
	}

	m.FailNext = errors.New("smtp dial 127.0.0.1:587: connection refused")
	mailFail := doJSONReq(t, h, http.MethodPost, "/api/admin/mailer/test", map[string]string{"email": "ops@example.com"}, csrf, cookies)
	var mailFailOut struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	_ = json.NewDecoder(mailFail.Body).Decode(&mailFailOut)
	mailFail.Body.Close()
	if mailFail.StatusCode != http.StatusBadGateway || mailFailOut.Error.Code != "MAILER_DELIVERY_FAILED" || mailFailOut.Error.Details["diagnostics"] == nil {
		t.Fatalf("expected 502 mailer diagnostics, got status=%d out=%+v", mailFail.StatusCode, mailFailOut)
	}

	// 8. Checklist distinguishes plain-HTTP PUBLIC_URL vs unset PUBLIC_URL.
	httpCfg := config.DefaultForEnv(config.EnvTest)
	httpCfg.AdminToken = adminToken
	httpCfg.PublicURL = "http://127.0.0.1:8787"
	httpSrv := httpapi.NewServer(httpCfg, st, authSvc, vaultSvc, nil)
	httpH := httpSrv.Handler()
	httpLogin := doJSONReq(t, httpH, http.MethodPost, "/api/admin/login", map[string]string{"token": adminToken}, csrf, nil)
	httpCookies := httpLogin.Cookies()
	httpLogin.Body.Close()
	httpCfgResp := doJSONReq(t, httpH, http.MethodGet, "/api/admin/config", nil, nil, httpCookies)
	var httpCfgOut struct {
		Checklist []domain.SecurityCheckItem `json:"checklist"`
	}
	_ = json.NewDecoder(httpCfgResp.Body).Decode(&httpCfgOut)
	httpCfgResp.Body.Close()
	var httpsCheck *domain.SecurityCheckItem
	for i := range httpCfgOut.Checklist {
		if httpCfgOut.Checklist[i].ID == "https_public_url" {
			httpsCheck = &httpCfgOut.Checklist[i]
			break
		}
	}
	if httpsCheck == nil || httpsCheck.Status != "warn" || httpsCheck.Value != httpCfg.PublicURL || !strings.Contains(httpsCheck.Detail, "plain HTTP") || strings.Contains(httpsCheck.Detail, "unset") {
		t.Fatalf("expected plain-HTTP PUBLIC_URL checklist warning (not unset), got %+v", httpsCheck)
	}
}

func doJSONReqFromIP(t *testing.T, h http.Handler, remoteAddr, method, path string, body any, headers map[string]string, cookies []*http.Cookie) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, "http://cloud.local"+path, &buf)
	req.RemoteAddr = remoteAddr
	req.Header.Set("User-Agent", "FluentRead-Test-UA/2.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Result()
}

func TestAdminPhase2ZeroKnowledgeProofLockoutSessionsAndReason(t *testing.T) {
	const adminToken = "phase2-super-secret-admin-token-for-testing-777"
	ctx := context.Background()
	cfg := config.DefaultForEnv(config.EnvTest)
	cfg.AdminToken = adminToken
	cfg.PortalShowAdminLink = false
	cfg.SiteName = "FluentRead Phase2"
	cfg.DBDSN = t.TempDir() + "/admin-phase2.db"

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	m := mailer.NewStubMailer()
	authSvc := service.NewAuthService(cfg, st, m)
	vaultSvc := service.NewVaultService(cfg, st, authSvc)
	srv := httpapi.NewServer(cfg, st, authSvc, vaultSvc, nil)
	h := srv.Handler()
	csrf := map[string]string{"X-Requested-With": "FluentRead-Admin"}

	// 1. Public portal respects PortalShowAdminLink=false on both /api/public/info and /api/status.
	for _, p := range []string{"/api/public/info", "/api/status"} {
		resp := doJSONReq(t, h, http.MethodGet, p, nil, nil, nil)
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || out["show_admin_link"] != false {
			t.Fatalf("expected show_admin_link=false on %s, got status=%d body=%+v", p, resp.StatusCode, out)
		}
	}

	// 2. Brute-force lockout: 5 consecutive failures from same IP -> 429 lockout + admin_login_locked audit!
	const attackerAddr = "10.20.30.40:50001"
	for i := 1; i <= 4; i++ {
		r := doJSONReqFromIP(t, h, attackerAddr, http.MethodPost, "/api/admin/login", map[string]string{"token": "wrong-attempt"}, csrf, nil)
		r.Body.Close()
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i, r.StatusCode)
		}
	}
	fifth := doJSONReqFromIP(t, h, attackerAddr, http.MethodPost, "/api/admin/login", map[string]string{"token": "wrong-attempt"}, csrf, nil)
	fifth.Body.Close()
	if fifth.StatusCode != http.StatusTooManyRequests || fifth.Header.Get("Retry-After") == "" {
		t.Fatalf("5th consecutive failure must trigger 429 lockout with Retry-After, got status=%d retry=%q", fifth.StatusCode, fifth.Header.Get("Retry-After"))
	}
	// Even with the REAL token, locked IP stays blocked!
	sixth := doJSONReqFromIP(t, h, attackerAddr, http.MethodPost, "/api/admin/login", map[string]string{"token": adminToken}, csrf, nil)
	sixth.Body.Close()
	if sixth.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("locked IP must stay blocked even with valid token, got %d", sixth.StatusCode)
	}

	// Valid login from a clean IP succeeds and resets prior partial failures.
	const operatorAddr = "10.20.30.41:50002"
	partialFail := doJSONReqFromIP(t, h, operatorAddr, http.MethodPost, "/api/admin/login", map[string]string{"token": "wrong-once"}, csrf, nil)
	partialFail.Body.Close()
	if partialFail.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", partialFail.StatusCode)
	}

	loginSession := func(addr string) ([]*http.Cookie, string) {
		r := doJSONReqFromIP(t, h, addr, http.MethodPost, "/api/admin/login", map[string]string{"token": adminToken}, csrf, nil)
		var out struct {
			SessionID string `json:"session_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&out)
		cookies := r.Cookies()
		r.Body.Close()
		if r.StatusCode != http.StatusOK || len(cookies) == 0 || out.SessionID == "" {
			t.Fatalf("expected valid admin login from %s, got status=%d sid=%q", addr, r.StatusCode, out.SessionID)
		}
		return cookies, out.SessionID
	}

	c1, sid1 := loginSession(operatorAddr)
	c2, sid2 := loginSession("10.20.30.42:50003")
	c3, sid3 := loginSession("10.20.30.43:50004")

	// 3. Active Admin Sessions: list, revoke single, revoke others, revoke all.
	listSessResp := doJSONReqFromIP(t, h, operatorAddr, http.MethodGet, "/api/admin/sessions", nil, nil, c1)
	var listSess struct {
		Sessions []domain.AdminSessionInfo `json:"sessions"`
		Total    int                       `json:"total"`
	}
	_ = json.NewDecoder(listSessResp.Body).Decode(&listSess)
	listSessResp.Body.Close()
	if listSessResp.StatusCode != http.StatusOK || listSess.Total != 3 {
		t.Fatalf("expected 3 active admin sessions, got status=%d total=%d", listSessResp.StatusCode, listSess.Total)
	}
	currentMatches := 0
	for _, s := range listSess.Sessions {
		if s.IsCurrent && s.ID == sid1 {
			currentMatches++
		}
		if s.UserAgent == "" || s.IP == "" {
			t.Fatalf("expected IP and UserAgent on admin session, got %+v", s)
		}
	}
	if currentMatches != 1 {
		t.Fatalf("expected exactly 1 current session matching %s, got %+v", sid1, listSess.Sessions)
	}

	// Revoke single session sid2.
	revSingle := doJSONReqFromIP(t, h, operatorAddr, http.MethodDelete, "/api/admin/sessions/"+sid2, nil, csrf, c1)
	revSingle.Body.Close()
	if revSingle.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 revoking admin session %s, got %d", sid2, revSingle.StatusCode)
	}
	checkS2 := doJSONReq(t, h, http.MethodGet, "/api/admin/overview", nil, nil, c2)
	checkS2.Body.Close()
	if checkS2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked admin session s2 must get 401, got %d", checkS2.StatusCode)
	}

	// Revoke all OTHER sessions (should revoke sid3, keep sid1).
	revOthers := doJSONReqFromIP(t, h, operatorAddr, http.MethodDelete, "/api/admin/sessions", nil, csrf, c1)
	var revOthersOut struct {
		RevokedCount   int64 `json:"revoked_count"`
		IncludeCurrent bool  `json:"include_current"`
	}
	_ = json.NewDecoder(revOthers.Body).Decode(&revOthersOut)
	revOthers.Body.Close()
	if revOthers.StatusCode != http.StatusOK || revOthersOut.RevokedCount != 1 || revOthersOut.IncludeCurrent {
		t.Fatalf("expected 1 other session revoked, got status=%d out=%+v", revOthers.StatusCode, revOthersOut)
	}
	checkS3 := doJSONReq(t, h, http.MethodGet, "/api/admin/overview", nil, nil, c3)
	checkS3.Body.Close()
	if checkS3.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked admin session s3 (%s) must get 401, got %d", sid3, checkS3.StatusCode)
	}
	checkS1 := doJSONReq(t, h, http.MethodGet, "/api/admin/overview", nil, nil, c1)
	checkS1.Body.Close()
	if checkS1.StatusCode != http.StatusOK {
		t.Fatalf("current admin session s1 must remain active, got %d", checkS1.StatusCode)
	}

	// 4. Zero-Knowledge Security Regression: never expose wrapped_vmk, kdf_salt, iv_b64, or raw ciphertext in ANY /api/admin/* response!
	otpR := doJSONReq(t, h, http.MethodPost, "/v1/auth/otp/request", map[string]string{"email": "zkuser@example.com"}, nil, nil)
	otpR.Body.Close()
	sent, _ := m.LastFor("zkuser@example.com")
	verR := doJSONReq(t, h, http.MethodPost, "/v1/auth/otp/verify", map[string]string{
		"email": "zkuser@example.com", "code": sent.Code, "device_name": "Edge", "platform": "edge",
	}, nil, nil)
	var uAuth struct {
		User        struct{ ID string `json:"id"` } `json:"user"`
		AccessToken string                         `json:"access_token"`
	}
	_ = json.NewDecoder(verR.Body).Decode(&uAuth)
	verR.Body.Close()

	kdfSaltB64 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x1a}, 32))
	wrappedVMKIV := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x2b}, 12))
	wrappedVMKCT := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x3c}, 48))

	metaR := doJSONReq(t, h, http.MethodPut, "/v1/vault/meta", map[string]any{
		"format": "fluentread-vault-meta", "version": 1, "vault_id": "vault_zk_proof_01", "vault_version": 1, "key_wrap_version": 1,
		"kdf":         map[string]any{"alg": "pbkdf2-sha256", "iterations": 600000, "salt_b64": kdfSaltB64},
		"wrapped_vmk": map[string]any{"cipher": "AES-256-GCM", "iv_b64": wrappedVMKIV, "ciphertext_b64": wrappedVMKCT},
	}, map[string]string{"Authorization": "Bearer " + uAuth.AccessToken, "If-None-Match": "*"}, nil)
	metaR.Body.Close()
	if metaR.StatusCode != http.StatusCreated {
		t.Fatalf("init vault failed: %d", metaR.StatusCode)
	}

	rawCT := append([]byte{0xde, 0xad, 0xbe, 0xef}, bytes.Repeat([]byte{0x77}, 56)...)
	rawCT = append(rawCT, 0xca, 0xfe)
	slotCTB64 := base64.StdEncoding.EncodeToString(rawCT)
	hkdfSaltB64 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x4d}, 32))
	slotIVB64 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x5e}, 12))

	putSlot := func(rev int, ifMatch string) string {
		hdr := map[string]string{"Authorization": "Bearer " + uAuth.AccessToken, "X-Vault-Version": "1"}
		if ifMatch == "" {
			hdr["If-None-Match"] = "*"
		} else {
			hdr["If-Match"] = ifMatch
		}
		r := doJSONReq(t, h, http.MethodPut, "/v1/vault/slots/vocabulary", map[string]any{
			"format": "fluentread-e2ee-slot", "version": 1, "vault_id": "vault_zk_proof_01", "vault_version": 1,
			"slot": "vocabulary", "schema_version": 2, "revision": rev, "encoding": "gzip+json",
			"kdf_subkey": "hkdf-sha256", "kdf_info": "fluentread:slot:vocabulary",
			"hkdf_salt_b64": hkdfSaltB64, "cipher": "AES-256-GCM", "iv_b64": slotIVB64, "ciphertext_b64": slotCTB64,
		}, hdr, nil)
		etag := r.Header.Get("ETag")
		r.Body.Close()
		if r.StatusCode != http.StatusCreated && r.StatusCode != http.StatusOK {
			t.Fatalf("putSlot rev %d failed: %d", rev, r.StatusCode)
		}
		return etag
	}
	et1 := putSlot(1, "")
	_ = putSlot(2, et1)

	forbiddenSnippets := []string{
		"wrapped_vmk",
		"kdf_salt",
		"salt_b64",
		"ciphertext_b64",
		"iv_b64",
		kdfSaltB64,
		wrappedVMKIV,
		wrappedVMKCT,
		hkdfSaltB64,
		slotIVB64,
		slotCTB64,
	}
	adminEndpoints := []string{
		"/api/admin/users/" + uAuth.User.ID,
		"/api/admin/users",
		"/api/admin/overview",
		"/api/admin/storage",
		"/api/admin/audit?limit=100",
		"/api/admin/config",
	}
	var userDetailBody []byte
	for _, ep := range adminEndpoints {
		resp := doJSONReq(t, h, http.MethodGet, ep, nil, nil, c1)
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s failed: %d", ep, resp.StatusCode)
		}
		bodyStr := buf.String()
		if ep == "/api/admin/users/"+uAuth.User.ID {
			userDetailBody = buf.Bytes()
		}
		for _, bad := range forbiddenSnippets {
			if strings.Contains(bodyStr, bad) {
				t.Fatalf("SECURITY VIOLATION: %s leaked forbidden key/ciphertext material %q!", ep, bad)
			}
		}
	}

	var ud domain.AdminUserDetail
	if err := json.Unmarshal(userDetailBody, &ud); err != nil {
		t.Fatalf("unmarshal user detail: %v", err)
	}
	if len(ud.Slots) != 1 || len(ud.Snapshots) != 1 {
		t.Fatalf("expected 1 slot & 1 snapshot, got slots=%d snaps=%d", len(ud.Slots), len(ud.Snapshots))
	}
	wantFP := "deadbeef...cafe"
	if ud.Slots[0].SchemaVersion != 2 || ud.Slots[0].CipherFingerprint != wantFP || !ud.Slots[0].IsOpaqueCiphertext || len(ud.Slots[0].SHA256Prefix) != 12 {
		t.Fatalf("unexpected ZK slot metadata: %+v", ud.Slots[0])
	}
	if ud.Snapshots[0].SchemaVersion != 2 || ud.Snapshots[0].CipherFingerprint != wantFP || !ud.Snapshots[0].IsOpaqueCiphertext {
		t.Fatalf("unexpected ZK snapshot metadata: %+v", ud.Snapshots[0])
	}

	// 5. High-sensitivity audit trails & operator reason on suspend / unsuspend / vault reset / delete / backup / export.
	bkR := doJSONReqFromIP(t, h, operatorAddr, http.MethodGet, "/api/admin/maintenance/backup", nil, nil, c1)
	bkR.Body.Close()
	if bkR.StatusCode != http.StatusOK {
		t.Fatalf("backup failed: %d", bkR.StatusCode)
	}

	expR := doJSONReqFromIP(t, h, operatorAddr, http.MethodGet, "/api/admin/audit/export?format=csv&status=warn", nil, nil, c1)
	expR.Body.Close()
	if expR.StatusCode != http.StatusOK {
		t.Fatalf("audit export failed: %d", expR.StatusCode)
	}

	suspR := doJSONReqFromIP(t, h, operatorAddr, http.MethodPost, "/api/admin/users/"+uAuth.User.ID+"/suspend", map[string]string{
		"reason": "abuse ticket #42\nreported via support",
	}, csrf, c1)
	suspR.Body.Close()
	if suspR.StatusCode != http.StatusOK {
		t.Fatalf("POST /suspend failed: %d", suspR.StatusCode)
	}

	unsuspR := doJSONReqFromIP(t, h, operatorAddr, http.MethodPost, "/api/admin/users/"+uAuth.User.ID+"/unsuspend", map[string]string{
		"reason": "verified owner identity",
	}, csrf, c1)
	unsuspR.Body.Close()
	if unsuspR.StatusCode != http.StatusOK {
		t.Fatalf("POST /unsuspend failed: %d", unsuspR.StatusCode)
	}

	resetR := doJSONReqFromIP(t, h, operatorAddr, http.MethodPost, "/api/admin/users/"+uAuth.User.ID+"/vault/reset", map[string]string{
		"confirm_email": "zkuser@example.com",
		"reason":        "user lost passphrase",
	}, csrf, c1)
	resetR.Body.Close()
	if resetR.StatusCode != http.StatusOK {
		t.Fatalf("POST /vault/reset failed: %d", resetR.StatusCode)
	}

	delR := doJSONReqFromIP(t, h, operatorAddr, http.MethodDelete, "/api/admin/users/"+uAuth.User.ID, map[string]string{
		"reason": "GDPR erasure request #99",
	}, csrf, c1)
	delR.Body.Close()
	if delR.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE user with reason failed: %d", delR.StatusCode)
	}

	// Verify all required audit actions and operator reasons were recorded!
	auditR := doJSONReq(t, h, http.MethodGet, "/api/admin/audit?limit=100", nil, nil, c1)
	var auditRes struct {
		Entries []domain.AuditLogEntry `json:"entries"`
	}
	_ = json.NewDecoder(auditR.Body).Decode(&auditRes)
	auditR.Body.Close()

	found := map[string]string{}
	for _, e := range auditRes.Entries {
		found[e.Action] = e.Status + "|" + e.Detail
	}
	if !strings.HasPrefix(found["admin_login_locked"], "warn|") {
		t.Fatalf("expected admin_login_locked with warn status, got %q", found["admin_login_locked"])
	}
	if !strings.Contains(found["admin_backup_download"], "ip=10.20.30.41") {
		t.Fatalf("expected admin_backup_download with IP, got %q", found["admin_backup_download"])
	}
	if !strings.Contains(found["admin_audit_export"], "filters=status=warn") {
		t.Fatalf("expected admin_audit_export with filter summary, got %q", found["admin_audit_export"])
	}
	if !strings.Contains(found["admin_suspend_user"], "reason: abuse ticket #42 reported via support") {
		t.Fatalf("expected sanitized reason in admin_suspend_user, got %q", found["admin_suspend_user"])
	}
	if !strings.Contains(found["admin_unsuspend_user"], "reason: verified owner identity") {
		t.Fatalf("expected reason in admin_unsuspend_user, got %q", found["admin_unsuspend_user"])
	}
	if !strings.Contains(found["admin_reset_vault"], "reason: user lost passphrase") {
		t.Fatalf("expected reason in admin_reset_vault, got %q", found["admin_reset_vault"])
	}
	if !strings.Contains(found["admin_delete_user"], "reason: GDPR erasure request #99") {
		t.Fatalf("expected reason in admin_delete_user, got %q", found["admin_delete_user"])
	}
	if found["admin_session_revoke"] == "" || found["admin_sessions_revoke_others"] == "" {
		t.Fatalf("expected admin session revoke audit logs, got %+v", found)
	}

	// Revoke all including current session -> current session immediately invalidated!
	revAll := doJSONReqFromIP(t, h, operatorAddr, http.MethodDelete, "/api/admin/sessions?include_current=true", nil, csrf, c1)
	revAll.Body.Close()
	if revAll.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 revoking all sessions, got %d", revAll.StatusCode)
	}
	afterRevAll := doJSONReq(t, h, http.MethodGet, "/api/admin/overview", nil, nil, c1)
	afterRevAll.Body.Close()
	if afterRevAll.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after include_current=true revoke, got %d", afterRevAll.StatusCode)
	}
}
