package domain

import "time"

const (
	VaultMetaFormat = "fluentread-vault-meta"
	VaultSlotFormat = "fluentread-e2ee-slot"

	OTPPurposeLogin         = "login"
	OTPPurposeVaultReset    = "vault_reset"
	OTPPurposeAccountDelete = "account_delete"
)

// IsStepUpPurpose checks whether purpose is a valid authenticated step-up OTP purpose.
func IsStepUpPurpose(purpose string) bool {
	return purpose == OTPPurposeVaultReset || purpose == OTPPurposeAccountDelete
}

var allowedSlotSet = map[string]struct{}{
	"settings":    {},
	"vocabulary":  {},
	"corrections": {},
	"materials":   {},
}

// AllowedSlots returns the canonical fixed slot allowlist.
func AllowedSlots() []string {
	return []string{"settings", "vocabulary", "corrections", "materials"}
}

// IsAllowedSlot checks whether slot is in the fixed Phase 1 allowlist.
func IsAllowedSlot(slot string) bool {
	_, ok := allowedSlotSet[slot]
	return ok
}

type User struct {
	ID                 string     `json:"id"`
	Email              string     `json:"email"`
	QuotaBytesOverride *int64     `json:"-"`
	DisabledAt         *time.Time `json:"-"`
	CreatedAt          time.Time  `json:"-"`
	UpdatedAt          time.Time  `json:"-"`
}

func (u User) IsSuspended() bool {
	return u.DisabledAt != nil
}

type OTPChallenge struct {
	ID          string
	Email       string
	Purpose     string
	CodeHash    string
	Attempts    int
	MaxAttempts int
	ExpiresAt   time.Time
	ConsumedAt  *time.Time
	CreatedAt   time.Time
}

type Session struct {
	ID         string
	UserID     string
	FamilyID   string
	DeviceName string
	Platform   string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

type SessionInfo struct {
	ID         string `json:"id"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at"`
	ExpiresAt  string `json:"expires_at"`
	Current    bool   `json:"current"`
}

type RefreshTokenRecord struct {
	TokenHash         string
	SessionID         string
	FamilyID          string
	UserID            string
	CreatedAt         time.Time
	ExpiresAt         time.Time
	RotatedAt         *time.Time
	GraceUntil        *time.Time
	GraceNextTokenEnc string
	GraceUsedCount    int
	RevokedAt         *time.Time
}

type VaultKDFParams struct {
	Alg        string `json:"alg"`
	Iterations int    `json:"iterations"`
	SaltB64    string `json:"salt_b64"`
}

type WrappedVMK struct {
	Cipher        string `json:"cipher"`
	IVB64         string `json:"iv_b64"`
	CiphertextB64 string `json:"ciphertext_b64"`
}

type SlotSummary struct {
	Slot      string `json:"slot"`
	Revision  int    `json:"revision"`
	ETag      string `json:"etag"`
	ByteSize  int64  `json:"byte_size"`
	UpdatedAt string `json:"updated_at"`
}

type VaultMetaRecord struct {
	UserID           string
	Initialized      bool
	NextVaultVersion int
	VaultID          string
	VaultVersion     int
	KeyWrapVersion   int
	KDF              VaultKDFParams
	WrappedVMK       WrappedVMK
	ETag             string
	UpdatedAt        time.Time
}

type VaultMetaResponse struct {
	Format         string         `json:"format"`
	Version        int            `json:"version"`
	VaultID        string         `json:"vault_id"`
	VaultVersion   int            `json:"vault_version"`
	KeyWrapVersion int            `json:"key_wrap_version"`
	KDF            VaultKDFParams `json:"kdf"`
	WrappedVMK     WrappedVMK     `json:"wrapped_vmk"`
	Slots          []SlotSummary  `json:"slots"`
}

type VaultMetaPutRequest struct {
	Format         string         `json:"format"`
	Version        int            `json:"version"`
	VaultID        string         `json:"vault_id"`
	VaultVersion   int            `json:"vault_version"`
	KeyWrapVersion int            `json:"key_wrap_version"`
	KDF            VaultKDFParams `json:"kdf"`
	WrappedVMK     WrappedVMK     `json:"wrapped_vmk"`
}

// EncryptedSlotEnvelope represents the outer JSON envelope validated by the server
// without ever knowing plaintext contents or encryption keys.
type EncryptedSlotEnvelope struct {
	Format        string `json:"format"`
	Version       int    `json:"version"`
	VaultID       string `json:"vault_id"`
	VaultVersion  int    `json:"vault_version"`
	Slot          string `json:"slot"`
	SchemaVersion int    `json:"schema_version"`
	Revision      int    `json:"revision"`
	Encoding      string `json:"encoding"`
	KDFSubkey     string `json:"kdf_subkey,omitempty"`
	KDFInfo       string `json:"kdf_info,omitempty"`
	HKDFSaltB64   string `json:"hkdf_salt_b64"`
	Cipher        string `json:"cipher"`
	IVB64         string `json:"iv_b64"`
	CiphertextB64 string `json:"ciphertext_b64"`
}

type VaultBlobRecord struct {
	UserID       string
	Slot         string
	VaultVersion int
	Revision     int
	ETag         string
	Payload      []byte
	ByteSize     int64
	SHA256Hex    string
	UpdatedAt    time.Time
}

type QuotaStatus struct {
	ActiveBytes         int64 `json:"active_bytes"`
	SnapshotBytes       int64 `json:"snapshot_bytes"`
	TotalBytes          int64 `json:"total_bytes"`
	MaxStorageBytes     int64 `json:"max_storage_bytes"`
	MaxPayloadBytes     int64 `json:"max_payload_bytes"`
	SlotCount           int   `json:"slot_count"`
	MaxSlots            int   `json:"max_slots"`
	SnapshotCount       int   `json:"snapshot_count"`
	MaxSnapshotsPerSlot int   `json:"max_snapshots_per_slot"`
}

type SlotPutResponse struct {
	Slot         string      `json:"slot"`
	VaultVersion int         `json:"vault_version"`
	Revision     int         `json:"revision"`
	ETag         string      `json:"etag"`
	ByteSize     int64       `json:"byte_size"`
	UpdatedAt    string      `json:"updated_at"`
	Quota        QuotaStatus `json:"quota"`
}

type IdempotencyRecord struct {
	StatusCode    int
	ETag          string
	VaultVersion  int
	Revision      int
	RequestSHA256 string
	ResponseJSON  []byte
	ExpiresAt     time.Time
}

// --- Admin Console & Audit Domain Types (Zero-Knowledge Metadata Only) ---

type AuditLogEntry struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"created_at"`
	Actor     string `json:"actor"`
	ActorType string `json:"actor_type"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
	UserID    string `json:"-"`
}

