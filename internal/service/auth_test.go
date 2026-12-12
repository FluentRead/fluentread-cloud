package service_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/mailer"
	"fluentread-cloud/internal/service"
	"fluentread-cloud/internal/store/sqlite"
)

func newTestAuthEnvWithConfig(t *testing.T, mutate func(*config.Config)) (*service.AuthService, *sqlite.SQLiteStore, *mailer.StubMailer, *time.Time) {
	t.Helper()
	ctx := context.Background()
	cfg := config.DefaultForEnv(config.EnvTest)
	cfg.DBDSN = filepath.Join(t.TempDir(), "auth.db")
	if mutate != nil {
		mutate(&cfg)
	}

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	stub := mailer.NewStubMailer()
	svc := service.NewAuthService(cfg, st, stub)

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })
	return svc, st, stub, &now
}

func newTestAuthEnv(t *testing.T, maxSessions int) (*service.AuthService, *mailer.StubMailer, *time.Time) {
	svc, _, stub, now := newTestAuthEnvWithConfig(t, func(cfg *config.Config) {
		if maxSessions > 0 {
			cfg.MaxSessionsPerUser = maxSessions
		}
	})
	return svc, stub, now
}

func TestAuthOTPMaxAttemptsExpiryAndUnifiedErrorMessages(t *testing.T) {
	ctx := context.Background()
	svc, stub, now := newTestAuthEnv(t, 10)

	// 1. No pending OTP -> INVALID_OTP with unified message.
	_, errNoOTP := svc.VerifyOTP(ctx, "nobody@example.com", "123456", "Chrome", "macOS")
	var apiNoOTP *domain.APIError
	if !errors.As(errNoOTP, &apiNoOTP) || apiNoOTP.Code != domain.ErrCodeInvalidOTP {
		t.Fatalf("expected INVALID_OTP for no pending OTP, got %v", errNoOTP)
	}

	if _, err := svc.RequestOTP(ctx, "Alice@Example.com"); err != nil {
		t.Fatalf("request otp: %v", err)
	}
	sent, ok := stub.LastFor("alice@example.com")
	if !ok || len(sent.Code) != 6 {
		t.Fatalf("expected 6-digit OTP, got %+v", sent)
	}

	wrongCode := "000000"
	if sent.Code == wrongCode {
		wrongCode = "999999"
	}

	// 2. 4 wrong attempts -> INVALID_OTP with IDENTICAL message to no-pending-OTP (closes oracle), 5th -> OTP_MAX_ATTEMPTS.
	for i := 1; i <= 5; i++ {
		_, err := svc.VerifyOTP(ctx, "alice@example.com", wrongCode, "Chrome", "macOS")
		var apiErr *domain.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("attempt %d: expected APIError, got %v", i, err)
		}
		if i < 5 {
			if apiErr.Code != domain.ErrCodeInvalidOTP {
				t.Fatalf("attempt %d: want %s got %s", i, domain.ErrCodeInvalidOTP, apiErr.Code)
			}
			if apiErr.Message != apiNoOTP.Message {
				t.Fatalf("pending-OTP oracle leak: wrong-code msg=%q != no-otp msg=%q", apiErr.Message, apiNoOTP.Message)
			}
		}
		if i == 5 && apiErr.Code != domain.ErrCodeOTPMaxAttempts {
			t.Fatalf("attempt 5: want %s got %s", domain.ErrCodeOTPMaxAttempts, apiErr.Code)
		}
	}

	// Even correct code is now invalidated.
	if _, err := svc.VerifyOTP(ctx, "alice@example.com", sent.Code, "Chrome", "macOS"); err == nil {
		t.Fatal("expected consumed OTP to be rejected")
	}

	// 3. Test expiry after 10 minutes returns same unified INVALID_OTP message.
	if _, err := svc.RequestOTP(ctx, "alice@example.com"); err != nil {
		t.Fatalf("second request otp: %v", err)
	}
	sent2, _ := stub.LastFor("alice@example.com")
	*now = now.Add(11 * time.Minute)
	_, errExp := svc.VerifyOTP(ctx, "alice@example.com", sent2.Code, "Chrome", "macOS")
	var apiExp *domain.APIError
	if !errors.As(errExp, &apiExp) || apiExp.Code != domain.ErrCodeInvalidOTP || apiExp.Message != apiNoOTP.Message {
		t.Fatalf("expected unified INVALID_OTP on expiry, got %v", errExp)
	}
}

