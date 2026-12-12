package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"fluentread-cloud/internal/config"
	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/store"
)

// VaultService enforces zero-knowledge envelope validation, CAS, quotas, and vault lifecycle.
type VaultService struct {
	cfg   config.Config
	store store.Store
	auth  *AuthService
	now   func() time.Time
}

func NewVaultService(cfg config.Config, st store.Store, authSvc *AuthService) *VaultService {
	return &VaultService{
		cfg:   cfg,
		store: st,
		auth:  authSvc,
		now:   time.Now,
	}
}

// SetClock overrides the wall clock (intended for deterministic unit/integration tests).
func (s *VaultService) SetClock(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

func (s *VaultService) GetMeta(ctx context.Context, userID string) (domain.VaultMetaResponse, string, error) {
	rec, slots, err := s.store.GetVaultMeta(ctx, userID)
	if err != nil {
		return domain.VaultMetaResponse{}, "", err
	}
	if slots == nil {
		slots = []domain.SlotSummary{}
	}
	return domain.VaultMetaResponse{
		Format:         domain.VaultMetaFormat,
		Version:        1,
		VaultID:        rec.VaultID,
		VaultVersion:   rec.VaultVersion,
		KeyWrapVersion: rec.KeyWrapVersion,
		KDF:            rec.KDF,
		WrappedVMK:     rec.WrappedVMK,
		Slots:          slots,
	}, rec.ETag, nil
}

func (s *VaultService) PutMeta(ctx context.Context, userID, ifMatch, ifNoneMatch string, req domain.VaultMetaPutRequest) (store.PutVaultMetaResult, error) {
	if err := validateVaultMetaPut(req); err != nil {
		return store.PutVaultMetaResult{}, err
	}
	return s.store.PutVaultMeta(ctx, store.PutVaultMetaParams{
		UserID:      userID,
		IfMatch:     ifMatch,
		IfNoneMatch: ifNoneMatch,
		Req:         req,
		Now:         s.now().UTC(),
	})
}

// ResetVault requires a verified vault_reset step-up OTP, wipes all vault blobs/snapshots/
// idempotency keys/quota, bumps next_vault_version, revokes all other active sessions,
// and triggers a best-effort security alert email.
func (s *VaultService) ResetVault(ctx context.Context, userID, currentSessionID, confirm, otpCode string, expectedVaultVersion int) (int, error) {
	if confirm != "RESET_VAULT" {
		return 0, domain.ErrInvalidRequest(`confirm must equal "RESET_VAULT"`, nil)
	}
	if expectedVaultVersion < 1 {
		return 0, domain.ErrInvalidRequest("expected_vault_version must be >= 1", nil)
	}
	if s.auth == nil {
		return 0, fmt.Errorf("vault reset requires auth service for step-up verification")
	}

	// Pre-verify vault is initialized and expectedVaultVersion matches BEFORE consuming the step-up OTP.
	meta, _, err := s.store.GetVaultMeta(ctx, userID)
	if err != nil {
		return 0, err
	}
	if meta.VaultVersion != expectedVaultVersion {
		return 0, domain.ErrVaultVersionMismatch(meta.VaultVersion, meta.NextVaultVersion)
	}

	email, err := s.auth.VerifyStepUpOTP(ctx, userID, domain.OTPPurposeVaultReset, otpCode)
	if err != nil {
		return 0, err
	}

	now := s.now().UTC()
	nextVV, err := s.store.ResetVault(ctx, userID, currentSessionID, expectedVaultVersion, now)
	if err != nil {
		return 0, err
	}

	// Best-effort security alert; dispatch asynchronously in non-test environments so
	// ResetVault never blocks on slow SMTP/Resend calls or triggers HTTP WriteTimeout.
	alertMsg := fmt.Sprintf(
		"Your FluentRead Cloud vault was reset at %s (next vault version: %d).\n\n"+
			"All encrypted cloud backups were deleted and all other signed-in devices were revoked.\n"+
			"If you did not perform this action, sign out of all sessions immediately.",
		now.Format(time.RFC3339), nextVV,
	)
	if s.cfg.Env == config.EnvTest {
		alertCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = s.auth.SendSecurityAlert(alertCtx, email, "vault_reset", alertMsg)
		cancel()
	} else {
		go func(toEmail, msg string) {
			alertCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = s.auth.SendSecurityAlert(alertCtx, toEmail, "vault_reset", msg)
		}(email, alertMsg)
	}

	return nextVV, nil
}

func (s *VaultService) GetSlot(ctx context.Context, userID, slot string) (domain.VaultBlobRecord, error) {
	if !domain.IsAllowedSlot(slot) {
		return domain.VaultBlobRecord{}, domain.ErrInvalidSlot(slot)
	}
	return s.store.GetSlot(ctx, userID, slot)
}

func (s *VaultService) PutSlot(
	ctx context.Context,
	userID, slot string,
	vaultVersion int,
	ifMatch, ifNoneMatch, idempotencyKey string,
	rawBody []byte,
) (store.PutSlotResult, error) {
	if !domain.IsAllowedSlot(slot) {
		return store.PutSlotResult{}, domain.ErrInvalidSlot(slot)
	}
	if vaultVersion < 1 {
		return store.PutSlotResult{}, domain.ErrInvalidRequest("X-Vault-Version header must be a positive integer", nil)
	}
	idemKey := strings.TrimSpace(idempotencyKey)
	if idemKey != "" && !isValidIdempotencyKey(idemKey) {
		return store.PutSlotResult{}, domain.ErrInvalidRequest("Idempotency-Key must be 1..128 characters of [A-Za-z0-9._:-]", nil)
	}
	if int64(len(rawBody)) > s.cfg.MaxPayloadBytes {
		return store.PutSlotResult{}, domain.ErrPayloadTooLarge(s.cfg.MaxPayloadBytes)
	}

	env, canonical, err := validateSlotEnvelope(rawBody, slot, vaultVersion)
	if err != nil {
		return store.PutSlotResult{}, err
	}
	if int64(len(canonical)) > s.cfg.MaxPayloadBytes {
		return store.PutSlotResult{}, domain.ErrPayloadTooLarge(s.cfg.MaxPayloadBytes)
	}

	bodySum := sha256.Sum256(canonical)
	bodySHA256Hex := hex.EncodeToString(bodySum[:])
	requestSHA256 := computePutSlotRequestHash(slot, vaultVersion, ifMatch, ifNoneMatch, bodySHA256Hex)

	return s.store.PutSlot(ctx, store.PutSlotParams{
		UserID:              userID,
		Slot:                slot,
		VaultVersion:        vaultVersion,
		VaultID:             env.VaultID,
		Revision:            env.Revision,
		IfMatch:             ifMatch,
		IfNoneMatch:         ifNoneMatch,
		IdempotencyKey:      idemKey,
		RequestSHA256:       requestSHA256,
		RawPayload:           canonical,
		SHA256Hex:            bodySHA256Hex,
		MaxUserStorageBytes:  s.cfg.MaxUserStorageBytes,
		MaxTotalStorageBytes: s.cfg.MaxTotalStorageBytes,
		MaxPayloadBytes:      s.cfg.MaxPayloadBytes,
		MaxSlotsPerUser:      s.cfg.MaxSlotsPerUser,
		MaxSnapshotsPerSlot:  s.cfg.MaxSnapshotsPerSlot,
		Now:                  s.now().UTC(),
	})
}

func (s *VaultService) DeleteSlot(ctx context.Context, userID, slot, ifMatch string) error {
	if !domain.IsAllowedSlot(slot) {
		return domain.ErrInvalidSlot(slot)
	}
	if strings.TrimSpace(ifMatch) == "" {
		return domain.ErrPreconditionFailed("If-Match header is required", nil)
	}
	return s.store.DeleteSlot(ctx, userID, slot, ifMatch, s.now().UTC())
}

func (s *VaultService) GetQuota(ctx context.Context, userID string) (domain.QuotaStatus, error) {
	return s.store.GetQuota(
		ctx,
		userID,
		s.cfg.MaxUserStorageBytes,
		s.cfg.MaxPayloadBytes,
		s.cfg.MaxSlotsPerUser,
		s.cfg.MaxSnapshotsPerSlot,
	)
}

func computePutSlotRequestHash(slot string, vaultVersion int, ifMatch, ifNoneMatch, bodySHA256Hex string) string {
	h := sha256.New()
	fmt.Fprintf(h, "slot=%s|vv=%d|im=%s|inm=%s|body=%s",
		slot, vaultVersion, strings.TrimSpace(ifMatch), strings.TrimSpace(ifNoneMatch), bodySHA256Hex)
	return hex.EncodeToString(h.Sum(nil))
}

func isValidIdempotencyKey(k string) bool {
	if len(k) < 1 || len(k) > 128 {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		ok := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == ':' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func validateVaultMetaPut(req domain.VaultMetaPutRequest) error {
	if req.Format != domain.VaultMetaFormat {
		return domain.ErrInvalidEnvelope("invalid vault meta format", map[string]any{"expected_format": domain.VaultMetaFormat})
	}
	if req.Version != 1 {
		return domain.ErrInvalidEnvelope("unsupported vault meta version", map[string]any{"expected_version": 1})
	}
	if !isValidASCIIID(req.VaultID) {
		return domain.ErrInvalidEnvelope("vault_id must be 8..128 chars of [a-zA-Z0-9_-]", nil)
	}
	if req.VaultVersion < 1 {
		return domain.ErrInvalidEnvelope("vault_version must be >= 1", nil)
	}
	if req.KeyWrapVersion < 1 {
		return domain.ErrInvalidEnvelope("key_wrap_version must be >= 1", nil)
	}

	switch req.KDF.Alg {
	case "pbkdf2-sha256", "PBKDF2-HMAC-SHA256":
		if req.KDF.Iterations < 100000 || req.KDF.Iterations > 5000000 {
			return domain.ErrInvalidEnvelope("pbkdf2 iterations must be between 100000 and 5000000", nil)
		}
	case "argon2id":
		if req.KDF.Iterations < 1 || req.KDF.Iterations > 100 {
			return domain.ErrInvalidEnvelope("argon2id iterations out of range", nil)
		}
	default:
		return domain.ErrInvalidEnvelope("unsupported kdf.alg", map[string]any{"alg": req.KDF.Alg})
	}

	if _, ok := validateCanonicalBase64Len(req.KDF.SaltB64, 16, 64); !ok {
		return domain.ErrInvalidEnvelope("kdf.salt_b64 must be canonical base64 encoding 16..64 bytes", nil)
	}

	if req.WrappedVMK.Cipher != "AES-256-GCM" {
		return domain.ErrInvalidEnvelope("wrapped_vmk.cipher must be AES-256-GCM", nil)
	}
	if _, ok := validateCanonicalBase64Len(req.WrappedVMK.IVB64, 12, 12); !ok {
		return domain.ErrInvalidEnvelope("wrapped_vmk.iv_b64 must be canonical base64 encoding 12 bytes", nil)
	}
	if _, ok := validateCanonicalBase64Len(req.WrappedVMK.CiphertextB64, 32, 0); !ok {
		return domain.ErrInvalidEnvelope("wrapped_vmk.ciphertext_b64 must be canonical base64 encoding at least 32 bytes", nil)
	}

	return nil
}

// validateSlotEnvelope strictly decodes raw JSON with DisallowUnknownFields(), validates all
// cryptographic envelope metadata without allocating decoded ciphertext copies, and returns
// canonical re-marshaled JSON bytes so no arbitrary unencrypted fields can be smuggled.
func validateSlotEnvelope(raw []byte, expectedSlot string, expectedVaultVersion int) (domain.EncryptedSlotEnvelope, []byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var env domain.EncryptedSlotEnvelope
	if err := dec.Decode(&env); err != nil {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("body must be a valid slot envelope JSON without unknown fields", nil)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("body must contain a single JSON object", nil)
	}

	if env.Format != domain.VaultSlotFormat {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("invalid slot envelope format", map[string]any{"expected_format": domain.VaultSlotFormat})
	}
	if env.Version != 1 {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("unsupported slot envelope version", map[string]any{"expected_version": 1})
	}
	if !isValidASCIIID(env.VaultID) {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("vault_id must be 8..128 chars of [a-zA-Z0-9_-]", nil)
	}
	if env.Slot != expectedSlot {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("envelope slot does not match URL slot", map[string]any{
			"expected_slot": expectedSlot,
			"got_slot":      env.Slot,
		})
	}
	if env.VaultVersion != expectedVaultVersion {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("envelope vault_version does not match X-Vault-Version header", map[string]any{
			"expected_vault_version": expectedVaultVersion,
			"got_vault_version":      env.VaultVersion,
		})
	}
	if env.SchemaVersion < 1 {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("schema_version must be >= 1", nil)
	}
	if env.Revision < 1 {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("revision must be >= 1", nil)
	}
	if env.Encoding != "json" && env.Encoding != "gzip+json" {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("encoding must be json or gzip+json", nil)
	}
	if env.KDFSubkey != "" && env.KDFSubkey != "hkdf-sha256" {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("unsupported kdf_subkey algorithm", nil)
	}
	if env.KDFInfo != "" && !isValidKDFInfo(env.KDFInfo) {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("invalid kdf_info", nil)
	}
	if _, ok := validateCanonicalBase64Len(env.HKDFSaltB64, 16, 64); !ok {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("hkdf_salt_b64 must be canonical base64 encoding 16..64 bytes", nil)
	}
	if env.Cipher != "AES-256-GCM" {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("cipher must be AES-256-GCM", nil)
	}
	if _, ok := validateCanonicalBase64Len(env.IVB64, 12, 12); !ok {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("iv_b64 must be canonical base64 encoding 12 bytes", nil)
	}
	if _, ok := validateCanonicalBase64Len(env.CiphertextB64, 16, 0); !ok {
		return domain.EncryptedSlotEnvelope{}, nil, domain.ErrInvalidEnvelope("ciphertext_b64 must be canonical base64 encoding at least 16 bytes", nil)
	}

	canonical, err := json.Marshal(env)
	if err != nil {
		return domain.EncryptedSlotEnvelope{}, nil, fmt.Errorf("marshal canonical envelope: %w", err)
	}
	return env, canonical, nil
}

func isValidASCIIID(s string) bool {
	if len(s) < 8 || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func isValidKDFInfo(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

// validateCanonicalBase64Len validates standard RFC 4648 base64 encoding (including
// canonical zeroed trailing pad bits) with zero heap allocations, and checks that the
// decoded byte length falls in [minBytes, maxBytes] (when maxBytes > 0).
func validateCanonicalBase64Len(s string, minBytes, maxBytes int) (int, bool) {
	n := len(s)
	if n == 0 || n%4 != 0 {
		return 0, false
	}

	pad := 0
	if s[n-1] == '=' {
		pad++
		if s[n-2] == '=' {
			pad++
		}
	}

	dataEnd := n - pad
	for i := 0; i < dataEnd; i++ {
		if b64Value(s[i]) < 0 {
			return 0, false
		}
	}

	// Verify canonical zero trailing bits on the final non-padding character.
	switch pad {
	case 1:
		v := b64Value(s[n-2])
		if v < 0 || (v&0x03) != 0 {
			return 0, false
		}
	case 2:
		v := b64Value(s[n-3])
		if v < 0 || (v&0x0f) != 0 {
			return 0, false
		}
	}

	decodedLen := (n/4)*3 - pad
	if decodedLen < minBytes {
		return 0, false
	}
	if maxBytes > 0 && decodedLen > maxBytes {
		return 0, false
	}
	return decodedLen, true
}

func b64Value(c byte) int {
	switch {
	case c >= 'A' && c <= 'Z':
		return int(c - 'A')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 26
	case c >= '0' && c <= '9':
		return int(c-'0') + 52
	case c == '+':
		return 62
	case c == '/':
		return 63
	default:
		return -1
	}
}
