package integration_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/httpapi"
	"fluentread-cloud/internal/mailer"
	"fluentread-cloud/internal/service"
	"fluentread-cloud/internal/store/sqlite"
)

type testHarness struct {
	t        *testing.T
	cfg      config.Config
	dbPath   string
	store    *sqlite.SQLiteStore
	handler  http.Handler
	mailer   *mailer.StubMailer
	authSvc  *service.AuthService
	vaultSvc *service.VaultService
	logBuf   *bytes.Buffer
	now      time.Time
}

func newTestHarness(t *testing.T, mutate func(*config.Config)) *testHarness {
	t.Helper()
	ctx := context.Background()
	cfg := config.DefaultForEnv(config.EnvTest)
	dbPath := filepath.Join(t.TempDir(), "test.db")
	cfg.DBDSN = dbPath
	if mutate != nil {
		mutate(&cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("invalid test config: %v", err)
	}

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	stub := mailer.NewStubMailer()
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	authSvc := service.NewAuthService(cfg, st, stub)
	vaultSvc := service.NewVaultService(cfg, st, authSvc)
	h := &testHarness{
		t:        t,
		cfg:      cfg,
		dbPath:   dbPath,
		store:    st,
		mailer:   stub,
		authSvc:  authSvc,
		vaultSvc: vaultSvc,
		logBuf:   &logBuf,
		now:      time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}
	authSvc.SetClock(func() time.Time { return h.now })
	vaultSvc.SetClock(func() time.Time { return h.now })

	apiSrv := httpapi.NewServer(cfg, st, authSvc, vaultSvc, logger)
	h.handler = apiSrv.Handler()
	return h
}

func (h *testHarness) doWithRemote(method, path, remoteAddr string, body []byte, headers map[string]string) (*http.Response, []byte) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, reader)
	req.RemoteAddr = remoteAddr
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("read resp: %v", err)
	}
	return resp, respBody
}

func (h *testHarness) do(method, path string, body []byte, headers map[string]string) (*http.Response, []byte) {
	return h.doWithRemote(method, path, "127.0.0.1:54321", body, headers)
}

func (h *testHarness) loginDevice(email, deviceName string) service.VerifyOTPResponse {
	h.t.Helper()
	reqBody, _ := json.Marshal(map[string]string{"email": email})
	resp, body := h.do(http.MethodPost, "/v1/auth/otp/request", reqBody, nil)
	if resp.StatusCode != http.StatusAccepted {
		h.t.Fatalf("otp request failed: status=%d body=%s", resp.StatusCode, string(body))
	}
	sent, ok := h.mailer.LastForPurpose(strings.ToLower(strings.TrimSpace(email)), domain.OTPPurposeLogin)
	if !ok {
		h.t.Fatalf("no login otp captured for %s", email)
	}

	verifyBody, _ := json.Marshal(map[string]string{
		"email":       email,
		"code":        sent.Code,
		"device_name": deviceName,
		"platform":    "chrome",
	})
	resp, body = h.do(http.MethodPost, "/v1/auth/otp/verify", verifyBody, nil)
	if resp.StatusCode != http.StatusOK {
		h.t.Fatalf("otp verify failed: status=%d body=%s", resp.StatusCode, string(body))
	}
	var out service.VerifyOTPResponse
	if err := json.Unmarshal(body, &out); err != nil {
		h.t.Fatalf("decode verify resp: %v", err)
	}
	return out
}

func (h *testHarness) login(email string) service.VerifyOTPResponse {
	return h.loginDevice(email, "MacBook Chrome")
}

func (h *testHarness) requestStepUpOTP(accessToken, email, purpose string) string {
	h.t.Helper()
	reqBody, _ := json.Marshal(map[string]string{"purpose": purpose})
	resp, body := h.do(http.MethodPost, "/v1/auth/step-up/request", reqBody, map[string]string{
		"Authorization": "Bearer " + accessToken,
	})
	if resp.StatusCode != http.StatusAccepted {
		h.t.Fatalf("step-up otp request (%s) failed: status=%d body=%s", purpose, resp.StatusCode, string(body))
	}
	sent, ok := h.mailer.LastForPurpose(strings.ToLower(strings.TrimSpace(email)), purpose)
	if !ok {
		h.t.Fatalf("no step-up otp captured for %s (%s)", email, purpose)
	}
	return sent.Code
}

func sampleVaultMeta(vaultID string, vv, kwv int) []byte {
	salt := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 32))
	iv := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 12))
	ct := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 48))
	b, _ := json.Marshal(domain.VaultMetaPutRequest{
		Format:         domain.VaultMetaFormat,
		Version:        1,
		VaultID:        vaultID,
		VaultVersion:   vv,
		KeyWrapVersion: kwv,
		KDF: domain.VaultKDFParams{
			Alg:        "pbkdf2-sha256",
			Iterations: 600000,
			SaltB64:    salt,
		},
		WrappedVMK: domain.WrappedVMK{
			Cipher:        "AES-256-GCM",
			IVB64:         iv,
			CiphertextB64: ct,
		},
	})
	return b
}

