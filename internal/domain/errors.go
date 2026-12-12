package domain

import (
	"fmt"
	"net/http"
)

// Stable machine-readable API error codes shared with the extension client.
const (
	ErrCodeInvalidRequest      = "INVALID_REQUEST"
	ErrCodeInvalidEmail        = "INVALID_EMAIL"
	ErrCodeInvalidSlot         = "INVALID_SLOT"
	ErrCodeInvalidEnvelope     = "INVALID_ENVELOPE"
	ErrCodeUnauthorized         = "UNAUTHORIZED"
	ErrCodeForbidden            = "FORBIDDEN"
	ErrCodeAccountSuspended     = "ACCOUNT_SUSPENDED"
	ErrCodeRegistrationClosed   = "REGISTRATION_CLOSED"
	ErrCodeEmailNotAllowed      = "EMAIL_NOT_ALLOWED"
	ErrCodeRegistrationLimit    = "REGISTRATION_LIMIT_REACHED"
	ErrCodeNotFound             = "NOT_FOUND"
	ErrCodeAdminDisabled        = "ADMIN_DISABLED"
	ErrCodeInvalidOTP           = "INVALID_OTP"
	ErrCodeOTPMaxAttempts       = "OTP_MAX_ATTEMPTS"
	ErrCodeRefreshTokenReuse    = "REFRESH_TOKEN_REUSE"
	ErrCodeVaultNotInitialized  = "VAULT_NOT_INITIALIZED"
	ErrCodeSlotNotFound         = "SLOT_NOT_FOUND"
	ErrCodeVaultVersionMismatch = "VAULT_VERSION_MISMATCH"
	ErrCodePreconditionFailed   = "PRECONDITION_FAILED"
	ErrCodeIdempotencyConflict  = "IDEMPOTENCY_CONFLICT"
	ErrCodePayloadTooLarge      = "PAYLOAD_TOO_LARGE"
	ErrCodeQuotaExceeded        = "QUOTA_EXCEEDED"
	ErrCodeInstanceStorageFull  = "INSTANCE_STORAGE_FULL"
	ErrCodeRateLimited          = "RATE_LIMITED"
	ErrCodeNotReady             = "NOT_READY"
	ErrCodeInternal             = "INTERNAL_ERROR"
)

// APIError is a typed domain error mapped cleanly to HTTP responses.
type APIError struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s (%d): %s", e.Code, e.Status, e.Message)
}

func NewAPIError(status int, code, message string, details map[string]any) *APIError {
	return &APIError{
		Status:  status,
		Code:    code,
		Message: message,
		Details: details,
	}
}

func ErrInvalidRequest(msg string, details map[string]any) *APIError {
	return NewAPIError(http.StatusBadRequest, ErrCodeInvalidRequest, msg, details)
}

func ErrInvalidEmail(msg string) *APIError {
	return NewAPIError(http.StatusBadRequest, ErrCodeInvalidEmail, msg, nil)
}

func ErrInvalidSlot(slot string) *APIError {
	return NewAPIError(http.StatusBadRequest, ErrCodeInvalidSlot, "slot is not allowed", map[string]any{
		"slot":          slot,
		"allowed_slots": AllowedSlots(),
	})
}

func ErrInvalidEnvelope(msg string, details map[string]any) *APIError {
	return NewAPIError(http.StatusBadRequest, ErrCodeInvalidEnvelope, msg, details)
}

func ErrUnauthorized(msg string) *APIError {
	return NewAPIError(http.StatusUnauthorized, ErrCodeUnauthorized, msg, nil)
}

func ErrForbidden(msg string) *APIError {
	return NewAPIError(http.StatusForbidden, ErrCodeForbidden, msg, nil)
}

func ErrAccountSuspended() *APIError {
	return NewAPIError(http.StatusForbidden, ErrCodeAccountSuspended, "account has been suspended by the server administrator", nil)
}

func ErrRegistrationClosed() *APIError {
	return NewAPIError(http.StatusForbidden, ErrCodeRegistrationClosed, "new user registration is closed on this server", nil)
}

func ErrEmailNotAllowed() *APIError {
	return NewAPIError(http.StatusForbidden, ErrCodeEmailNotAllowed, "this email address is not permitted to register on this server", nil)
}