type AuditLogFilter struct {
	Query     string
	ActorType string
	Action    string
	Status    string
	From      string
	To        string
	Limit     int
	Offset    int
}

type AuditActionCount struct {
	Action string `json:"action"`
	Count  int64  `json:"count"`
}

type AuditLogSummary struct {
	TotalFiltered    int64              `json:"total_filtered"`
	ByStatus         map[string]int64   `json:"by_status"`
	TopActions       []AuditActionCount `json:"top_actions"`
	AvailableActions []string           `json:"available_actions"`
}

type AdminTopConsumer struct {
	UserID         string  `json:"user_id"`
	Email          string  `json:"email"`
	TotalBytes     int64   `json:"total_bytes"`
	QuotaBytes     int64   `json:"quota_bytes"`
	UtilizationPct float64 `json:"utilization_pct"`
	Status         string  `json:"status"`
	SlotCount      int     `json:"slot_count"`
	SnapshotCnt    int     `json:"snapshot_count"`
	VaultVersion   int     `json:"vault_version"`
}

type DBSizeStats struct {
	MainBytes     int64  `json:"db_main_bytes"`
	WalBytes      int64  `json:"db_wal_bytes"`
	ShmBytes      int64  `json:"db_shm_bytes"`
	FileBytes     int64  `json:"db_file_bytes"`
	FreelistBytes int64  `json:"db_freelist_bytes"`
	PageSize      int64  `json:"db_page_size"`
	PageCount     int64  `json:"db_page_count"`
	FreelistCount int64  `json:"db_freelist_count"`
	JournalMode   string `json:"journal_mode,omitempty"`
}