func TestConcurrentOTPVerifyNoTOCTOURace(t *testing.T) {
	ctx := context.Background()
	svc, _, stub, _ := newTestAuthEnvWithConfig(t, func(cfg *config.Config) {
		cfg.RateLimitOTPVerifyEmailRPM = 1000
	})

	// Part A: 16 concurrent goroutines submitting the SAME valid OTP -> strictly 1 succeeds!
	if _, err := svc.RequestOTP(ctx, "race-win@example.com"); err != nil {
		t.Fatalf("request otp: %v", err)
	}
	sent, _ := stub.LastFor("race-win@example.com")

	var (
		wg        sync.WaitGroup
		succeeded atomic.Int32
	)
	start := make(chan struct{})
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := svc.VerifyOTP(ctx, "race-win@example.com", sent.Code, "Chrome", "macOS"); err == nil {
				succeeded.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := succeeded.Load(); got != 1 {
		t.Fatalf("concurrent valid OTP verify must succeed strictly once, got %d", got)
	}

	// Part B: 20 concurrent goroutines submitting wrong codes against max_attempts=5 ->
	// strictly 4 INVALID_OTP + 1 OTP_MAX_ATTEMPTS, rest INVALID_OTP (already consumed),
	// and subsequent correct code MUST fail!
	if _, err := svc.RequestOTP(ctx, "race-brute@example.com"); err != nil {
		t.Fatalf("request otp brute: %v", err)
	}
	sentBrute, _ := stub.LastFor("race-brute@example.com")
	wrong := "000000"
	if sentBrute.Code == wrong {
		wrong = "999999"
	}

	var maxAttemptHits atomic.Int32
	start2 := make(chan struct{})
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start2
			_, err := svc.VerifyOTP(ctx, "race-brute@example.com", wrong, "Chrome", "macOS")
			var apiErr *domain.APIError
			if errors.As(err, &apiErr) && apiErr.Code == domain.ErrCodeOTPMaxAttempts {
				maxAttemptHits.Add(1)
			}
		}()
	}
	close(start2)
	wg.Wait()

	if got := maxAttemptHits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 OTP_MAX_ATTEMPTS transition under 20 concurrent wrong guesses, got %d", got)
	}
	if _, err := svc.VerifyOTP(ctx, "race-brute@example.com", sentBrute.Code, "Chrome", "macOS"); err == nil {
		t.Fatal("correct OTP must be rejected after concurrent exhaustion")
	}
}

