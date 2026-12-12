package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/mail"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/mailer"
	"fluentread-cloud/internal/store"
)

const (
	jwtIssuer   = "fluentread-cloud"
	jwtAudience = "fluentread-cloud"

	unifiedInvalidOTPMessage = "invalid or expired verification code"
)

type AuthPrincipal struct {
	UserID    string
	SessionID string
}

type accessClaims struct {
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

type RequestOTPResponse struct {
	ExpiresInSec int `json:"expires_in_sec"`
}

type VerifyOTPResponse struct {
	User             domain.User `json:"user"`
	AccessToken      string      `json:"access_token"`
	AccessExpiresIn  int         `json:"access_expires_in"`
	RefreshToken     string      `json:"refresh_token"`
	RefreshExpiresIn int         `json:"refresh_expires_in"`
	SessionID        string      `json:"session_id"`
	HasVault         bool        `json:"has_vault"`
}

type RefreshResponse struct {
	AccessToken      string `json:"access_token"`
	AccessExpiresIn  int    `json:"access_expires_in"`
	RefreshToken     string `json:"refresh_token"`
	RefreshExpiresIn int    `json:"refresh_expires_in"`
	SessionID        string `json:"session_id"`
}

type SessionsResponse struct {
	Sessions []domain.SessionInfo `json:"sessions"`
}

// AuthService manages email OTP login, step-up OTP verification, JWT access tokens,
// rotating refresh sessions, and account deletion.
type AuthService struct {
	cfg               config.Config
	store             store.Store
	mailer            mailer.Mailer
	otpSendLimiter    *EmailOTPLimiter
	stepUpUserLimiter *EmailOTPLimiter
	otpVerifyLimiter  *KeyedRateLimiter
	now               func() time.Time
	graceKey          [32]byte
}

func NewAuthService(cfg config.Config, st store.Store, m mailer.Mailer) *AuthService {
	verifyRPM := cfg.RateLimitOTPVerifyEmailRPM
	if verifyRPM <= 0 {
		verifyRPM = 10
	}
	verifyBurst := 5
	if verifyRPM >= 100 {
		verifyBurst = verifyRPM
	}
	graceKey := sha256.Sum256([]byte(cfg.JWTSecret + "|refresh-grace-v1"))
	return &AuthService{
		cfg:               cfg,
		store:             st,
		mailer:            m,
		otpSendLimiter:    NewEmailOTPLimiter(cfg.OTPEmailCooldown, cfg.OTPEmailMaxPerHour, 10000),
		stepUpUserLimiter: NewEmailOTPLimiter(cfg.OTPEmailCooldown, cfg.OTPEmailMaxPerHour, 10000),
		otpVerifyLimiter:  NewKeyedRateLimiter(verifyRPM, verifyBurst, 10000, 15*time.Minute),
		now:               time.Now,
		graceKey:          graceKey,
	}
}

// SetClock overrides the wall clock (intended for deterministic unit/integration tests).
func (s *AuthService) SetClock(fn func() time.Time) {
	if fn != nil {
		s.now = fn
		s.otpSendLimiter.SetClock(fn)
		s.stepUpUserLimiter.SetClock(fn)
		s.otpVerifyLimiter.SetClock(fn)
	}
}

func normalizeEmail(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || len(trimmed) > 254 {
		return "", domain.ErrInvalidEmail("invalid email address")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return "", domain.ErrInvalidEmail("invalid email address")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed {
		return "", domain.ErrInvalidEmail("invalid email address")
	}
	parts := strings.Split(trimmed, "@")
	if len(parts) != 2 || parts[0] == "" || !strings.Contains(parts[1], ".") || strings.HasPrefix(parts[1], ".") || strings.HasSuffix(parts[1], ".") {
		return "", domain.ErrInvalidEmail("invalid email address")
	}
	return trimmed, nil
}

func (s *AuthService) RequestOTP(ctx context.Context, rawEmail string) (RequestOTPResponse, error) {
	email, err := normalizeEmail(rawEmail)
	if err != nil {
		return RequestOTPResponse{}, err
	}

	if ok, retryAfter := s.otpSendLimiter.Allow(email); !ok {
		return RequestOTPResponse{}, domain.ErrRateLimited(int(retryAfter.Seconds()))
	}

	return s.issueOTP(ctx, email, domain.OTPPurposeLogin)
}

// RequestStepUpOTP issues a purpose-bound 6-digit OTP to the authenticated user's email
// for destructive actions ("vault_reset" or "account_delete").
func (s *AuthService) RequestStepUpOTP(ctx context.Context, userID, rawPurpose string) (RequestOTPResponse, error) {
	purpose := strings.TrimSpace(rawPurpose)
	if !domain.IsStepUpPurpose(purpose) {
		return RequestOTPResponse{}, domain.ErrInvalidRequest(`purpose must be "vault_reset" or "account_delete"`, nil)
	}

	user, err := s.store.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RequestOTPResponse{}, domain.ErrUnauthorized("user account not found")
		}
		return RequestOTPResponse{}, err
	}

	if ok, retryAfter := s.stepUpUserLimiter.Allow(userID); !ok {
		return RequestOTPResponse{}, domain.ErrRateLimited(int(retryAfter.Seconds()))
	}
	if ok, retryAfter := s.otpSendLimiter.Allow(user.Email); !ok {
		return RequestOTPResponse{}, domain.ErrRateLimited(int(retryAfter.Seconds()))
	}

	return s.issueOTP(ctx, user.Email, purpose)
}

