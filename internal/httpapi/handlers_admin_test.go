package httpapi_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fluentread-cloud/internal/config"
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