func TestOTPPerEmailVerifyLimitPurposeBindingAndMailerFailureSafety(t *testing.T) {
	ctx := context.Background()
	svc, _, stub, _ := newTestAuthEnvWithConfig(t, func(cfg *config.Config) {
		cfg.RateLimitOTPVerifyEmailRPM = 3 // burst capped at 5
	})

	// 1. Mailer failure on 2nd RequestOTP must NOT invalidate 1st valid OTP!
	if _, err := svc.RequestOTP(ctx, "safe@example.com"); err != nil {
		t.Fatalf("first request otp: %v", err)
	}
	firstOTP, _ := stub.LastFor("safe@example.com")

	stub.FailNext = errors.New("smtp temporary failure")
	if _, err := svc.RequestOTP(ctx, "safe@example.com"); err == nil {
		t.Fatal("expected mailer failure error")
	}

	// First OTP must still be valid and log the user in!
	login, err := svc.VerifyOTP(ctx, "safe@example.com", firstOTP.Code, "Chrome", "macOS")
	if err != nil {
		t.Fatalf("first OTP should still work after failed second send: %v", err)
	}

	// 2. Purpose binding: vault_reset OTP cannot be used for login or account_delete!
	if _, err := svc.RequestStepUpOTP(ctx, login.User.ID, domain.OTPPurposeVaultReset); err != nil {
		t.Fatalf("request step-up otp: %v", err)
	}
	resetOTP, ok := stub.LastForPurpose("safe@example.com", domain.OTPPurposeVaultReset)
	if !ok {
		t.Fatal("expected vault_reset OTP")
	}

	if _, err := svc.VerifyOTP(ctx, "safe@example.com", resetOTP.Code, "Chrome", "macOS"); err == nil {
		t.Fatal("vault_reset OTP must NOT verify as login OTP")
	}
	if _, err := svc.VerifyStepUpOTP(ctx, login.User.ID, domain.OTPPurposeAccountDelete, resetOTP.Code); err == nil {
		t.Fatal("vault_reset OTP must NOT verify as account_delete OTP")
	}
	if _, err := svc.VerifyStepUpOTP(ctx, login.User.ID, domain.OTPPurposeVaultReset, resetOTP.Code); err != nil {
		t.Fatalf("vault_reset OTP should verify for vault_reset purpose: %v", err)
	}

	// 3. Per-email VerifyOTP rate limit triggers 429 RATE_LIMITED.
	hitRateLimit := false
	for i := 0; i < 10; i++ {
		_, err := svc.VerifyOTP(ctx, "limitme@example.com", "123456", "Chrome", "macOS")
		var apiErr *domain.APIError
		if errors.As(err, &apiErr) && apiErr.Code == domain.ErrCodeRateLimited {
			hitRateLimit = true
			break
		}
	}
	if !hitRateLimit {
		t.Fatal("expected per-email VerifyOTP rate limit to trigger 429 RATE_LIMITED")
	}
}