func (s *AuthService) issueOTP(ctx context.Context, email, purpose string) (RequestOTPResponse, error) {
	code, err := generateSixDigitOTP()
	if err != nil {
		return RequestOTPResponse{}, fmt.Errorf("generate otp: %w", err)
	}
	id, err := generateUUID()
	if err != nil {
		return RequestOTPResponse{}, fmt.Errorf("generate otp id: %w", err)
	}

	// Send email BEFORE invalidating prior valid OTP in DB so transient mailer failures
	// never lock out a user who already received a valid code.
	if err := s.mailer.SendOTP(ctx, email, purpose, code, s.cfg.OTPTTL); err != nil {
		return RequestOTPResponse{}, fmt.Errorf("send otp email: %w", err)
	}

	now := s.now().UTC()
	ch := domain.OTPChallenge{
		ID:          id,
		Email:       email,
		Purpose:     purpose,
		CodeHash:    s.hashOTP(email, purpose, code),
		Attempts:    0,
		MaxAttempts: s.cfg.OTPMaxAttempts,
		ExpiresAt:   now.Add(s.cfg.OTPTTL),
		CreatedAt:   now,
	}

	if err := s.store.CreateOTPChallenge(ctx, ch); err != nil {
		return RequestOTPResponse{}, fmt.Errorf("store otp challenge: %w", err)
	}

	return RequestOTPResponse{
		ExpiresInSec: int(s.cfg.OTPTTL.Seconds()),
	}, nil
}

func (s *AuthService) VerifyOTP(ctx context.Context, rawEmail, rawCode, deviceName, platform string) (VerifyOTPResponse, error) {
	email, err := normalizeEmail(rawEmail)
	if err != nil {
		return VerifyOTPResponse{}, err
	}

	if ok, retryAfter := s.otpVerifyLimiter.Allow(email); !ok {
		return VerifyOTPResponse{}, domain.ErrRateLimited(int(retryAfter.Seconds()))
	}

	code := strings.TrimSpace(rawCode)
	if !isSixDigits(code) {
		return VerifyOTPResponse{}, domain.ErrInvalidOTP(unifiedInvalidOTPMessage)
	}

	now := s.now().UTC()
	expectedHash := s.hashOTP(email, domain.OTPPurposeLogin, code)
	status, err := s.store.VerifyAndConsumeOTP(ctx, email, domain.OTPPurposeLogin, expectedHash, now)
	if err != nil {
		return VerifyOTPResponse{}, err
	}
	switch status {
	case store.VerifyOTPMatched:
		// proceed
	case store.VerifyOTPMaxAttempts:
		return VerifyOTPResponse{}, domain.ErrOTPMaxAttempts()
	default:
		// Unified error message for NotFound / Expired / Mismatch to prevent pending-OTP oracle.
		return VerifyOTPResponse{}, domain.ErrInvalidOTP(unifiedInvalidOTPMessage)
	}

	newUserID, err := generateUUID()
	if err != nil {
		return VerifyOTPResponse{}, err
	}
	user, err := s.store.UpsertUserByEmail(ctx, newUserID, email, now)
	if err != nil {
		return VerifyOTPResponse{}, err
	}

	sessionID, err := generateUUID()
	if err != nil {
		return VerifyOTPResponse{}, err
	}
	familyID, err := generateUUID()
	if err != nil {
		return VerifyOTPResponse{}, err
	}
	refreshToken, err := generateOpaqueToken(32)
	if err != nil {
		return VerifyOTPResponse{}, err
	}

	deviceName = sanitizeLabel(deviceName, 128)
	platform = sanitizeLabel(platform, 64)

	sess := domain.Session{
		ID:         sessionID,
		UserID:     user.ID,
		FamilyID:   familyID,
		DeviceName: deviceName,
		Platform:   platform,
		CreatedAt:  now,
		LastUsedAt: now,
		ExpiresAt:  now.Add(s.cfg.RefreshTokenTTL),
	}
	rt := domain.RefreshTokenRecord{
		TokenHash: hashTokenSHA256(refreshToken),
		SessionID: sessionID,
		FamilyID:  familyID,
		UserID:    user.ID,
		CreatedAt: now,
		ExpiresAt: now.Add(s.cfg.RefreshTokenTTL),
	}

	if err := s.store.CreateSessionWithRefresh(ctx, sess, rt, s.cfg.MaxSessionsPerUser, now); err != nil {
		return VerifyOTPResponse{}, err
	}

	accessToken, err := s.signAccessToken(user.ID, sessionID, now)
	if err != nil {
		return VerifyOTPResponse{}, err
	}

	hasVault, err := s.store.HasInitializedVault(ctx, user.ID)
	if err != nil {
		return VerifyOTPResponse{}, err
	}

	return VerifyOTPResponse{
		User:             user,
		AccessToken:      accessToken,
		AccessExpiresIn:  int(s.cfg.AccessTokenTTL.Seconds()),
		RefreshToken:     refreshToken,
		RefreshExpiresIn: int(s.cfg.RefreshTokenTTL.Seconds()),
		SessionID:        sessionID,
		HasVault:         hasVault,
	}, nil
}

