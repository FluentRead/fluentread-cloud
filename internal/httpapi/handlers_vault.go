package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"fluentread-cloud/internal/domain"
)

const maxMetaBodyBytes int64 = 64 * 1024

type resetVaultPayload struct {
	Confirm              string `json:"confirm"`
	ExpectedVaultVersion int    `json:"expected_vault_version"`
	OTPCode              string `json:"otp_code"`
}

func (s *Server) handleGetVaultMeta(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	meta, etag, err := s.vault.GetMeta(r.Context(), principal.UserID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag)
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) handlePutVaultMeta(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	var req domain.VaultMetaPutRequest
	if err := decodeJSONBody(w, r, maxMetaBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	res, err := s.vault.PutMeta(
		r.Context(),
		principal.UserID,
		r.Header.Get("If-Match"),
		r.Header.Get("If-None-Match"),
		req,
	)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	if res.StatusCode == http.StatusCreated {
		s.recordAuditForUser(r, "user", "vault_init", principal.UserID, principal.UserID, "ok", "vault initialized")
	} else {
		s.recordAuditForUser(r, "user", "key_rewrap", principal.UserID, principal.UserID, "ok", "passphrase key wrap rotated")
	}
	w.Header().Set("ETag", res.ETag)
	writeJSON(w, res.StatusCode, res.Meta)
}

func (s *Server) handleResetVault(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	var req resetVaultPayload
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	nextVV, err := s.vault.ResetVault(
		r.Context(),
		principal.UserID,
		principal.SessionID,
		req.Confirm,
		req.OTPCode,
		req.ExpectedVaultVersion,
	)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.recordAuditForUser(r, "user", "vault_reset", principal.UserID, principal.UserID, "ok", "vault reset via step-up otp")
	writeJSON(w, http.StatusOK, map[string]int{
		"next_vault_version": nextVV,
	})
}

func (s *Server) handleGetSlot(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	slot := r.PathValue("slot")

	blob, err := s.vault.GetSlot(r.Context(), principal.UserID, slot)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	w.Header().Set("ETag", blob.ETag)
	w.Header().Set("X-Vault-Version", strconv.Itoa(blob.VaultVersion))
	w.Header().Set("X-Vault-Revision", strconv.Itoa(blob.Revision))

	if matchesIfNoneMatch(r.Header.Get("If-None-Match"), blob.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	writeRawJSON(w, http.StatusOK, blob.Payload)
}

func (s *Server) handlePutSlot(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	slot := r.PathValue("slot")

	vvHeader := strings.TrimSpace(r.Header.Get("X-Vault-Version"))
	if vvHeader == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("X-Vault-Version header is required", nil))
		return
	}
	vaultVersion, err := strconv.Atoi(vvHeader)
	if err != nil || vaultVersion < 1 {
		s.writeError(w, r, domain.ErrInvalidRequest("X-Vault-Version header must be a positive integer", nil))
		return
	}

	rawBody, err := readLimitedBody(w, r, s.cfg.MaxPayloadBytes)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	res, err := s.vault.PutSlot(
		r.Context(),
		principal.UserID,
		slot,
		vaultVersion,
		r.Header.Get("If-Match"),
		r.Header.Get("If-None-Match"),
		r.Header.Get("Idempotency-Key"),
		rawBody,
	)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	w.Header().Set("ETag", res.ETag)
	w.Header().Set("X-Vault-Version", strconv.Itoa(res.VaultVersion))
	w.Header().Set("X-Vault-Revision", strconv.Itoa(res.Revision))

	if res.ReplayedJSON != nil {
		writeRawJSON(w, res.StatusCode, res.ReplayedJSON)
		return
	}
	writeJSON(w, res.StatusCode, res.Response)
}

func (s *Server) handleDeleteSlot(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	slot := r.PathValue("slot")

	if err := s.vault.DeleteSlot(r.Context(), principal.UserID, slot, r.Header.Get("If-Match")); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetQuota(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	quota, err := s.vault.GetQuota(r.Context(), principal.UserID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, quota)
}

func matchesIfNoneMatch(headerVal, etag string) bool {
	trimmed := strings.TrimSpace(headerVal)
	if trimmed == "" {
		return false
	}
	if trimmed == "*" {
		return true
	}
	for _, part := range strings.Split(trimmed, ",") {
		candidate := strings.TrimSpace(part)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}
