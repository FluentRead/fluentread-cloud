package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"fluentread-cloud/internal/domain"
	"fluentread-cloud/internal/mailer"
)

type errorEnvelope struct {
	Error *domain.APIError `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRawJSON(w http.ResponseWriter, status int, raw []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *domain.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status == http.StatusTooManyRequests {
			if sec, ok := apiErr.Details["retry_after_sec"].(int); ok && sec > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(sec))
			}
		}
		writeJSON(w, apiErr.Status, errorEnvelope{Error: apiErr})
		return
	}

	if s.logger != nil {
		errMsg := err.Error()
		if strings.Contains(errMsg, "send otp email:") || strings.Contains(errMsg, "smtp ") || strings.Contains(errMsg, "resend ") {
			errMsg = mailer.SanitizeError(err)
		}
		attrs := []any{
			slog.String("error", errMsg),
		}
		if r != nil {
			attrs = append(attrs,
				slog.String("request_id", requestIDFromContext(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
			)
		}
		s.logger.Error("http_internal_error", attrs...)
	}

	writeJSON(w, http.StatusInternalServerError, errorEnvelope{
		Error: &domain.APIError{
			Status:  http.StatusInternalServerError,
			Code:    domain.ErrCodeInternal,
			Message: "internal server error",
		},
	})
}

func readLimitedBody(w http.ResponseWriter, r *http.Request, maxBytes int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, domain.ErrPayloadTooLarge(maxBytes)
		}
		return nil, domain.ErrInvalidRequest("failed to read request body", nil)
	}
	return body, nil
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	raw, err := readLimitedBody(w, r, maxBytes)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return domain.ErrInvalidRequest("request body is required", nil)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return domain.ErrInvalidRequest("invalid JSON request body", nil)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return domain.ErrInvalidRequest("request body must contain a single JSON object", nil)
	}
	return nil
}

// decodeOptionalJSONBody behaves like decodeJSONBody when a body is present, and succeeds
// as a no-op when the request body is empty or whitespace-only.
func decodeOptionalJSONBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	if r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	raw, err := readLimitedBody(w, r, maxBytes)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return domain.ErrInvalidRequest("invalid JSON request body", nil)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return domain.ErrInvalidRequest("request body must contain a single JSON object", nil)
	}
	return nil
}
