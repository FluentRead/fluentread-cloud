package store

import (
	"context"
	"errors"
	"time"

	"fluentread-cloud/internal/domain"
)

var ErrNotFound = errors.New("not found")

// VerifyOTPStatus represents the atomic outcome of VerifyAndConsumeOTP.
type VerifyOTPStatus int

const (
	VerifyOTPNotFound VerifyOTPStatus = iota
	VerifyOTPExpired
	VerifyOTPMismatch
	VerifyOTPMaxAttempts
	VerifyOTPMatched
)

// PurgeStats records how many rows were cleaned up by a GC janitor pass.
type PurgeStats struct {
	OTPChallengesDeleted   int64 `json:"otp_challenges_deleted"`
	SessionsDeleted        int64 `json:"sessions_deleted"`
	RefreshTokensDeleted   int64 `json:"refresh_tokens_deleted"`
	IdempotencyKeysDeleted int64 `json:"idempotency_keys_deleted"`
	GraceTokensScrubbed    int64 `json:"grace_tokens_scrubbed"`
	AuditLogsDeleted       int64 `json:"audit_logs_deleted"`
	AdminRevokedDeleted    int64 `json:"admin_revoked_deleted,omitempty"`
}

// PutSlotParams holds validated inputs for an atomic slot write transaction.
type PutSlotParams struct {
	UserID               string
	Slot                 string
	VaultVersion         int
	VaultID              string
	Revision             int
	IfMatch              string
	IfNoneMatch          string
	IdempotencyKey       string
	RequestSHA256        string
	RawPayload           []byte
	SHA256Hex            string
	MaxUserStorageBytes  int64
	MaxTotalStorageBytes int64
	MaxPayloadBytes      int64
	MaxSlotsPerUser      int
	MaxSnapshotsPerSlot  int
	Now                  time.Time
}

// PutSlotResult is returned on successful atomic slot write (or idempotent replay).
type PutSlotResult struct {
	StatusCode   int
	ETag         string
	VaultVersion int
	Revision     int
	Response     domain.SlotPutResponse
	ReplayedJSON []byte // non-nil when served from idempotency cache
}

// PutVaultMetaParams holds validated inputs for vault initialization or key re-wrap.
type PutVaultMetaParams struct {
	UserID      string
	IfMatch     string
	IfNoneMatch string
	Req         domain.VaultMetaPutRequest
	Now         time.Time
}

// PutVaultMetaResult returns the updated vault metadata and HTTP status (201 or 200).
type PutVaultMetaResult struct {
	StatusCode int
	ETag       string
	Meta       domain.VaultMetaResponse
}

// RotateRefreshParams holds inputs for rotating a refresh token atomically.
type RotateRefreshParams struct {
	TokenHash          string
	NewTokenHash       string
	GraceNextEnc       string
	Now                time.Time
	RefreshTTL         time.Duration
	MaxSessionLifetime time.Duration
	GraceWindow        time.Duration
}

// RotateRefreshOutcome describes the atomic result of a refresh attempt.
type RotateRefreshOutcome struct {
	SessionID         string
	UserID            string
	UserEmail         string
	GraceHit          bool
	GraceNextTokenEnc string
	ReplayDetected    bool
	RefreshExpiresAt  time.Time
}

