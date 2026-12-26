package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type sandboxPolicyContextKey struct{}

// WithSandboxPolicy attaches the active sandbox policy to ctx for in-process tool introspection.
func WithSandboxPolicy(ctx context.Context, policy string) context.Context {
	pol := strings.ToLower(strings.TrimSpace(policy))
	return context.WithValue(ctx, sandboxPolicyContextKey{}, pol)
}

// SandboxPolicyFromContext retrieves the active sandbox policy from ctx, or "" if unset.
func SandboxPolicyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if pol, ok := ctx.Value(sandboxPolicyContextKey{}).(string); ok {
		return pol
	}
	return ""
}

// RejectionDetail is the machine-readable payload embedded inside a RejectionEnvelope.
type RejectionDetail struct {
	Code         string   `json:"code"`
	Message      string   `json:"message"`
	Hint         string   `json:"hint"`
	Alternatives []string `json:"alternatives,omitempty"`
}

// RejectionEnvelope is the structured JSON payload returned to the LLM when a tool call is rejected.
type RejectionEnvelope struct {
	OK    bool            `json:"ok"`
	Error RejectionDetail `json:"error"`
}

// RejectionError represents a non-dead-end tool, sandbox, or policy rejection.
// Its Error() method returns Message so existing error substring assertions remain intact,
// while FormatForModel serializes the full structured RejectionEnvelope with actionable hints.
type RejectionError struct {
	Code         string
	Message      string
	Hint         string
	Alternatives []string
	Err          error
}

// NewRejectionError constructs a structured RejectionError.
func NewRejectionError(code, message, hint string, alternatives ...string) *RejectionError {
	return &RejectionError{
		Code:         code,
		Message:      message,
		Hint:         hint,
		Alternatives: alternatives,
	}
}

// Error implements the error interface.
func (e *RejectionError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Unwrap returns the underlying wrapped error, if any.
func (e *RejectionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Envelope converts the RejectionError into a structured RejectionEnvelope.
func (e *RejectionError) Envelope() RejectionEnvelope {
	var alts []string
	if len(e.Alternatives) > 0 {
		alts = append([]string(nil), e.Alternatives...)
	}
	return RejectionEnvelope{
		OK: false,
		Error: RejectionDetail{
			Code:         e.Code,
			Message:      e.Message,
			Hint:         e.Hint,
			Alternatives: alts,
		},
	}
}

// FormatForModel serializes err for the model's ToolObservation.
// Structured RejectionErrors emit deterministic JSON envelopes; plain errors fall back to "Error: <msg>".
func FormatForModel(err error) string {
	if err == nil {
		return ""
	}
	var rej *RejectionError
	if errors.As(err, &rej) && rej != nil {
		if b, marshalErr := json.Marshal(rej.Envelope()); marshalErr == nil {
			return string(b)
		}
	}
	return fmt.Sprintf("Error: %s", err.Error())
}