func TestRefreshRotationGraceWindowSingleUseChainingBlockedAndMaxLifetime(t *testing.T) {
	ctx := context.Background()
	svc, stub, now := newTestAuthEnv(t, 10)

	// Scenario 1: Single grace retry succeeds; 2nd grace retry within window triggers family revocation!
	if _, err := svc.RequestOTP(ctx, "bob@example.com"); err != nil {
		t.Fatalf("request otp: %v", err)
	}
	sent, _ := stub.LastFor("bob@example.com")
	login, err := svc.VerifyOTP(ctx, "bob@example.com", sent.Code, "Firefox", "macOS")
	if err != nil {
		t.Fatalf("verify otp: %v", err)
	}

	// T1 -> T2
	ref1, err := svc.Refresh(ctx, login.RefreshToken)
	if err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if ref1.RefreshToken == login.RefreshToken {
		t.Fatal("refresh token did not rotate")
	}

	// Replay T1 up to 3 times within 15s grace window (supports 2-3 concurrent tabs) -> all return SAME T2!
	for attempt := 1; attempt <= 3; attempt++ {
		*now = now.Add(2 * time.Second)
		refGrace, err := svc.Refresh(ctx, login.RefreshToken)
		if err != nil {
			t.Fatalf("grace window refresh #%d failed: %v", attempt, err)
		}
		if refGrace.RefreshToken != ref1.RefreshToken {
			t.Fatalf("grace refresh #%d expected identical rotated token T2", attempt)
		}
	}

	// Replay T1 a 4th time (still inside 15s!) -> grace was exhausted/scrubbed -> MUST revoke family!
	*now = now.Add(1 * time.Second)
	_, err = svc.Refresh(ctx, login.RefreshToken)
	var apiErr *domain.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeRefreshTokenReuse {
		t.Fatalf("expected REFRESH_TOKEN_REUSE on 4th grace replay, got %v", err)
	}

	// Legitimate T2 and access token from that family must now be rejected!
	if _, err := svc.Refresh(ctx, ref1.RefreshToken); err == nil {
		t.Fatal("expected T2 to be revoked after family replay revocation")
	}
	if _, err := svc.VerifyAccessToken(ctx, ref1.AccessToken); err == nil {
		t.Fatal("expected access token to be rejected after family revocation")
	}

	// Scenario 2: Grace-window chaining BLOCKED (T1 -> T2, then T2 -> T3 within 15s clears T1's grace!).
	if _, err := svc.RequestOTP(ctx, "chain@example.com"); err != nil {
		t.Fatalf("request otp chain: %v", err)
	}
	sentChain, _ := stub.LastFor("chain@example.com")
	loginChain, err := svc.VerifyOTP(ctx, "chain@example.com", sentChain.Code, "Chrome", "macOS")
	if err != nil {
		t.Fatalf("verify otp chain: %v", err)
	}

	// T1 -> T2
	t2, err := svc.Refresh(ctx, loginChain.RefreshToken)
	if err != nil {
		t.Fatalf("T1->T2: %v", err)
	}
	// T2 -> T3 within 5s
	*now = now.Add(5 * time.Second)
	t3, err := svc.Refresh(ctx, t2.RefreshToken)
	if err != nil {
		t.Fatalf("T2->T3: %v", err)
	}
	// Now replay T1 (still only 6s after T1->T2!) -> MUST trigger REFRESH_TOKEN_REUSE, NOT return T2!
	*now = now.Add(1 * time.Second)
	_, err = svc.Refresh(ctx, loginChain.RefreshToken)
	if !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeRefreshTokenReuse {
		t.Fatalf("expected grace-window chaining to be blocked with REFRESH_TOKEN_REUSE, got %v", err)
	}
	// Family revoked -> T3 is also dead!
	if _, err := svc.Refresh(ctx, t3.RefreshToken); err == nil {
		t.Fatal("expected T3 to be revoked after T1 replay post-T2-rotation")
	}

	// Scenario 3: 90-day absolute max session lifetime prevents infinite sliding renewal.
	if _, err := svc.RequestOTP(ctx, "maxlife@example.com"); err != nil {
		t.Fatalf("request otp maxlife: %v", err)
	}
	sentLife, _ := stub.LastFor("maxlife@example.com")
	loginLife, err := svc.VerifyOTP(ctx, "maxlife@example.com", sentLife.Code, "Chrome", "macOS")
	if err != nil {
		t.Fatalf("verify otp maxlife: %v", err)
	}

	curTok := loginLife.RefreshToken
	// Rotate every 20 days: day 20, 40, 60, 80 -> all succeed, and day 80 clamps RefreshExpiresIn to 10 days!
	for i := 1; i <= 4; i++ {
		*now = now.Add(20 * 24 * time.Hour)
		ref, err := svc.Refresh(ctx, curTok)
		if err != nil {
			t.Fatalf("refresh at day %d failed: %v", i*20, err)
		}
		if i == 4 {
			wantMaxSec := int((10 * 24 * time.Hour).Seconds())
			if ref.RefreshExpiresIn != wantMaxSec {
				t.Fatalf("expected clamped RefreshExpiresIn=%d at day 80, got %d", wantMaxSec, ref.RefreshExpiresIn)
			}
		}
		curTok = ref.RefreshToken
	}
	// Advance 11 more days (day 91 > 90-day absolute cap) -> MUST fail even though last refresh was only 11d ago!
	*now = now.Add(11 * 24 * time.Hour)
	if _, err := svc.Refresh(ctx, curTok); err == nil {
		t.Fatal("expected refresh past 90-day absolute max session lifetime to be rejected")
	}
}