type AdminOverviewStats struct {
	TotalUsers           int64              `json:"total_users"`
	SuspendedUsers       int64              `json:"suspended_users"`
	InitializedVaults    int64              `json:"initialized_vaults"`
	ActiveSessions       int64              `json:"active_sessions"`
	ActiveUsers24h       int64              `json:"active_users_24h"`
	ActiveUsers7d        int64              `json:"active_users_7d"`
	ActiveUsers30d       int64              `json:"active_users_30d"`
	TotalActiveBytes     int64              `json:"total_active_bytes"`
	TotalSnapBytes       int64              `json:"total_snapshot_bytes"`
	TotalStorageBytes    int64              `json:"total_storage_bytes"`
	TotalSlots           int64              `json:"total_slots"`
	TotalSnapshots       int64              `json:"total_snapshots"`
	SyncsLast24h         int64              `json:"syncs_last_24h"`
	AuditEvents24h       int64              `json:"audit_events_24h"`
	AuditErrors24h       int64              `json:"audit_errors_24h"`
	DBFileBytes          int64              `json:"db_file_bytes"`
	DBMainBytes          int64              `json:"db_main_bytes"`
	DBWalBytes           int64              `json:"db_wal_bytes"`
	DBShmBytes           int64              `json:"db_shm_bytes"`
	DBFreelistBytes      int64              `json:"db_freelist_bytes"`
	DBPageSize           int64              `json:"db_page_size"`
	DBPageCount          int64              `json:"db_page_count"`
	DBFreelistCount      int64              `json:"db_freelist_count"`
	TableRowCounts       map[string]int64   `json:"table_row_counts"`
	LastGCAt             *string            `json:"last_gc_at"`
	LastCheckpointAt     *string            `json:"last_checkpoint_at"`
	LastBackupAt         *string            `json:"last_backup_at"`
	MaxUsers             int                `json:"max_users"`
	MaxTotalStorageBytes int64              `json:"max_total_storage_bytes"`
	TopConsumers         []AdminTopConsumer `json:"top_consumers"`
}

type AdminActiveUsers struct {
	D1  int64 `json:"d1"`
	D7  int64 `json:"d7"`
	D30 int64 `json:"d30"`
}

type AdminTrendPoint struct {
	Date        string `json:"date"`
	NewUsers    int64  `json:"new_users"`
	Logins      int64  `json:"logins"`
	SyncUploads int64  `json:"sync_uploads"`
	AuditOK     int64  `json:"audit_ok"`
	AuditWarn   int64  `json:"audit_warn"`
	AuditError  int64  `json:"audit_error"`
}

type AdminQuotaBucket struct {
	Bucket     string `json:"bucket"`
	MinPct     int    `json:"min_pct"`
	MaxPct     int    `json:"max_pct"`
	UserCount  int64  `json:"user_count"`
	TotalBytes int64  `json:"total_bytes"`
}

type AdminAuditWindowSummary struct {
	Total        int64              `json:"total"`
	OK           int64              `json:"ok"`
	Warn         int64              `json:"warn"`
	Error        int64              `json:"error"`
	ErrorRatePct float64            `json:"error_rate_pct"`
	TopActions   []AuditActionCount `json:"top_actions"`
}

type AdminAnalytics struct {
	Days               int                     `json:"days"`
	GeneratedAt        string                  `json:"generated_at"`
	ActiveUsers        AdminActiveUsers        `json:"active_users"`
	Trends             []AdminTrendPoint       `json:"trends"`
	QuotaBuckets       []AdminQuotaBucket      `json:"quota_buckets"`
	AuditSummaryWindow AdminAuditWindowSummary `json:"audit_summary_window"`
}

type AdminUserSummary struct {
	ID                  string  `json:"id"`
	Email               string  `json:"email"`
	Status              string  `json:"status"`
	DisabledAt          *string `json:"disabled_at"`
	CreatedAt           string  `json:"created_at"`
	UpdatedAt           string  `json:"updated_at"`
	VaultInitialized    bool    `json:"vault_initialized"`
	VaultVersion        int     `json:"vault_version"`
	ActiveBytes         int64   `json:"active_bytes"`
	SnapshotBytes       int64   `json:"snapshot_bytes"`
	TotalBytes          int64   `json:"total_bytes"`
	EffectiveQuota      int64   `json:"effective_quota_bytes"`
	CustomQuotaBytes    *int64  `json:"custom_quota_bytes"`
	QuotaUtilizationPct float64 `json:"quota_utilization_pct"`
	SlotCount           int     `json:"slot_count"`
	SnapshotCount       int     `json:"snapshot_count"`
	ActiveSessions      int     `json:"active_sessions"`
	LastSyncAt          *string `json:"last_sync_at"`
	LastActiveAt        *string `json:"last_active_at"`
}

type AdminSlotMeta struct {
	Slot               string `json:"slot"`
	VaultVersion       int    `json:"vault_version"`
	SchemaVersion      int    `json:"schema_version"`
	Revision           int    `json:"revision"`
	ETag               string `json:"etag"`
	ByteSize           int64  `json:"byte_size"`
	SHA256Prefix       string `json:"sha256_prefix"`
	CipherFingerprint  string `json:"cipher_fingerprint"`
	IsOpaqueCiphertext bool   `json:"is_opaque_ciphertext"`
	UpdatedAt          string `json:"updated_at"`
}

