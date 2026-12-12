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
	if len(cookies) == 0 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected HttpOnly SameSite=Strict session cookie, got %+v", cookies)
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

	// 6. Update Alice's custom quota to 2 MiB and verify /v1/vault/quota reflects it immediately!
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
