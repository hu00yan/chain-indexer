package errcode

import (
	"errors"
	"fmt"
	"net/http"
)

// Code is a stable, machine-readable business error code.
type Code string

const (
	CodeOK              Code = "OK"
	CodeInvalidArgument Code = "INVALID_ARGUMENT"
	CodeNotFound        Code = "NOT_FOUND"
	CodeConflict        Code = "CONFLICT"
	CodeUnavailable     Code = "UNAVAILABLE"
	CodeInternal        Code = "INTERNAL"
	CodeRateLimited     Code = "RATE_LIMITED"
	CodeUnauthorized    Code = "UNAUTHORIZED"
	CodeFailedPrecond   Code = "FAILED_PRECONDITION"
	CodeReorgDetected   Code = "REORG_DETECTED"
	CodeRPCFailover     Code = "RPC_FAILOVER"
)

// Error is a scientific error with code + HTTP status + cause chain.
type Error struct {
	Code    Code
	Message string
	HTTP    int
	Cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

func newError(code Code, httpStatus int, msg string, cause error) *Error {
	return &Error{Code: code, Message: msg, HTTP: httpStatus, Cause: cause}
}

func InvalidArgument(msg string) *Error {
	return newError(CodeInvalidArgument, http.StatusBadRequest, msg, nil)
}

func NotFound(msg string) *Error {
	return newError(CodeNotFound, http.StatusNotFound, msg, nil)
}

func Conflict(msg string) *Error {
	return newError(CodeConflict, http.StatusConflict, msg, nil)
}

func Unavailable(msg string, cause error) *Error {
	return newError(CodeUnavailable, http.StatusServiceUnavailable, msg, cause)
}

func Internal(msg string, cause error) *Error {
	return newError(CodeInternal, http.StatusInternalServerError, msg, cause)
}

func RateLimited(msg string) *Error {
	return newError(CodeRateLimited, http.StatusTooManyRequests, msg, nil)
}

func FailedPrecondition(msg string) *Error {
	return newError(CodeFailedPrecond, http.StatusPreconditionFailed, msg, nil)
}

func ReorgDetected(msg string) *Error {
	return newError(CodeReorgDetected, http.StatusConflict, msg, nil)
}

func RPCFailover(msg string, cause error) *Error {
	return newError(CodeRPCFailover, http.StatusBadGateway, msg, cause)
}

// As extracts *Error from an error chain.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// HTTPStatus returns the mapped status or 500.
func HTTPStatus(err error) int {
	if e, ok := As(err); ok {
		return e.HTTP
	}
	return http.StatusInternalServerError
}