// VerifyStepUpOTP atomically verifies and consumes a purpose-bound step-up OTP for an authenticated user.
// Returns the user's verified email on success.
func (s *AuthService) VerifyStepUpOTP(ctx context.Context, userID, purpose, rawCode string) (string, error) {
	if !domain.IsStepUpPurpose(purpose) {
		return "", domain.ErrInvalidRequest("invalid step-up purpose", nil)
	}
	user, err := s.store.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", domain.ErrUnauthorized("user account not found")
		}
		return "", err
	}

	if ok, retryAfter := s.otpVerifyLimiter.Allow(user.Email); !ok {
		return "", domain.ErrRateLimited(int(retryAfter.Seconds()))
	}

	code := strings.TrimSpace(rawCode)
	if !isSixDigits(code) {
		return "", domain.ErrInvalidOTP(unifiedInvalidOTPMessage)
	}

	now := s.now().UTC()
	expectedHash := s.hashOTP(user.Email, purpose, code)
	status, err := s.store.VerifyAndConsumeOTP(ctx, user.Email, purpose, expectedHash, now)
	if err != nil {
		return "", err
	}
	switch status {
	case store.VerifyOTPMatched:
		return user.Email, nil
	case store.VerifyOTPMaxAttempts:
		return "", domain.ErrOTPMaxAttempts()
	default:
		return "", domain.ErrInvalidOTP(unifiedInvalidOTPMessage)
	}
}

// DeleteAccount verifies the confirmation token and account_delete step-up OTP, then
// atomically deletes the user row (cascading all vault/session/token/quota/idempotency data)
// and removes all otp_challenges rows for that email.
func (s *AuthService) DeleteAccount(ctx context.Context, userID, confirm, otpCode string) error {
	if confirm != "DELETE_ACCOUNT" {
		return domain.ErrInvalidRequest(`confirm must equal "DELETE_ACCOUNT"`, nil)
	}
	email, err := s.VerifyStepUpOTP(ctx, userID, domain.OTPPurposeAccountDelete, otpCode)
	if err != nil {
		return err
	}
	return s.store.DeleteUserAccount(ctx, userID, email)
}

// SendSecurityAlert sends a best-effort security alert notification email.
func (s *AuthService) SendSecurityAlert(ctx context.Context, email, event, message string) error {
	if s.mailer == nil || email == "" {
		return nil
	}
	return s.mailer.SendSecurityAlert(ctx, email, event, message)
}

func (s *AuthService) Refresh(ctx context.Context, rawRefreshToken string) (RefreshResponse, error) {
	token := strings.TrimSpace(rawRefreshToken)
	if token == "" {
		return RefreshResponse{}, domain.ErrUnauthorized("refresh_token is required")
	}

	nextToken, err := generateOpaqueToken(32)
	if err != nil {
		return RefreshResponse{}, err
	}
	graceEnc, err := s.encryptGraceToken(nextToken)
	if err != nil {
		return RefreshResponse{}, err
	}

	now := s.now().UTC()
	outcome, err := s.store.RotateRefreshToken(ctx, store.RotateRefreshParams{
		TokenHash:          hashTokenSHA256(token),
		NewTokenHash:       hashTokenSHA256(nextToken),
		GraceNextEnc:       graceEnc,
		Now:                now,
		RefreshTTL:         s.cfg.RefreshTokenTTL,
		MaxSessionLifetime: s.cfg.SessionMaxLifetime,
		GraceWindow:        s.cfg.RefreshGraceWindow,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return RefreshResponse{}, domain.ErrUnauthorized("invalid refresh token")
		}
		return RefreshResponse{}, err
	}

	if outcome.ReplayDetected {
		return RefreshResponse{}, domain.ErrRefreshTokenReuse()
	}

	returnedRefresh := nextToken
	if outcome.GraceHit {
		dec, err := s.decryptGraceToken(outcome.GraceNextTokenEnc)
		if err != nil {
			return RefreshResponse{}, domain.ErrUnauthorized("refresh token grace recovery failed")
		}
		returnedRefresh = dec
	}

	accessToken, err := s.signAccessToken(outcome.UserID, outcome.SessionID, now)
	if err != nil {
		return RefreshResponse{}, err
	}

	return RefreshResponse{
		AccessToken:      accessToken,
		AccessExpiresIn:  int(s.cfg.AccessTokenTTL.Seconds()),
		RefreshToken:     returnedRefresh,
		RefreshExpiresIn: int(s.cfg.RefreshTokenTTL.Seconds()),
		SessionID:        outcome.SessionID,
	}, nil
}