func TestJWTHardeningNoEmailPIISessionBindingAndAudience(t *testing.T) {
	ctx := context.Background()
	svc, _, stub, now := newTestAuthEnvWithConfig(t, nil)

	if _, err := svc.RequestOTP(ctx, "pii-check@example.com"); err != nil {
		t.Fatalf("request otp: %v", err)
	}
	sent, _ := stub.LastFor("pii-check@example.com")
	login, err := svc.VerifyOTP(ctx, "pii-check@example.com", sent.Code, "Chrome", "macOS")
	if err != nil {
		t.Fatalf("verify otp: %v", err)
	}

	// Decode JWT payload directly to verify NO email PII and proper aud/exp.
	parts := strings.Split(login.AccessToken, ".")
	if len(parts) != 3 {
		t.Fatalf("invalid JWT structure")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode jwt payload: %v", err)
	}
	var rawClaims map[string]any
	if err := json.Unmarshal(payloadBytes, &rawClaims); err != nil {
		t.Fatalf("unmarshal jwt payload: %v", err)
	}
	if _, hasEmail := rawClaims["email"]; hasEmail {
		t.Fatalf("JWT access token must NOT contain email PII claim: %v", rawClaims)
	}
	if strings.Contains(string(payloadBytes), "pii-check@example.com") {
		t.Fatalf("JWT access token leaked email string")
	}
	if rawClaims["aud"] == nil || rawClaims["exp"] == nil {
		t.Fatalf("JWT access token missing aud or exp: %v", rawClaims)
	}

	// Forged JWT with valid sid but DIFFERENT sub (user_id) must fail IsSessionActive(sid, sub)!
	cfg := config.DefaultForEnv(config.EnvTest)
	wrongSubTok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "fluentread-cloud",
		"aud": []string{"fluentread-cloud"},
		"sub": "other-user-id",
		"sid": login.SessionID,
		"iat": now.Unix(),
		"exp": now.Add(15 * time.Minute).Unix(),
	}).SignedString([]byte(cfg.JWTSecret))
	if err != nil {
		t.Fatalf("sign wrong-sub jwt: %v", err)
	}
	if _, err := svc.VerifyAccessToken(ctx, wrongSubTok); err == nil {
		t.Fatal("expected JWT with mismatched (sid, sub) to be rejected")
	}

	// Forged JWT without exp claim must be rejected by WithExpirationRequired()!
	noExpTok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "fluentread-cloud",
		"aud": []string{"fluentread-cloud"},
		"sub": login.User.ID,
		"sid": login.SessionID,
	}).SignedString([]byte(cfg.JWTSecret))
	if _, err := svc.VerifyAccessToken(ctx, noExpTok); err == nil {
		t.Fatal("expected JWT without exp claim to be rejected")
	}

	// Forged JWT with wrong audience must be rejected!
	wrongAudTok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": "fluentread-cloud",
		"aud": []string{"wrong-audience"},
		"sub": login.User.ID,
		"sid": login.SessionID,
		"exp": now.Add(15 * time.Minute).Unix(),
	}).SignedString([]byte(cfg.JWTSecret))
	if _, err := svc.VerifyAccessToken(ctx, wrongAudTok); err == nil {
		t.Fatal("expected JWT with wrong aud claim to be rejected")
	}
}

func TestSessionEvictionAtMaxSessions(t *testing.T) {
	ctx := context.Background()
	svc, stub, now := newTestAuthEnv(t, 3)

	var accessTokens []string
	for i := 1; i <= 4; i++ {
		*now = now.Add(time.Second)
		if _, err := svc.RequestOTP(ctx, "carol@example.com"); err != nil {
			t.Fatalf("req %d: %v", i, err)
		}
		sent, _ := stub.LastFor("carol@example.com")
		resp, err := svc.VerifyOTP(ctx, "carol@example.com", sent.Code, "Device", "macOS")
		if err != nil {
			t.Fatalf("verify %d: %v", i, err)
		}
		accessTokens = append(accessTokens, resp.AccessToken)
	}

	// Oldest session (index 0) must have been evicted; sessions 1..3 remain active.
	if _, err := svc.VerifyAccessToken(ctx, accessTokens[0]); err == nil {
		t.Fatal("expected oldest session to be evicted")
	}
	for i := 1; i < 4; i++ {
		if _, err := svc.VerifyAccessToken(ctx, accessTokens[i]); err != nil {
			t.Fatalf("expected session %d to remain active, got %v", i, err)
		}
	}
}

