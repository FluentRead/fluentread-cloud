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
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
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
