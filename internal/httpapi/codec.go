package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

type errorResponse struct {
	Code         domain.ErrorCode `json:"code"`
	Message      string           `json:"message"`
	EventID      string           `json:"event_id,omitempty"`
	EventVersion int64            `json:"event_version,omitempty"`
	Retryable    bool             `json:"retryable"`
}

func decodeJSON(request *http.Request, destination any) error {
	request.Body = http.MaxBytesReader(nil, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return domain.WrapError(domain.ErrBadRequest, "malformed JSON or unknown field", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return domain.NewError(domain.ErrBadRequest, "request must contain exactly one JSON object")
	}
	return nil
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func writeError(writer http.ResponseWriter, request *http.Request, err error) {
	code := domain.ErrorCodeOf(err)
	status := http.StatusBadRequest
	switch code {
	case domain.ErrNotFound:
		status = http.StatusNotFound
	case domain.ErrEventExists, domain.ErrIdempotencyReuse,
		domain.ErrSourceSequenceCollision, domain.ErrIllegalTransition,
		domain.ErrFrozenSnapshotConflict, domain.ErrAuthorizationDigestMismatch:
		status = http.StatusConflict
	case domain.ErrVersionConflict, domain.ErrStoreBusy:
		status = http.StatusConflict
	case domain.ErrTooEarly:
		status = http.StatusPreconditionFailed
	case domain.ErrRecoveryFailed, domain.ErrSchemaUnsupported:
		status = http.StatusServiceUnavailable
	}
	var detail *domain.DomainError
	retryable := false
	message := err.Error()
	if errors.As(err, &detail) {
		retryable = detail.Retryable
		message = detail.Message
	}
	writeJSON(writer, status, errorResponse{
		Code:      code,
		Message:   message,
		EventID:   request.PathValue("id"),
		Retryable: retryable,
	})
}

func expectedVersion(request *http.Request) (int64, error) {
	raw := request.Header.Get("If-Match-Version")
	if raw == "" {
		return 0, domain.NewError(domain.ErrBadRequest, "If-Match-Version header is required")
	}
	version, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || version <= 0 {
		return 0, domain.NewError(domain.ErrBadRequest, "If-Match-Version must be a positive integer")
	}
	return version, nil
}

func positiveInt(raw, name string) (int, error) {
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, domain.NewError(domain.ErrBadRequest, name+" must be a positive integer")
	}
	return value, nil
}
