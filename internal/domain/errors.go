package domain

import (
	"errors"
	"fmt"
)

type ErrorCode string

const (
	ErrBadRequest                  ErrorCode = "ERR_BAD_REQUEST"
	ErrNotFound                    ErrorCode = "ERR_NOT_FOUND"
	ErrEventExists                 ErrorCode = "ERR_EVENT_EXISTS"
	ErrInvalidTimeWindow           ErrorCode = "ERR_INVALID_TIME_WINDOW"
	ErrInvalidScaledValue          ErrorCode = "ERR_INVALID_SCALED_VALUE"
	ErrInvalidRiskInterval         ErrorCode = "ERR_INVALID_RISK_INTERVAL"
	ErrIllegalTransition           ErrorCode = "ERR_ILLEGAL_TRANSITION"
	ErrVersionConflict             ErrorCode = "ERR_VERSION_CONFLICT"
	ErrStoreBusy                   ErrorCode = "ERR_STORE_BUSY"
	ErrSourceSequenceStale         ErrorCode = "ERR_SOURCE_SEQUENCE_STALE"
	ErrSourceSequenceCollision     ErrorCode = "ERR_SOURCE_SEQUENCE_COLLISION"
	ErrIdempotencyReuse            ErrorCode = "ERR_IDEMPOTENCY_REUSE"
	ErrTooEarly                    ErrorCode = "ERR_DECISION_TOO_EARLY"
	ErrFrozenSnapshotConflict      ErrorCode = "ERR_FROZEN_SNAPSHOT_CONFLICT"
	ErrHealthContradiction         ErrorCode = "ERR_HEALTH_CONTRADICTION"
	ErrAuthorizationDigestMismatch ErrorCode = "ERR_AUTHORIZATION_DIGEST_MISMATCH"
	ErrSchemaUnsupported           ErrorCode = "ERR_SCHEMA_UNSUPPORTED"
	ErrRecoveryFailed              ErrorCode = "ERR_RECOVERY_FAILED"
)

type DomainError struct {
	Code      ErrorCode
	Message   string
	Retryable bool
	Cause     error
}

func (e *DomainError) Error() string {
	if e.Message == "" {
		return string(e.Code)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *DomainError) Unwrap() error {
	return e.Cause
}

func NewError(code ErrorCode, message string) *DomainError {
	return &DomainError{Code: code, Message: message}
}

func WrapError(code ErrorCode, message string, cause error) *DomainError {
	return &DomainError{Code: code, Message: message, Cause: cause}
}

func RetryableError(code ErrorCode, message string, cause error) *DomainError {
	return &DomainError{Code: code, Message: message, Retryable: true, Cause: cause}
}

func ErrorCodeOf(err error) ErrorCode {
	var target *DomainError
	if errors.As(err, &target) {
		return target.Code
	}
	return ErrBadRequest
}

func IsCode(err error, code ErrorCode) bool {
	var target *DomainError
	return errors.As(err, &target) && target.Code == code
}
