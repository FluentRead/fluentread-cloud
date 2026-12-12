package service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"fluentread-cloud/internal/domain"
)

func TestValidateSlotEnvelopeRejectsMalformedAndUnknownFields(t *testing.T) {
	salt := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x01}, 32))
	iv := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x02}, 12))
	ct := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x03}, 32))

	base := func() domain.EncryptedSlotEnvelope {
		return domain.EncryptedSlotEnvelope{
			Format:        domain.VaultSlotFormat,
			Version:       1,
			VaultID:       "550e8400-e29b-41d4-a716-446655440000",
			VaultVersion:  1,
			Slot:          "settings",
			SchemaVersion: 1,
			Revision:      1,
			Encoding:      "json",
			KDFSubkey:     "hkdf-sha256",
			HKDFSaltB64:   salt,
			Cipher:        "AES-256-GCM",
			IVB64:         iv,
			CiphertextB64: ct,
		}
	}

	raw, _ := json.Marshal(base())
	_, canonical, err := validateSlotEnvelope(raw, "settings", 1)
	if err != nil {
		t.Fatalf("valid envelope rejected: %v", err)
	}
	if !bytes.Equal(canonical, raw) {
		t.Fatalf("expected canonical marshaled JSON to match struct encoding")
	}

	// Reject unknown/smuggled unencrypted fields!
	smuggled := `{"format":"fluentread-e2ee-slot","version":1,"vault_id":"550e8400-e29b-41d4-a716-446655440000","vault_version":1,"slot":"settings","schema_version":1,"revision":1,"encoding":"json","kdf_subkey":"hkdf-sha256","hkdf_salt_b64":"` + salt + `","cipher":"AES-256-GCM","iv_b64":"` + iv + `","ciphertext_b64":"` + ct + `","smuggled_plaintext":"secret"}`
	if _, _, err := validateSlotEnvelope([]byte(smuggled), "settings", 1); err == nil {
		t.Fatal("expected unknown field smuggled_plaintext to be rejected")
	}

	// Reject trailing garbage JSON object.
	trailing := append(append([]byte{}, raw...), []byte(`{"extra":true}`)...)
	if _, _, err := validateSlotEnvelope(trailing, "settings", 1); err == nil {
		t.Fatal("expected trailing JSON object to be rejected")
	}

	// Reject non-canonical base64 trailing pad bits (e.g. "AB==" has non-zero low 4 bits in 'B'=1).
	badPad := base()
	badPad.CiphertextB64 = strings.Repeat("AAAA", 5) + "AB=="
	badPadRaw, _ := json.Marshal(badPad)
	if _, _, err := validateSlotEnvelope(badPadRaw, "settings", 1); err == nil {
		t.Fatal("expected non-canonical base64 padding bits to be rejected")
	}

	mutators := map[string]func(*domain.EncryptedSlotEnvelope){
		"bad format":        func(e *domain.EncryptedSlotEnvelope) { e.Format = "other" },
		"bad version":       func(e *domain.EncryptedSlotEnvelope) { e.Version = 2 },
		"bad slot match":    func(e *domain.EncryptedSlotEnvelope) { e.Slot = "vocabulary" },
		"bad vault version": func(e *domain.EncryptedSlotEnvelope) { e.VaultVersion = 2 },
		"bad cipher":        func(e *domain.EncryptedSlotEnvelope) { e.Cipher = "AES-128-CBC" },
		"bad encoding":      func(e *domain.EncryptedSlotEnvelope) { e.Encoding = "raw" },
		"short iv":          func(e *domain.EncryptedSlotEnvelope) { e.IVB64 = base64.StdEncoding.EncodeToString([]byte{1, 2, 3}) },
		"non-base64 salt":   func(e *domain.EncryptedSlotEnvelope) { e.HKDFSaltB64 = "!!!not-b64!!!" },
		"short ciphertext":  func(e *domain.EncryptedSlotEnvelope) { e.CiphertextB64 = base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 4}) },
		"bad kdf_subkey":    func(e *domain.EncryptedSlotEnvelope) { e.KDFSubkey = "md5" },
	}

	for name, fn := range mutators {
		t.Run(name, func(t *testing.T) {
			e := base()
			fn(&e)
			b, _ := json.Marshal(e)
			if _, _, err := validateSlotEnvelope(b, "settings", 1); err == nil {
				t.Fatalf("expected error for %s, got nil", name)
			}
		})
	}
}

func TestValidateClientCoreWireCompatibility(t *testing.T) {
	salt := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 32))
	iv := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 12))
	ct := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x33}, 48))

	// Exact client-core VaultMetaPutRequest using PBKDF2-HMAC-SHA256.
	metaReq := domain.VaultMetaPutRequest{
		Format:         domain.VaultMetaFormat,
		Version:        1,
		VaultID:        "550e8400-e29b-41d4-a716-446655440000",
		VaultVersion:   1,
		KeyWrapVersion: 1,
		KDF: domain.VaultKDFParams{
			Alg:        "PBKDF2-HMAC-SHA256",
			Iterations: 600000,
			SaltB64:    salt,
		},
		WrappedVMK: domain.WrappedVMK{
			Cipher:        "AES-256-GCM",
			IVB64:         iv,
			CiphertextB64: ct,
		},
	}
	if err := validateVaultMetaPut(metaReq); err != nil {
		t.Fatalf("client-core VaultMetaPutRequest rejected: %v", err)
	}

	// Exact client-core EncryptedSlotEnvelope using kdf_info (without kdf_subkey).
	rawSlot := []byte(`{
		"format":"fluentread-e2ee-slot",
		"version":1,
		"vault_id":"550e8400-e29b-41d4-a716-446655440000",
		"vault_version":1,
		"slot":"settings",
		"schema_version":1,
		"revision":1,
		"encoding":"json",
		"kdf_info":"fluentread:e2ee:v1:slot:settings",
		"hkdf_salt_b64":"` + salt + `",
		"cipher":"AES-256-GCM",
		"iv_b64":"` + iv + `",
		"ciphertext_b64":"` + ct + `"
	}`)
	env, canonical, err := validateSlotEnvelope(rawSlot, "settings", 1)
	if err != nil {
		t.Fatalf("client-core EncryptedSlotEnvelope rejected: %v", err)
	}
	if env.KDFInfo != "fluentread:e2ee:v1:slot:settings" || !strings.Contains(string(canonical), `"kdf_info":"fluentread:e2ee:v1:slot:settings"`) {
		t.Fatalf("expected canonical JSON to preserve kdf_info, got %s", string(canonical))
	}
}

func TestIdempotencyKeyValidation(t *testing.T) {
	valid := []string{"a", "req-123_abc:456.789", strings.Repeat("x", 128)}
	for _, k := range valid {
		if !isValidIdempotencyKey(k) {
			t.Fatalf("expected valid idempotency key %q", k)
		}
	}
	invalid := []string{"", strings.Repeat("x", 129), "has space", "bad/slash", "semi;colon", "line\nbreak"}
	for _, k := range invalid {
		if isValidIdempotencyKey(k) {
			t.Fatalf("expected invalid idempotency key %q to be rejected", k)
		}
	}
}