func ErrRegistrationLimitReached() *APIError {
	return NewAPIError(http.StatusServiceUnavailable, ErrCodeRegistrationLimit, "this server has reached its maximum user capacity", nil)
}

func ErrNotFound(msg string) *APIError {
	return NewAPIError(http.StatusNotFound, ErrCodeNotFound, msg, nil)
}

func ErrAdminDisabled() *APIError {
	return NewAPIError(http.StatusServiceUnavailable, ErrCodeAdminDisabled, "admin console is disabled; set ADMIN_TOKEN environment variable to enable", nil)
}

func ErrInvalidOTP(msg string) *APIError {
	return NewAPIError(http.StatusUnauthorized, ErrCodeInvalidOTP, msg, nil)
}

func ErrOTPMaxAttempts() *APIError {
	return NewAPIError(http.StatusUnauthorized, ErrCodeOTPMaxAttempts, "maximum OTP verification attempts exceeded; request a new code", nil)
}

func ErrRefreshTokenReuse() *APIError {
	return NewAPIError(http.StatusUnauthorized, ErrCodeRefreshTokenReuse, "refresh token reuse detected; session family revoked", nil)
}

func ErrVaultNotInitialized(nextVaultVersion int) *APIError {
	if nextVaultVersion < 1 {
		nextVaultVersion = 1
	}
	return NewAPIError(http.StatusNotFound, ErrCodeVaultNotInitialized, "vault is not initialized", map[string]any{
		"next_vault_version": nextVaultVersion,
	})
}

func ErrSlotNotFound(slot string) *APIError {
	return NewAPIError(http.StatusNotFound, ErrCodeSlotNotFound, "vault slot not found", map[string]any{
		"slot": slot,
	})
}

func ErrVaultVersionMismatch(currentVersion, nextVersion int) *APIError {
	details := map[string]any{
		"vault_version":      currentVersion,
		"next_vault_version": nextVersion,
	}
	return NewAPIError(http.StatusConflict, ErrCodeVaultVersionMismatch, "vault version mismatch", details)
}

func ErrPreconditionFailed(msg string, details map[string]any) *APIError {
	return NewAPIError(http.StatusPreconditionFailed, ErrCodePreconditionFailed, msg, details)
}

func ErrIdempotencyConflict(msg string) *APIError {
	return NewAPIError(http.StatusConflict, ErrCodeIdempotencyConflict, msg, nil)
}

func ErrPayloadTooLarge(maxBytes int64) *APIError {
	return NewAPIError(http.StatusRequestEntityTooLarge, ErrCodePayloadTooLarge, "payload exceeds maximum allowed size", map[string]any{
		"max_payload_bytes": maxBytes,
	})
}

func ErrQuotaExceeded(usedBytes, maxBytes, incomingBytes int64) *APIError {
	return NewAPIError(http.StatusInsufficientStorage, ErrCodeQuotaExceeded, "user storage quota exceeded", map[string]any{
		"used_bytes":     usedBytes,
		"max_bytes":      maxBytes,
		"incoming_bytes": incomingBytes,
	})
}

func ErrMaxSlotsReached(usedBytes, maxBytes, incomingBytes int64, maxSlots int) *APIError {
	return NewAPIError(http.StatusInsufficientStorage, ErrCodeQuotaExceeded, "maximum number of vault slots reached", map[string]any{
		"reason":         "max_slots_reached",
		"used_bytes":     usedBytes,
		"max_bytes":      maxBytes,
		"incoming_bytes": incomingBytes,
		"max_slots":      maxSlots,
	})
}

func ErrInstanceStorageFull(usedBytes, maxBytes, incomingBytes int64) *APIError {
	return NewAPIError(http.StatusInsufficientStorage, ErrCodeInstanceStorageFull, "server total storage capacity reached", map[string]any{
		"used_bytes":     usedBytes,
		"max_bytes":      maxBytes,
		"incoming_bytes": incomingBytes,
	})
}

func ErrRateLimited(retryAfterSec int) *APIError {
	if retryAfterSec < 1 {
		retryAfterSec = 1
	}
	return NewAPIError(http.StatusTooManyRequests, ErrCodeRateLimited, "rate limit exceeded", map[string]any{
		"retry_after_sec": retryAfterSec,
	})
}
