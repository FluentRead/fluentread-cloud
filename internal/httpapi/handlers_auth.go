package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"fluentread-cloud/internal/domain"
)

const maxAuthBodyBytes int64 = 16 * 1024

type otpRequestPayload struct {
	Email string `json:"email"`
}

type otpVerifyPayload struct {
	Email      string `json:"email"`
	Code       string `json:"code"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
}

type refreshPayload struct {
	RefreshToken string `json:"refresh_token"`
}

type stepUpRequestPayload struct {
	Purpose string `json:"purpose"`
}

type deleteAccountPayload struct {
	Confirm string `json:"confirm"`
	OTPCode string `json:"otp_code"`
}

func (s *Server) handleOTPRequest(w http.ResponseWriter, r *http.Request) {
	var req otpRequestPayload
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	resp, err := s.auth.RequestOTP(r.Context(), req.Email)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func (s *Server) handleOTPVerify(w http.ResponseWriter, r *http.Request) {
	var req otpVerifyPayload
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	resp, err := s.auth.VerifyOTP(r.Context(), req.Email, req.Code, req.DeviceName, req.Platform)
	if err != nil {
		var apiErr *domain.APIError
		if errors.As(err, &apiErr) && apiErr.Code == domain.ErrCodeOTPMaxAttempts {
			s.recordAudit(r, "user", "otp_max_attempts", maskEmailAddress(req.Email), "failed", "otp verification attempts exhausted")
		}
		s.writeError(w, r, err)
		return
	}
	s.recordAuditForUser(r, "user", "auth_login", maskEmailAddress(resp.User.Email), resp.User.ID, "ok", "session created")
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleStepUpRequest(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	var req stepUpRequestPayload
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	resp, err := s.auth.RequestStepUpOTP(r.Context(), principal.UserID, req.Purpose)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshPayload
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	resp, err := s.auth.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		var apiErr *domain.APIError
		if errors.As(err, &apiErr) && apiErr.Code == domain.ErrCodeRefreshTokenReuse {
			s.recordAudit(r, "user", "refresh_token_reuse", "session_family", "failed", "replayed refresh token revoked session family")
		}
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	resp, err := s.auth.ListSessions(r.Context(), principal.UserID, principal.SessionID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	sessionID := strings.TrimSpace(r.PathValue("id"))
	if sessionID == "" {
		s.writeError(w, r, domain.ErrInvalidRequest("session id is required", nil))
		return
	}
	if err := s.auth.RevokeUserSession(r.Context(), principal.UserID, sessionID); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	if err := s.auth.Logout(r.Context(), principal.SessionID); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLogoutAll(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	if err := s.auth.LogoutAll(r.Context(), principal.UserID); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	var req deleteAccountPayload
	if err := decodeJSONBody(w, r, maxAuthBodyBytes, &req); err != nil {
		s.writeError(w, r, err)
		return
	}
	if err := s.auth.DeleteAccount(r.Context(), principal.UserID, req.Confirm, req.OTPCode); err != nil {
		s.writeError(w, r, err)
		return
	}
	s.recordAuditForUser(r, "user", "account_delete", principal.UserID, principal.UserID, "ok", "self-service account deletion")
	w.WriteHeader(http.StatusNoContent)
}