func TestRegistrationModesMaxUsersSuspensionAndStepUpCooldown(t *testing.T) {
	ctx := context.Background()

	// 1. Allowlist mode + MaxUsers + existing user allowed in closed mode.
	svc, st, stub, now := newTestAuthEnvWithConfig(t, func(cfg *config.Config) {
		cfg.RegistrationMode = config.RegistrationAllowlist
		cfg.AllowedEmails = []string{"vip@example.com"}
		cfg.AllowedEmailDomains = []string{"corp.test"}
		cfg.MaxUsers = 2
		cfg.OTPEmailCooldown = 60 * time.Second
	})

	// Disallowed email blocked BEFORE sending OTP.
	_, err := svc.RequestOTP(ctx, "stranger@other.com")
	var apiErr *domain.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeEmailNotAllowed {
		t.Fatalf("expected EMAIL_NOT_ALLOWED, got %v", err)
	}
	if len(stub.Messages()) != 0 {
		t.Fatal("disallowed email must not trigger mailer")
	}

	// Exact email match allowed + immediately request step-up OTP without hitting 60s login cooldown!
	if _, err := svc.RequestOTP(ctx, "vip@example.com"); err != nil {
		t.Fatalf("vip request otp: %v", err)
	}
	sent, _ := stub.LastFor("vip@example.com")
	// Use UTF-8 Chinese device name > 128 bytes to verify rune-safe truncation!
	chineseDevice := strings.Repeat("中文设备名称", 30) // 180 runes
	vipLogin, err := svc.VerifyOTP(ctx, "vip@example.com", sent.Code, chineseDevice, "chrome")
	if err != nil {
		t.Fatalf("vip verify otp: %v", err)
	}
	sessions, err := svc.ListSessions(ctx, vipLogin.User.ID, vipLogin.SessionID)
	if err != nil || len(sessions.Sessions) != 1 || len([]rune(sessions.Sessions[0].DeviceName)) != 128 {
		t.Fatalf("expected rune-truncated 128-rune UTF-8 device name, got %+v err=%v", sessions, err)
	}
	// Immediate step-up OTP request right after login must succeed (purpose-keyed cooldown)!
	if _, err := svc.RequestStepUpOTP(ctx, vipLogin.User.ID, domain.OTPPurposeVaultReset); err != nil {
		t.Fatalf("expected immediate step-up OTP after login to bypass login cooldown, got %v", err)
	}

	// Domain match allowed (user #2 reaches MaxUsers=2).
	if _, err := svc.RequestOTP(ctx, "dev@corp.test"); err != nil {
		t.Fatalf("domain allowlist request otp: %v", err)
	}
	sent2, _ := stub.LastFor("dev@corp.test")
	if _, err := svc.VerifyOTP(ctx, "dev@corp.test", sent2.Code, "Laptop", "chrome"); err != nil {
		t.Fatalf("domain allowlist verify: %v", err)
	}

	// 3rd new user hits MaxUsers=2 -> 503 REGISTRATION_LIMIT_REACHED.
	_, err = svc.RequestOTP(ctx, "third@corp.test")
	if !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeRegistrationLimit {
		t.Fatalf("expected REGISTRATION_LIMIT_REACHED, got %v", err)
	}

	// Suspend VIP user -> immediate 403 ACCOUNT_SUSPENDED on access token, refresh, OTP request, and step-up!
	if _, err := st.SetUserSuspended(ctx, vipLogin.User.ID, true, *now); err != nil {
		t.Fatalf("suspend user: %v", err)
	}
	if _, err := svc.VerifyAccessToken(ctx, vipLogin.AccessToken); !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeAccountSuspended {
		t.Fatalf("expected ACCOUNT_SUSPENDED on VerifyAccessToken, got %v", err)
	}
	if _, err := svc.Refresh(ctx, vipLogin.RefreshToken); !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeAccountSuspended {
		t.Fatalf("expected ACCOUNT_SUSPENDED on Refresh, got %v", err)
	}
	if _, err := svc.RequestOTP(ctx, "vip@example.com"); !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeAccountSuspended {
		t.Fatalf("expected ACCOUNT_SUSPENDED on RequestOTP, got %v", err)
	}
	if _, err := svc.RequestStepUpOTP(ctx, vipLogin.User.ID, domain.OTPPurposeAccountDelete); !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeAccountSuspended {
		t.Fatalf("expected ACCOUNT_SUSPENDED on RequestStepUpOTP, got %v", err)
	}

	// Re-enable VIP user -> can log in again even when MaxUsers is full!
	*now = now.Add(2 * time.Minute)
	if _, err := st.SetUserSuspended(ctx, vipLogin.User.ID, false, *now); err != nil {
		t.Fatalf("unsuspend user: %v", err)
	}
	if _, err := svc.RequestOTP(ctx, "vip@example.com"); err != nil {
		t.Fatalf("existing unsuspended user should be able to request OTP: %v", err)
	}

	// 2. Closed registration mode blocks new users but allows existing active users.
	svcClosed, _, stubClosed, _ := newTestAuthEnvWithConfig(t, func(cfg *config.Config) {
		cfg.RegistrationMode = config.RegistrationClosed
	})
	_, err = svcClosed.RequestOTP(ctx, "newbie@example.com")
	if !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeRegistrationClosed {
		t.Fatalf("expected REGISTRATION_CLOSED for new user, got %v", err)
	}
	_ = stubClosed
}

