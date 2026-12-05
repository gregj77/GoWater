package service

import (
	"errors"
	"fmt"
	"strings"

	grpcclient "github.com/gregj77/GoWater/internal/grpc"
)

// FieldError describes one invalid request field. The API layer maps these to
// RFC 9457 problem details.
type FieldError struct {
	Field   string
	Message string
}

// ValidationError carries one or more field validation failures.
type ValidationError struct {
	Errors []FieldError
}

func (e *ValidationError) Error() string {
	if len(e.Errors) == 0 {
		return "validation failed"
	}
	parts := make([]string, 0, len(e.Errors))
	for _, field := range e.Errors {
		parts = append(parts, field.Field+": "+field.Message)
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

func validationError(field, message string) *ValidationError {
	return &ValidationError{Errors: []FieldError{{Field: field, Message: message}}}
}

var (
	// ErrUnknownRule means the rule name is not exposed by the adapter.
	ErrUnknownRule = errors.New("unknown rule")
	// ErrRulesUnavailable means the rules cache is not populated, so GoWater
	// cannot safely compute the full enabled rule mask.
	ErrRulesUnavailable = errors.New("rules are not available yet")

	// Upstream write failures, classified for HTTP status mapping.
	ErrUpstreamRejected    = errors.New("adapter rejected command")
	ErrUpstreamUnavailable = errors.New("adapter unavailable")
	ErrUpstreamTimeout     = errors.New("adapter timeout")
	ErrUpstreamFailed      = errors.New("adapter command failed")
)

func classifyUpstreamWrite(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, grpcclient.ErrWriteTimeout):
		return fmt.Errorf("%w: %v", ErrUpstreamTimeout, err)
	case errors.Is(err, grpcclient.ErrWriteUnavailable):
		return fmt.Errorf("%w: %v", ErrUpstreamUnavailable, err)
	case errors.Is(err, grpcclient.ErrWriteRejected):
		return fmt.Errorf("%w: %v", ErrUpstreamRejected, err)
	default:
		return fmt.Errorf("%w: %v", ErrUpstreamFailed, err)
	}
}