type AdminSnapshotMeta struct {
	ID                 int64  `json:"id"`
	Slot               string `json:"slot"`
	VaultVersion       int    `json:"vault_version"`
	SchemaVersion      int    `json:"schema_version"`
	Revision           int    `json:"revision"`
	ETag               string `json:"etag"`
	ByteSize           int64  `json:"byte_size"`
	SHA256Prefix       string `json:"sha256_prefix"`
	CipherFingerprint  string `json:"cipher_fingerprint"`
	IsOpaqueCiphertext bool   `json:"is_opaque_ciphertext"`
	CreatedAt          string `json:"created_at"`
}

type AdminSessionRecord struct {
	ID         string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

type AdminSessionInfo struct {
	ID         string `json:"id"`
	IsCurrent  bool   `json:"is_current"`
	IP         string `json:"ip"`
	UserAgent  string `json:"user_agent"`
	CreatedAt  string `json:"created_at"`
	LastSeenAt string `json:"last_seen_at"`
	ExpiresAt  string `json:"expires_at"`
}

type AdminUserDetail struct {
	User           AdminUserSummary    `json:"user"`
	VaultID        string              `json:"vault_id"`
	KeyWrapVersion int                 `json:"key_wrap_version"`
	KDFAlg         string              `json:"kdf_alg"`
	KDFIterations  int                 `json:"kdf_iterations"`
	Slots          []AdminSlotMeta     `json:"slots"`
	Snapshots      []AdminSnapshotMeta `json:"snapshots"`
	Sessions       []SessionInfo       `json:"sessions"`
	RecentAudit    []AuditLogEntry     `json:"recent_audit"`
}

type AdminSlotStorageBreakdown struct {
	Slot          string `json:"slot"`
	ActiveCount   int64  `json:"active_count"`
	ActiveBytes   int64  `json:"active_bytes"`
	SnapshotCount int64  `json:"snapshot_count"`
	SnapshotBytes int64  `json:"snapshot_bytes"`
}

type AdminReclaimableCounts struct {
	ExpiredOTPs            int64 `json:"expired_otps"`
	ExpiredSessions        int64 `json:"expired_sessions"`
	ExpiredRefreshTokens   int64 `json:"expired_refresh_tokens"`
	ExpiredIdempotencyKeys int64 `json:"expired_idempotency_keys"`
	ExpiredGraceTokens     int64 `json:"expired_grace_tokens"`
	ExpiredAdminRevoked    int64 `json:"expired_admin_revoked"`
	OldAuditLogs           int64 `json:"old_audit_logs"`
	TotalRows              int64 `json:"total_rows"`
	EstimatedReclaimBytes  int64 `json:"estimated_reclaim_bytes"`
}

type AdminSQLiteMetrics struct {
	JournalMode   string `json:"journal_mode"`
	PageSize      int64  `json:"page_size"`
	PageCount     int64  `json:"page_count"`
	FreelistCount int64  `json:"freelist_count"`
	SecureDelete  bool   `json:"secure_delete"`
	FileBacked    bool   `json:"file_backed"`
}

type AdminMaintenanceMeta struct {
	LastGCAt             *string `json:"last_gc_at"`
	LastCheckpointAt     *string `json:"last_checkpoint_at"`
	LastBackupAt         *string `json:"last_backup_at"`
	EstimatedBackupBytes int64   `json:"estimated_backup_bytes"`
}

type AdminStorageStats struct {
	DBFileBytes          int64                       `json:"db_file_bytes"`
	DBMainBytes          int64                       `json:"db_main_bytes"`
	DBWalBytes           int64                       `json:"db_wal_bytes"`
	DBShmBytes           int64                       `json:"db_shm_bytes"`
	DBFreelistBytes      int64                       `json:"db_freelist_bytes"`
	MaxTotalStorageBytes int64                       `json:"max_total_storage_bytes"`
	TotalActiveBytes     int64                       `json:"total_active_bytes"`
	TotalSnapBytes       int64                       `json:"total_snapshot_bytes"`
	TotalStorageBytes    int64                       `json:"total_storage_bytes"`
	TotalSlots           int64                       `json:"total_slots"`
	TotalSnapshots       int64                       `json:"total_snapshots"`
	BySlot               []AdminSlotStorageBreakdown `json:"by_slot"`
	Reclaimable          AdminReclaimableCounts      `json:"reclaimable"`
	SQLite               AdminSQLiteMetrics          `json:"sqlite"`
	TableRowCounts       map[string]int64            `json:"table_row_counts"`
	Maintenance          AdminMaintenanceMeta        `json:"maintenance"`
}

type SecurityCheckItem struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Status   string `json:"status"` // pass | warn | fail
	Detail   string `json:"detail"`
	Value    string `json:"value"`
}