func TestGlobalOTPMaxPerHourAndVaultResetOTPPrecheck(t *testing.T) {
	ctx := context.Background()
	svc, st, stub, _ := newTestAuthEnvWithConfig(t, func(cfg *config.Config) {
		cfg.GlobalOTPMaxPerHour = 2
	})
	vaultSvc := service.NewVaultService(config.DefaultForEnv(config.EnvTest), st, svc)

	// 2 OTP sends succeed, 3rd hits global hourly cap (429).
	if _, err := svc.RequestOTP(ctx, "g1@example.com"); err != nil {
		t.Fatalf("g1 otp: %v", err)
	}
	sent1, _ := stub.LastFor("g1@example.com")
	login1, err := svc.VerifyOTP(ctx, "g1@example.com", sent1.Code, "Chrome", "macOS")
	if err != nil {
		t.Fatalf("g1 verify: %v", err)
	}
	if _, err := svc.RequestStepUpOTP(ctx, login1.User.ID, domain.OTPPurposeVaultReset); err != nil {
		t.Fatalf("step-up otp: %v", err)
	}
	_, err = svc.RequestOTP(ctx, "g2@example.com")
	var apiErr *domain.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeRateLimited {
		t.Fatalf("expected 429 RATE_LIMITED on global hourly OTP cap, got %v", err)
	}

	// VaultService.ResetVault on uninitialized vault MUST fail with VAULT_NOT_INITIALIZED BEFORE consuming the step-up OTP!
	stepUpSent, _ := stub.LastForPurpose("g1@example.com", domain.OTPPurposeVaultReset)
	_, err = vaultSvc.ResetVault(ctx, login1.User.ID, login1.SessionID, "RESET_VAULT", stepUpSent.Code, 1)
	if !errors.As(err, &apiErr) || apiErr.Code != domain.ErrCodeVaultNotInitialized {
		t.Fatalf("expected VAULT_NOT_INITIALIZED, got %v", err)
	}
	// Step-up OTP must still be unconsumed and valid!
	if _, err := svc.VerifyStepUpOTP(ctx, login1.User.ID, domain.OTPPurposeVaultReset, stepUpSent.Code); err != nil {
		t.Fatalf("expected step-up OTP to remain unconsumed after failed ResetVault precheck, got %v", err)
	}
}