func (s *AuthService) Logout(ctx context.Context, sessionID string) error {
	return s.store.RevokeSession(ctx, sessionID, s.now().UTC())
}

func (s *AuthService) LogoutAll(ctx context.Context, userID string) error {
	return s.store.RevokeAllUserSessions(ctx, userID, s.now().UTC())
}

func (s *AuthService) ListSessions(ctx context.Context, userID, currentSessionID string) (SessionsResponse, error) {
	sessions, err := s.store.ListActiveSessions(ctx, userID, s.now().UTC())
	if err != nil {
		return SessionsResponse{}, err
	}
	out := make([]domain.SessionInfo, 0, len(sessions))
	for _, sess := range sessions {
		out = append(out, domain.SessionInfo{
			ID:         sess.ID,
			DeviceName: sess.DeviceName,
			Platform:   sess.Platform,
			CreatedAt:  sess.CreatedAt.UTC().Format(time.RFC3339),
			LastUsedAt: sess.LastUsedAt.UTC().Format(time.RFC3339),
			ExpiresAt:  sess.ExpiresAt.UTC().Format(time.RFC3339),
			Current:    sess.ID == currentSessionID,
		})
	}
	return SessionsResponse{Sessions: out}, nil
}

func (s *AuthService) VerifyAccessToken(ctx context.Context, rawToken string) (AuthPrincipal, error) {
	claims := &accessClaims{}
	parsed, err := jwt.ParseWithClaims(
		rawToken,
		claims,
		func(t *jwt.Token) (any, error) {
			return []byte(s.cfg.JWTSecret), nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(jwtIssuer),
		jwt.WithAudience(jwtAudience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil || !parsed.Valid || claims.Subject == "" || claims.SessionID == "" {
		return AuthPrincipal{}, domain.ErrUnauthorized("invalid or expired access token")
	}

	active, err := s.store.IsSessionActive(ctx, claims.SessionID, claims.Subject, s.now().UTC())
	if err != nil {
		return AuthPrincipal{}, err
	}
	if !active {
		return AuthPrincipal{}, domain.ErrUnauthorized("session revoked or expired")
	}

	return AuthPrincipal{
		UserID:    claims.Subject,
		SessionID: claims.SessionID,
	}, nil
}

func (s *AuthService) signAccessToken(userID, sessionID string, now time.Time) (string, error) {
	jti, err := generateUUID()
	if err != nil {
		return "", err
	}
	claims := accessClaims{
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    jwtIssuer,
			Audience:  jwt.ClaimStrings{jwtAudience},
			Subject:   userID,
			ID:        jti,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.cfg.AccessTokenTTL)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString([]byte(s.cfg.JWTSecret))
}

func (s *AuthService) hashOTP(email, purpose, code string) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.OTPPepper))
	mac.Write([]byte(email))
	mac.Write([]byte("|"))
	mac.Write([]byte(purpose))
	mac.Write([]byte("|"))
	mac.Write([]byte(code))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *AuthService) encryptGraceToken(plaintext string) (string, error) {
	block, err := aes.NewCipher(s.graceKey[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	iv := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", err
	}
	sealed := gcm.Seal(iv, iv, []byte(plaintext), []byte("refresh-grace-v1"))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (s *AuthService) decryptGraceToken(encoded string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(s.graceKey[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	iv := raw[:gcm.NonceSize()]
	ct := raw[gcm.NonceSize():]
	pt, err := gcm.Open(nil, iv, ct, []byte("refresh-grace-v1"))
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

func hashTokenSHA256(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func generateSixDigitOTP() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func isSixDigits(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func generateOpaqueToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func generateUUID() (string, error) {
	var b [16]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func sanitizeLabel(s string, maxLen int) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) > maxLen {
		return trimmed[:maxLen]
	}
	return trimmed
}