// Store defines the persistence contract implemented by SQLite (and swappable in Phase 2).
type Store interface {
	Ping(ctx context.Context) error
	Close() error

	// Auth & Sessions
	CreateOTPChallenge(ctx context.Context, ch domain.OTPChallenge) error
	VerifyAndConsumeOTP(ctx context.Context, email, purpose, expectedHash string, now time.Time) (VerifyOTPStatus, error)

	UpsertUserByEmail(ctx context.Context, id, email string, now time.Time) (domain.User, error)
	GetUserByID(ctx context.Context, userID string) (domain.User, error)
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	CountUsers(ctx context.Context) (int64, error)
	SetUserSuspended(ctx context.Context, userID string, suspended bool, now time.Time) (*time.Time, error)
	DeleteUserAccount(ctx context.Context, userID, email string) error

	CreateSessionWithRefresh(ctx context.Context, sess domain.Session, rt domain.RefreshTokenRecord, maxSessions int, now time.Time) error
	RotateRefreshToken(ctx context.Context, p RotateRefreshParams) (RotateRefreshOutcome, error)
	IsSessionActive(ctx context.Context, sessionID, userID string, now time.Time) (bool, error)
	ListActiveSessions(ctx context.Context, userID string, now time.Time) ([]domain.Session, error)
	RevokeSession(ctx context.Context, sessionID string, now time.Time) error
	RevokeSessionForUser(ctx context.Context, userID, sessionID string, now time.Time) error
	RevokeAllUserSessions(ctx context.Context, userID string, now time.Time) error

	// Vault
	HasInitializedVault(ctx context.Context, userID string) (bool, error)
	GetVaultMeta(ctx context.Context, userID string) (domain.VaultMetaRecord, []domain.SlotSummary, error)
	PutVaultMeta(ctx context.Context, p PutVaultMetaParams) (PutVaultMetaResult, error)
	ResetVault(ctx context.Context, userID, keepSessionID string, expectedVersion int, now time.Time) (int, error)

	GetSlot(ctx context.Context, userID, slot string) (domain.VaultBlobRecord, error)
	PutSlot(ctx context.Context, p PutSlotParams) (PutSlotResult, error)
	DeleteSlot(ctx context.Context, userID, slot, ifMatch string, now time.Time) error
	GetQuota(ctx context.Context, userID string, maxStorageBytes, maxPayloadBytes int64, maxSlots, maxSnapshots int) (domain.QuotaStatus, error)

	// Hygiene / GC & SQLite Maintenance
	PurgeExpired(ctx context.Context, now time.Time) (PurgeStats, error)
	PreviewPurgeExpired(ctx context.Context, now time.Time) (PurgeStats, int64, error)
	GetDBSizeStats(ctx context.Context) domain.DBSizeStats
	CheckpointWAL(ctx context.Context) (domain.DBSizeStats, error)
	BackupToFile(ctx context.Context, destPath string) error
	SetSystemMeta(ctx context.Context, key, value string, now time.Time) error
	GetSystemMeta(ctx context.Context, keys ...string) (map[string]string, error)

	// Admin Sessions & Revocation (persistent across restarts)
	CreateAdminSession(ctx context.Context, sess domain.AdminSessionRecord) error
	TouchAdminSession(ctx context.Context, sid string, now time.Time) error
	ListActiveAdminSessions(ctx context.Context, now time.Time) ([]domain.AdminSessionRecord, error)
	RevokeAdminSession(ctx context.Context, sid string, expiresAt time.Time) error
	RevokeAdminSessionByID(ctx context.Context, sid string, now time.Time) error
	RevokeOtherAdminSessions(ctx context.Context, keepSID string, now time.Time) (int64, error)
	IsAdminSessionRevoked(ctx context.Context, sid string, now time.Time) (bool, error)

	// Admin & Audit (Zero-Knowledge metadata & operational controls only)
	RecordAuditLog(ctx context.Context, entry domain.AuditLogEntry) error
	ListAuditLogs(ctx context.Context, filter domain.AuditLogFilter) ([]domain.AuditLogEntry, int64, domain.AuditLogSummary, error)
	GetAdminOverview(ctx context.Context, now time.Time, defaultQuota int64) (domain.AdminOverviewStats, error)
	GetAdminAnalytics(ctx context.Context, now time.Time, days int, defaultQuota int64) (domain.AdminAnalytics, error)
	ListAdminUsers(ctx context.Context, query, filter, sort string, limit, offset int, now time.Time, defaultQuota int64) ([]domain.AdminUserSummary, int64, error)
	GetAdminUserDetail(ctx context.Context, userID string, now time.Time, defaultQuota int64) (domain.AdminUserDetail, error)
	SetUserQuotaOverride(ctx context.Context, userID string, quotaBytes *int64, now time.Time) error
	GetAdminStorageStats(ctx context.Context, now time.Time) (domain.AdminStorageStats, error)
}