func sampleSlotEnvelope(vaultID, slot string, vv, rev int, ctLen int, fill byte) []byte {
	if ctLen < 16 {
		ctLen = 16
	}
	salt := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x44}, 32))
	iv := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x55}, 12))
	ct := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, ctLen))
	enc := "gzip+json"
	if slot == "settings" {
		enc = "json"
	}
	b, _ := json.Marshal(domain.EncryptedSlotEnvelope{
		Format:        domain.VaultSlotFormat,
		Version:       1,
		VaultID:       vaultID,
		VaultVersion:  vv,
		Slot:          slot,
		SchemaVersion: 1,
		Revision:      rev,
		Encoding:      enc,
		KDFSubkey:     "hkdf-sha256",
		HKDFSaltB64:   salt,
		Cipher:        "AES-256-GCM",
		IVB64:         iv,
		CiphertextB64: ct,
	})
	return b
}

func parseErrCode(t *testing.T, body []byte) (string, map[string]any) {
	t.Helper()
	var env struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("unmarshal error body %q: %v", string(body), err)
	}
	return env.Error.Code, env.Error.Details
}

func TestHealthSecurityHeadersAndCORS(t *testing.T) {
	h := newTestHarness(t, nil)

	resp, body := h.do(http.MethodGet, "/healthz", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"env":"test"`) {
		t.Fatalf("unexpected /healthz: %d %s", resp.StatusCode, string(body))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing security headers on /healthz: %+v", resp.Header)
	}
	if resp.Header.Get("Vary") != "Origin" {
		t.Fatalf("expected Vary: Origin even without Origin header, got %q", resp.Header.Get("Vary"))
	}

	resp, body = h.do(http.MethodGet, "/readyz", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ready"`) {
		t.Fatalf("unexpected /readyz: %d %s", resp.StatusCode, string(body))
	}

	// Verify /v1/* routes emit Cache-Control: no-store and Pragma: no-cache.
	resp, _ = h.do(http.MethodGet, "/v1/vault/meta", nil, nil)
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Pragma") != "no-cache" {
		t.Fatalf("missing anti-cache headers on /v1/*: Cache-Control=%q Pragma=%q",
			resp.Header.Get("Cache-Control"), resp.Header.Get("Pragma"))
	}

	// Extension origin preflight in test mode.
	resp, _ = h.do(http.MethodOptions, "/v1/vault/meta", nil, map[string]string{
		"Origin": "chrome-extension://abcdefghijklmnop",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 for preflight, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "chrome-extension://abcdefghijklmnop" {
		t.Fatalf("expected CORS allow origin, got %q", got)
	}

	// Prod mode: verify Strict-Transport-Security and strict CORS rejection of evil origins.
	hProd := newTestHarness(t, func(cfg *config.Config) {
		cfg.Env = config.EnvProd
		cfg.JWTSecret = strings.Repeat("s", 32)
		cfg.OTPPepper = strings.Repeat("p", 32)
		cfg.MailerMode = "resend"
		cfg.MailerAPIKey = "re_test_prod"
		cfg.CORSOrigins = []string{"https://app.fluentread.app", "chrome-extension://abcdefghijklmnopabcdefghijklmnop"}
	})
	resp, _ = hProd.do(http.MethodGet, "/v1/vault/meta", nil, map[string]string{
		"Origin": "https://app.fluentread.app.evil.com",
	})
	if got := resp.Header.Get("Strict-Transport-Security"); !strings.Contains(got, "max-age=63072000") {
		t.Fatalf("expected HSTS header in prod, got %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("evil prefix-bypass origin must NOT receive ACAO in prod, got %q", got)
	}
	if resp.Header.Get("Vary") != "Origin" {
		t.Fatalf("expected Vary: Origin on rejected CORS request")
	}
}

func TestFullVaultLifecycleSlotsConflictIdempotencyHardeningAndZeroKnowledgeLogs(t *testing.T) {
	h := newTestHarness(t, nil)

	// Verify SQLite file permissions are strictly 0600!
	fi, err := os.Stat(h.dbPath)
	if err != nil {
		t.Fatalf("stat db file: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected SQLite DB file mode 0600, got %04o", perm)
	}

	login := h.login("sync@example.com")
	if login.HasVault {
		t.Fatal("new user should have has_vault=false")
	}

	authHeader := map[string]string{"Authorization": "Bearer " + login.AccessToken}

	// 1. GET /v1/vault/meta before init -> 404 VAULT_NOT_INITIALIZED with next_vault_version=1.
	resp, body := h.do(http.MethodGet, "/v1/vault/meta", nil, authHeader)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("want 404 before init, got %d %s", resp.StatusCode, string(body))
	}
	code, details := parseErrCode(t, body)
	if code != domain.ErrCodeVaultNotInitialized || details["next_vault_version"] != float64(1) {
		t.Fatalf("unexpected meta 404: code=%s details=%v", code, details)
	}

	// 2. PUT /v1/vault/meta init -> 201 with ETag "vv-1-kw-1".
	vaultID := "550e8400-e29b-41d4-a716-446655440000"
	resp, body = h.do(http.MethodPut, "/v1/vault/meta", sampleVaultMeta(vaultID, 1, 1), map[string]string{
		"Authorization": "Bearer " + login.AccessToken,
		"If-None-Match": "*",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("vault init want 201, got %d %s", resp.StatusCode, string(body))
	}
	if etag := resp.Header.Get("ETag"); etag != `"vv-1-kw-1"` {
		t.Fatalf("want ETag \"vv-1-kw-1\", got %q", etag)
	}

	// 3. Key re-wrap PUT /v1/vault/meta with If-Match -> 200 with ETag "vv-1-kw-2".
	resp, body = h.do(http.MethodPut, "/v1/vault/meta", sampleVaultMeta(vaultID, 1, 2), map[string]string{
		"Authorization": "Bearer " + login.AccessToken,
		"If-Match":      `"vv-1-kw-1"`,
	})
	if resp.StatusCode != http.StatusOK || resp.Header.Get("ETag") != `"vv-1-kw-2"` {
		t.Fatalf("key re-wrap failed: %d etag=%q body=%s", resp.StatusCode, resp.Header.Get("ETag"), string(body))
	}

	// 4a. Invalid Idempotency-Key rejected with 400.
	envR1 := sampleSlotEnvelope(vaultID, "settings", 1, 1, 64, 0xaa)
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/settings", envR1, map[string]string{
		"Authorization":   "Bearer " + login.AccessToken,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
		"Idempotency-Key": strings.Repeat("a", 129),
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized Idempotency-Key want 400, got %d %s", resp.StatusCode, string(body))
	}

	// 4b. PUT slot settings (create) with valid Idempotency-Key -> 201.
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/settings", envR1, map[string]string{
		"Authorization":   "Bearer " + login.AccessToken,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
		"Idempotency-Key": "idem-settings-1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("slot create want 201, got %d %s", resp.StatusCode, string(body))
	}
	etagR1 := resp.Header.Get("ETag")

	// 4c. Exact idempotent retry returns exact same 201 + ETag.
	resp, body2 := h.do(http.MethodPut, "/v1/vault/slots/settings", envR1, map[string]string{
		"Authorization":   "Bearer " + login.AccessToken,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
		"Idempotency-Key": "idem-settings-1",
	})
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("ETag") != etagR1 || !bytes.Equal(bytes.TrimSpace(body), bytes.TrimSpace(body2)) {
		t.Fatalf("idempotency replay mismatch: status=%d etag=%q", resp.StatusCode, resp.Header.Get("ETag"))
	}

	// 4d. Reusing SAME Idempotency-Key with DIFFERENT payload MUST return 409 IDEMPOTENCY_CONFLICT!
	envR1Different := sampleSlotEnvelope(vaultID, "settings", 1, 1, 64, 0xcc)
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/settings", envR1Different, map[string]string{
		"Authorization":   "Bearer " + login.AccessToken,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
		"Idempotency-Key": "idem-settings-1",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("idempotency mismatch want 409, got %d %s", resp.StatusCode, string(body))
	}
	code, _ = parseErrCode(t, body)
	if code != domain.ErrCodeIdempotencyConflict {
		t.Fatalf("expected IDEMPOTENCY_CONFLICT, got %s", code)
	}

	// 5. GET slot settings returns canonical JSON; If-None-Match returns 304.
	resp, gotBody := h.do(http.MethodGet, "/v1/vault/slots/settings", nil, authHeader)
	if resp.StatusCode != http.StatusOK || !bytes.Equal(gotBody, envR1) {
		t.Fatalf("GET slot mismatch: status=%d len=%d", resp.StatusCode, len(gotBody))
	}
	resp, gotBody = h.do(http.MethodGet, "/v1/vault/slots/settings", nil, map[string]string{
		"Authorization": "Bearer " + login.AccessToken,
		"If-None-Match": etagR1,
	})
	if resp.StatusCode != http.StatusNotModified || len(gotBody) != 0 {
		t.Fatalf("expected 304 Not Modified, got %d len=%d", resp.StatusCode, len(gotBody))
	}

	// 6. Update rev 1 -> rev 2.
	envR2 := sampleSlotEnvelope(vaultID, "settings", 1, 2, 64, 0xbb)
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/settings", envR2, map[string]string{
		"Authorization":   "Bearer " + login.AccessToken,
		"If-Match":        etagR1,
		"X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Vault-Revision") != "2" {
		t.Fatalf("update rev 2 failed: %d %s", resp.StatusCode, string(body))
	}
	etagR2 := resp.Header.Get("ETag")

	// 7. DELETE slot with If-Match -> 204 AND purges slot idempotency keys so reusing "idem-settings-1" creates cleanly!
	resp, _ = h.do(http.MethodDelete, "/v1/vault/slots/settings", nil, map[string]string{
		"Authorization": "Bearer " + login.AccessToken,
		"If-Match":      etagR2,
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on delete, got %d", resp.StatusCode)
	}
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/settings", envR1Different, map[string]string{
		"Authorization":   "Bearer " + login.AccessToken,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
		"Idempotency-Key": "idem-settings-1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected reused Idempotency-Key after DELETE slot to perform fresh write (201), got %d %s", resp.StatusCode, string(body))
	}

	// 8. Logout immediately invalidates access token.
	resp, _ = h.do(http.MethodPost, "/v1/auth/logout", nil, authHeader)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on logout, got %d", resp.StatusCode)
	}
	resp, _ = h.do(http.MethodGet, "/v1/vault/meta", nil, authHeader)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", resp.StatusCode)
	}

	// 9. Verify zero-knowledge logging: access logs must NEVER contain tokens or Authorization.
	logs := h.logBuf.String()
	if strings.Contains(logs, login.AccessToken) || strings.Contains(logs, login.RefreshToken) || strings.Contains(logs, "Authorization") {
		t.Fatalf("sensitive auth material leaked into logs: %s", logs)
	}
}

func TestVaultResetRequiresStepUpOTPRevokesOtherSessionsAndAlerts(t *testing.T) {
	h := newTestHarness(t, nil)
	login1 := h.loginDevice("reset@example.com", "Device One")
	login2 := h.loginDevice("reset@example.com", "Device Two")
	auth1 := "Bearer " + login1.AccessToken
	auth2 := "Bearer " + login2.AccessToken
	vaultID1 := "770e8400-e29b-41d4-a716-446655440000"

	// Init v1 + upload a slot.
	resp, _ := h.do(http.MethodPut, "/v1/vault/meta", sampleVaultMeta(vaultID1, 1, 1), map[string]string{
		"Authorization": auth1,
		"If-None-Match": "*",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("init v1 failed: %d", resp.StatusCode)
	}
	resp, _ = h.do(http.MethodPut, "/v1/vault/slots/settings", sampleSlotEnvelope(vaultID1, "settings", 1, 1, 64, 0x11), map[string]string{
		"Authorization":   auth1,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put v1 slot failed: %d", resp.StatusCode)
	}

	// Reset WITHOUT otp_code MUST fail with 401 INVALID_OTP!
	badResetBody, _ := json.Marshal(map[string]any{
		"confirm":                "RESET_VAULT",
		"expected_vault_version": 1,
	})
	resp, body := h.do(http.MethodPost, "/v1/vault/reset", badResetBody, map[string]string{"Authorization": auth1})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reset without step-up OTP want 401, got %d %s", resp.StatusCode, string(body))
	}

	// Request vault_reset step-up OTP via POST /v1/auth/step-up/request.
	otpCode := h.requestStepUpOTP(login1.AccessToken, "reset@example.com", domain.OTPPurposeVaultReset)

	// Reset vault with valid step-up OTP -> 200 {"next_vault_version": 2}.
	resetBody, _ := json.Marshal(map[string]any{
		"confirm":                "RESET_VAULT",
		"expected_vault_version": 1,
		"otp_code":               otpCode,
	})
	resp, body = h.do(http.MethodPost, "/v1/vault/reset", resetBody, map[string]string{"Authorization": auth1})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"next_vault_version":2`) {
		t.Fatalf("reset with step-up OTP failed: %d %s", resp.StatusCode, string(body))
	}

	// Verify OTHER session (Device Two) was immediately revoked, while Device One remains active!
	resp, _ = h.do(http.MethodGet, "/v1/vault/quota", nil, map[string]string{"Authorization": auth2})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected Device Two session to be revoked by vault reset, got %d", resp.StatusCode)
	}
	resp, body = h.do(http.MethodGet, "/v1/vault/quota", nil, map[string]string{"Authorization": auth1})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected Device One session to remain active, got %d %s", resp.StatusCode, string(body))
	}
	var quota domain.QuotaStatus
	if err := json.Unmarshal(body, &quota); err != nil {
		t.Fatalf("decode quota: %v", err)
	}
	if quota.MaxStorageBytes != 1048576 || quota.MaxPayloadBytes != 1048576 {
		t.Fatalf("expected default 1 MiB quota limits (1048576/1048576), got %+v", quota)
	}

	// Verify security alert email was triggered!
	alert, ok := h.mailer.LastAlertFor("reset@example.com")
	if !ok || alert.Event != "vault_reset" {
		t.Fatalf("expected vault_reset security alert email, got ok=%v alert=%+v", ok, alert)
	}

	// Stale device sending old X-Vault-Version: 1 MUST receive 409 VAULT_VERSION_MISMATCH!
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/settings", sampleSlotEnvelope(vaultID1, "settings", 1, 2, 64, 0x22), map[string]string{
		"Authorization":   auth1,
		"If-Match":        `"v1-r1"`,
		"X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for stale device after reset, got %d %s", resp.StatusCode, string(body))
	}
	code, _ := parseErrCode(t, body)
	if code != domain.ErrCodeVaultVersionMismatch {
		t.Fatalf("expected VAULT_VERSION_MISMATCH, got %s", code)
	}
}

func TestSelfServeAccountDeletionErasesAllTablesIncludingOTPChallenges(t *testing.T) {
	h := newTestHarness(t, nil)
	email := "erase-me@example.com"
	login := h.login(email)
	auth := "Bearer " + login.AccessToken
	vaultID := "990e8400-e29b-41d4-a716-446655440000"

	// Populate vault_meta, vault_blobs, vault_snapshots, usage_quotas, idempotency_keys.
	resp, _ := h.do(http.MethodPut, "/v1/vault/meta", sampleVaultMeta(vaultID, 1, 1), map[string]string{
		"Authorization": auth,
		"If-None-Match": "*",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("init meta: %d", resp.StatusCode)
	}
	resp, _ = h.do(http.MethodPut, "/v1/vault/slots/settings", sampleSlotEnvelope(vaultID, "settings", 1, 1, 64, 0x11), map[string]string{
		"Authorization":   auth,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
		"Idempotency-Key": "erase-idem-1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put rev 1: %d", resp.StatusCode)
	}
	etag1 := resp.Header.Get("ETag")
	resp, _ = h.do(http.MethodPut, "/v1/vault/slots/settings", sampleSlotEnvelope(vaultID, "settings", 1, 2, 64, 0x22), map[string]string{
		"Authorization":   auth,
		"If-Match":        etag1,
		"X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put rev 2: %d", resp.StatusCode)
	}

	// Wrong confirm token rejected with 400.
	badDel, _ := json.Marshal(map[string]string{"confirm": "WRONG", "otp_code": "123456"})
	resp, _ = h.do(http.MethodDelete, "/v1/account", badDel, map[string]string{"Authorization": auth})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong confirm, got %d", resp.StatusCode)
	}

	// Request account_delete step-up OTP and delete account -> 204!
	otpCode := h.requestStepUpOTP(login.AccessToken, email, domain.OTPPurposeAccountDelete)
	delBody, _ := json.Marshal(map[string]string{"confirm": "DELETE_ACCOUNT", "otp_code": otpCode})
	resp, body := h.do(http.MethodDelete, "/v1/account", delBody, map[string]string{"Authorization": auth})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/account want 204, got %d %s", resp.StatusCode, string(body))
	}

	// Access token and refresh token must immediately fail with 401.
	resp, _ = h.do(http.MethodGet, "/v1/vault/quota", nil, map[string]string{"Authorization": auth})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after account deletion, got %d", resp.StatusCode)
	}
	refBody, _ := json.Marshal(map[string]string{"refresh_token": login.RefreshToken})
	resp, _ = h.do(http.MethodPost, "/v1/auth/refresh", refBody, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected refresh 401 after account deletion, got %d", resp.StatusCode)
	}

	// Verify EVERY table in SQLite has 0 remaining rows for this user/email!
	rawDB, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	defer rawDB.Close()

	tables := []struct {
		query string
		arg   string
	}{
		{"SELECT COUNT(*) FROM users WHERE id = ?", login.User.ID},
		{"SELECT COUNT(*) FROM sessions WHERE user_id = ?", login.User.ID},
		{"SELECT COUNT(*) FROM refresh_tokens WHERE user_id = ?", login.User.ID},
		{"SELECT COUNT(*) FROM vault_meta WHERE user_id = ?", login.User.ID},
		{"SELECT COUNT(*) FROM vault_blobs WHERE user_id = ?", login.User.ID},
		{"SELECT COUNT(*) FROM vault_snapshots WHERE user_id = ?", login.User.ID},
		{"SELECT COUNT(*) FROM usage_quotas WHERE user_id = ?", login.User.ID},
		{"SELECT COUNT(*) FROM idempotency_keys WHERE user_id = ?", login.User.ID},
		{"SELECT COUNT(*) FROM otp_challenges WHERE email = ?", email},
	}
	for _, tc := range tables {
		var cnt int
		if err := rawDB.QueryRow(tc.query, tc.arg).Scan(&cnt); err != nil {
			t.Fatalf("count query %q: %v", tc.query, err)
		}
		if cnt != 0 {
			t.Fatalf("expected 0 rows for %q after DELETE /v1/account, found %d", tc.query, cnt)
		}
	}
}

func TestSessionsListAndLogoutAll(t *testing.T) {
	h := newTestHarness(t, nil)
	s1 := h.loginDevice("sessions@example.com", "Work Laptop")
	s2 := h.loginDevice("sessions@example.com", "Home Desktop")

	resp, body := h.do(http.MethodGet, "/v1/auth/sessions", nil, map[string]string{
		"Authorization": "Bearer " + s1.AccessToken,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/auth/sessions failed: %d %s", resp.StatusCode, string(body))
	}
	var listResp service.SessionsResponse
	if err := json.Unmarshal(body, &listResp); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	if len(listResp.Sessions) != 2 {
		t.Fatalf("expected 2 active sessions, got %d", len(listResp.Sessions))
	}
	currentCount := 0
	for _, sess := range listResp.Sessions {
		if sess.Current && sess.ID == s1.SessionID {
			currentCount++
		}
	}
	if currentCount != 1 {
		t.Fatalf("expected exactly 1 session marked current matching s1, got %+v", listResp.Sessions)
	}

	// POST /v1/auth/logout-all revokes BOTH s1 and s2!
	resp, _ = h.do(http.MethodPost, "/v1/auth/logout-all", nil, map[string]string{
		"Authorization": "Bearer " + s1.AccessToken,
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("POST /v1/auth/logout-all want 204, got %d", resp.StatusCode)
	}
	for _, tok := range []string{s1.AccessToken, s2.AccessToken} {
		resp, _ = h.do(http.MethodGet, "/v1/vault/quota", nil, map[string]string{"Authorization": "Bearer " + tok})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 after logout-all, got %d", resp.StatusCode)
		}
	}
}

func TestGCJanitorPurgeExpiredAndGraceScrub(t *testing.T) {
	h := newTestHarness(t, nil)
	login := h.login("gc@example.com")
	auth := "Bearer " + login.AccessToken
	vaultID := "aa0e8400-e29b-41d4-a716-446655440000"

	// Create vault + slot with idempotency key.
	resp, _ := h.do(http.MethodPut, "/v1/vault/meta", sampleVaultMeta(vaultID, 1, 1), map[string]string{
		"Authorization": auth,
		"If-None-Match": "*",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("init meta: %d", resp.StatusCode)
	}
	resp, _ = h.do(http.MethodPut, "/v1/vault/slots/settings", sampleSlotEnvelope(vaultID, "settings", 1, 1, 64, 0x01), map[string]string{
		"Authorization":   auth,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
		"Idempotency-Key": "gc-idem-1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put slot: %d", resp.StatusCode)
	}

	// Rotate refresh token so old token holds encrypted grace_next_token_enc.
	refBody, _ := json.Marshal(map[string]string{"refresh_token": login.RefreshToken})
	resp, _ = h.do(http.MethodPost, "/v1/auth/refresh", refBody, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("refresh failed: %d", resp.StatusCode)
	}

	// 1. After 30 seconds (>15s grace window), PurgeExpired immediately scrubs grace_next_token_enc!
	stats1, err := h.store.PurgeExpired(context.Background(), h.now.Add(30*time.Second))
	if err != nil {
		t.Fatalf("PurgeExpired (+30s): %v", err)
	}
	if stats1.GraceTokensScrubbed != 1 {
		t.Fatalf("expected 1 expired grace ciphertext scrubbed, got %+v", stats1)
	}

	// 2. Revoke session, then advance 8 days -> PurgeExpired deletes consumed OTP (>24h),
	//    expired idempotency_key (>24h), and revoked session & refresh tokens (>7d)!
	resp, _ = h.do(http.MethodPost, "/v1/auth/logout", nil, map[string]string{"Authorization": auth})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: %d", resp.StatusCode)
	}

	stats2, err := h.store.PurgeExpired(context.Background(), h.now.Add(8*24*time.Hour))
	if err != nil {
		t.Fatalf("PurgeExpired (+8d): %v", err)
	}
	if stats2.OTPChallengesDeleted < 1 || stats2.IdempotencyKeysDeleted < 1 || stats2.RefreshTokensDeleted < 1 || stats2.SessionsDeleted < 1 {
		t.Fatalf("expected GC janitor to purge all expired categories, got %+v", stats2)
	}
}

func TestAtomicQuotaSmartSnapshotAutoPrune507AndPayload413(t *testing.T) {
	h := newTestHarness(t, func(cfg *config.Config) {
		cfg.MaxUserStorageBytes = 3200
		cfg.MaxPayloadBytes = 2000
		cfg.MaxSnapshotsPerSlot = 5
	})
	login := h.login("quota@example.com")
	auth := "Bearer " + login.AccessToken
	vaultID := "660e8400-e29b-41d4-a716-446655440000"

	resp, _ := h.do(http.MethodPut, "/v1/vault/meta", sampleVaultMeta(vaultID, 1, 1), map[string]string{
		"Authorization": auth,
		"If-None-Match": "*",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("init meta failed: %d", resp.StatusCode)
	}

	// 1. Exceed MAX_PAYLOAD_BYTES (2000B) -> 413 PAYLOAD_TOO_LARGE.
	tooBig := sampleSlotEnvelope(vaultID, "vocabulary", 1, 1, 1800, 0x01)
	resp, body := h.do(http.MethodPut, "/v1/vault/slots/vocabulary", tooBig, map[string]string{
		"Authorization":   auth,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d %s", resp.StatusCode, string(body))
	}

	// 2. Write 3 revisions of settings (~900B each -> 1 active + 2 archived = ~2700B < 3200B).
	var etag string
	for rev := 1; rev <= 3; rev++ {
		env := sampleSlotEnvelope(vaultID, "settings", 1, rev, 450, byte(rev))
		hdrs := map[string]string{
			"Authorization":   auth,
			"X-Vault-Version": "1",
		}
		if rev == 1 {
			hdrs["If-None-Match"] = "*"
		} else {
			hdrs["If-Match"] = etag
		}
		resp, body = h.do(http.MethodPut, "/v1/vault/slots/settings", env, hdrs)
		if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
			t.Fatalf("settings rev %d failed: %d %s", rev, resp.StatusCode, string(body))
		}
		etag = resp.Header.Get("ETag")
	}

	// 3. Auto-prune oldest snapshots across slots so vocabulary write succeeds.
	vocabEnv := sampleSlotEnvelope(vaultID, "vocabulary", 1, 1, 650, 0xaa)
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/vocabulary", vocabEnv, map[string]string{
		"Authorization":   auth,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected smart snapshot auto-prune to let vocabulary write succeed, got %d %s", resp.StatusCode, string(body))
	}
	var putResp domain.SlotPutResponse
	_ = json.Unmarshal(body, &putResp)
	if putResp.Quota.TotalBytes > 3200 || putResp.Quota.SnapshotCount >= 2 {
		t.Fatalf("expected oldest snapshots pruned and total <= 3200, got %+v", putResp.Quota)
	}

	// 4. Active blobs exceed max storage -> rollback and return 507 QUOTA_EXCEEDED.
	corrEnv := sampleSlotEnvelope(vaultID, "corrections", 1, 1, 900, 0xbb)
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/corrections", corrEnv, map[string]string{
		"Authorization":   auth,
		"If-None-Match":   "*",
		"X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusInsufficientStorage {
		t.Fatalf("expected 507 QUOTA_EXCEEDED, got %d %s", resp.StatusCode, string(body))
	}
}

func TestRateLimitingTrustedProxiesAuthIPAndSyncUser(t *testing.T) {
	// Configure TRUSTED_PROXIES so reverse-proxy clients are isolated by XFF rightmost untrusted IP!
	h := newTestHarness(t, func(cfg *config.Config) {
		cfg.TrustedProxies = []string{"127.0.0.1/32", "10.0.0.0/8"}
		cfg.RateLimitAuthIPRPM = 2
		cfg.RateLimitSyncUserRPM = 2
	})

	// Client A (203.0.113.10) behind reverse proxy 127.0.0.1 exhausts burst=2 -> 3rd gets 429.
	for i := 1; i <= 3; i++ {
		reqBody, _ := json.Marshal(map[string]string{"email": "rla" + strconv.Itoa(i) + "@example.com"})
		resp, body := h.doWithRemote(http.MethodPost, "/v1/auth/otp/request", "127.0.0.1:50000", reqBody, map[string]string{
			"X-Forwarded-For": "1.2.3.4, 203.0.113.10, 10.0.0.2",
		})
		if i <= 2 && resp.StatusCode != http.StatusAccepted {
			t.Fatalf("client A req %d expected 202, got %d %s", i, resp.StatusCode, string(body))
		}
		if i == 3 {
			if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
				t.Fatalf("client A req 3 expected 429 with Retry-After, got %d %s", resp.StatusCode, string(body))
			}
		}
	}

	// Client B (203.0.113.20) behind the SAME reverse proxy IP MUST NOT be locked out!
	reqBodyB, _ := json.Marshal(map[string]string{"email": "rlb1@example.com"})
	resp, body := h.doWithRemote(http.MethodPost, "/v1/auth/otp/request", "127.0.0.1:50001", reqBodyB, map[string]string{
		"X-Forwarded-For": "203.0.113.20",
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("client B behind trusted proxy should NOT be rate-limited by client A, got %d %s", resp.StatusCode, string(body))
	}

	// Two IPv6 hosts in the SAME /64 share one bucket -> 3rd request from different host in same /64 gets 429!
	for i := 1; i <= 3; i++ {
		reqBody6, _ := json.Marshal(map[string]string{"email": "rlv6-" + strconv.Itoa(i) + "@example.com"})
		resp, _ := h.doWithRemote(http.MethodPost, "/v1/auth/otp/request", "127.0.0.1:50002", reqBody6, map[string]string{
			"X-Forwarded-For": "2001:db8:cafe:babe::" + strconv.Itoa(i),
		})
		if i <= 2 && resp.StatusCode != http.StatusAccepted {
			t.Fatalf("IPv6 req %d expected 202, got %d", i, resp.StatusCode)
		}
		if i == 3 && resp.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("IPv6 req 3 from same /64 expected 429, got %d", resp.StatusCode)
		}
	}

	// Sync user rate limit (including /v1/auth/logout throttling).
	h2 := newTestHarness(t, func(cfg *config.Config) {
		cfg.RateLimitAuthIPRPM = 100
		cfg.RateLimitSyncUserRPM = 2
	})
	login := h2.login("sync-rl@example.com")
	authHeader := map[string]string{"Authorization": "Bearer " + login.AccessToken}

	for i := 1; i <= 2; i++ {
		resp, _ := h2.do(http.MethodGet, "/v1/vault/quota", nil, authHeader)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("sync req %d expected 200, got %d", i, resp.StatusCode)
		}
	}
	// 3rd call (even /v1/auth/logout) is throttled by user sync limiter -> 429!
	resp, _ = h2.do(http.MethodPost, "/v1/auth/logout", nil, authHeader)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected /v1/auth/logout to be throttled (429), got %d", resp.StatusCode)
	}
}

func TestInstanceStorageCapMaxSlotsReasonAndFixedWidthTimestampOrdering(t *testing.T) {
	// 1. MaxSlotsPerUser returns 507 QUOTA_EXCEEDED with details.reason == "max_slots_reached".
	h := newTestHarness(t, func(cfg *config.Config) {
		cfg.MaxSlotsPerUser = 1
		cfg.MaxTotalStorageBytes = 1200
		cfg.MaxUserStorageBytes = 10000
	})
	login := h.login("cap@example.com")
	auth := "Bearer " + login.AccessToken
	vaultID := "880e8400-e29b-41d4-a716-446655440000"

	resp, _ := h.do(http.MethodPut, "/v1/vault/meta", sampleVaultMeta(vaultID, 1, 1), map[string]string{
		"Authorization": auth, "If-None-Match": "*",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("init meta: %d", resp.StatusCode)
	}

	// First slot succeeds (~400B < 1200B).
	resp, body := h.do(http.MethodPut, "/v1/vault/slots/settings", sampleSlotEnvelope(vaultID, "settings", 1, 1, 64, 0x11), map[string]string{
		"Authorization": auth, "If-None-Match": "*", "X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("slot 1 failed: %d %s", resp.StatusCode, string(body))
	}

	// Second slot hits MaxSlotsPerUser=1 -> 507 QUOTA_EXCEEDED with reason="max_slots_reached".
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/vocabulary", sampleSlotEnvelope(vaultID, "vocabulary", 1, 1, 64, 0x22), map[string]string{
		"Authorization": auth, "If-None-Match": "*", "X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusInsufficientStorage {
		t.Fatalf("expected 507 max_slots_reached, got %d %s", resp.StatusCode, string(body))
	}
	code, details := parseErrCode(t, body)
	if code != domain.ErrCodeQuotaExceeded || details["reason"] != "max_slots_reached" {
		t.Fatalf("expected QUOTA_EXCEEDED with reason=max_slots_reached, got code=%s details=%v", code, details)
	}

	// Second user pushes global storage over MaxTotalStorageBytes=1200 -> 507 INSTANCE_STORAGE_FULL!
	login2 := h.login("cap2@example.com")
	auth2 := "Bearer " + login2.AccessToken
	vaultID2 := "880e8400-e29b-41d4-a716-446655440002"
	resp, _ = h.do(http.MethodPut, "/v1/vault/meta", sampleVaultMeta(vaultID2, 1, 1), map[string]string{
		"Authorization": auth2, "If-None-Match": "*",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("init meta 2: %d", resp.StatusCode)
	}
	resp, body = h.do(http.MethodPut, "/v1/vault/slots/settings", sampleSlotEnvelope(vaultID2, "settings", 1, 1, 800, 0x33), map[string]string{
		"Authorization": auth2, "If-None-Match": "*", "X-Vault-Version": "1",
	})
	if resp.StatusCode != http.StatusInsufficientStorage {
		t.Fatalf("expected 507 INSTANCE_STORAGE_FULL, got %d %s", resp.StatusCode, string(body))
	}
	code, _ = parseErrCode(t, body)
	if code != domain.ErrCodeInstanceStorageFull {
		t.Fatalf("expected INSTANCE_STORAGE_FULL, got %s", code)
	}

	// 2. Verify fixed-width timestamps in SQLite (whole-second timestamp sorts BEFORE sub-second timestamp!).
	h.now = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	_ = h.store.RecordAuditLog(context.Background(), domain.AuditLogEntry{Actor: "test", Action: "ts_order", Status: "ok", Detail: "whole"})
	// Verify sessions created at whole second vs .5s sort in exact chronological order in SQLite.
	h.now = time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)
	_ = h.loginDevice("ts@example.com", "WholeSec")
	h.now = time.Date(2026, 12, 8, 13, 0, 0, 500_000_000, time.UTC)
	sHalf := h.loginDevice("ts@example.com", "HalfSec")

	sessions, err := h.store.ListActiveSessions(context.Background(), sHalf.User.ID, h.now)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d err=%v", len(sessions), err)
	}
	if sessions[0].DeviceName != "HalfSec" || sessions[1].DeviceName != "WholeSec" {
		t.Fatalf("fixed-width SQLite timestamp ordering broken: got [%s, %s]", sessions[0].DeviceName, sessions[1].DeviceName)
	}
}
