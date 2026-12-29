package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
)

var ErrContextOverflow = errors.New("context length exceeded")

var errStreamCut = errors.New("model stream ended early")

// usageLimitCode is how the enterprise relay says that a person used up their tokens. Its message is for them.
const usageLimitCode = "usage_limit"

var errStalled = errors.New("model stopped responding")

// connError is a failure of the connection to the gateway, as opposed to an answer from it.
type connError struct{ error }

func (e connError) Unwrap() error { return e.error }

// Explain turns a failed model call into a stable code and a sentence for people. The error itself is the detail.
func Explain(err error) (code, message string) {
	var api *APIError
	var conn connError
	switch {
	case errors.Is(err, ErrContextOverflow):
		return "context_full", "This conversation no longer fits in the model's context. Compact it, or continue with a model that has a larger one."
	case errors.As(err, &api):
		switch {
		case api.Code == usageLimitCode:
			return usageLimitCode, api.Message
		case api.Status == http.StatusUnauthorized || api.Status == http.StatusForbidden:
			return "auth", "The model gateway refused access. Check its API key."
		case api.Status == http.StatusNotFound:
			return "model_missing", "The model gateway does not offer this model. Continue with another one."
		case isBusy(err):
			return "busy", "The model is busy with other requests. Wait a moment, or continue with another model."
		case api.Status >= 500 || api.Status == http.StatusRequestTimeout:
			return "gateway", "The model gateway had a problem. This is usually temporary."
		}
		return "rejected", "The model gateway did not accept the request. Another model may."
	case errors.Is(err, ErrRunaway):
		return "runaway", "The model kept writing the same text."
	case errors.Is(err, errStalled):
		return "stalled", "The model stopped responding."
	case isUnreachable(err):
		return "offline", "The model gateway cannot be reached. Check the network connection."
	case errors.Is(err, errStreamCut) || errors.As(err, &conn):
		return "dropped", "The connection to the model dropped."
	}
	return "failed", "The model request failed."
}

// isUnreachable reports whether no connection to the gateway could be made at all.
func isUnreachable(err error) bool {
	var dns *net.DNSError
	var op *net.OpError
	return errors.As(err, &dns) || errors.As(err, &op) && op.Op == "dial"
}

// APIError is a failure reported by the model gateway.
type APIError struct {
	Status  int
	Message string
	Code    string // the gateway's own name for the failure, if it sent one
}

func (e *APIError) Error() string {
	if e.Status == 0 {
		return "model gateway: " + e.Message
	}
	return fmt.Sprintf("model gateway returned %d: %s", e.Status, e.Message)
}

func newAPIError(status int, body string) error {
	msg := strings.TrimSpace(body)
	if isContextOverflow(status, msg) {
		return fmt.Errorf("%w: %s", ErrContextOverflow, msg)
	}
	code := ""
	var wrapped struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Code    any             `json:"code"`
	}
	if json.Unmarshal([]byte(msg), &wrapped) == nil {
		var inner struct {
			Message string `json:"message"`
			Code    any    `json:"code"` // some gateways send a number
		}
		switch {
		case json.Unmarshal(wrapped.Error, &inner) == nil && inner.Message != "":
			msg = inner.Message
			code, _ = inner.Code.(string)
		case wrapped.Message != "":
			msg = wrapped.Message
			code, _ = wrapped.Code.(string)
		}
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &APIError{Status: status, Message: msg, Code: code}
}

// errorCode reads the numeric code of an in-stream error, which some gateways send as a string.
func errorCode(raw json.RawMessage) int {
	var v struct {
		Code json.RawMessage `json:"code"`
	}
	_ = json.Unmarshal(raw, &v)
	var code int
	_ = json.Unmarshal([]byte(strings.Trim(string(v.Code), `"`)), &code)
	return code
}

// isTransient reports whether a retry could succeed: rate limits, gateway failures, and dropped connections.
func isTransient(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, ErrContextOverflow) || errors.Is(err, ErrRunaway) {
		return false
	}
	var api *APIError
	if errors.As(err, &api) {
		return api.Status == http.StatusTooManyRequests || api.Status == http.StatusRequestTimeout || api.Status >= 500
	}
	return true
}

func isBusy(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == http.StatusTooManyRequests
}

func isContextOverflow(status int, body string) bool {
	if status != 0 && status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge {
		return false
	}
	lower := strings.ToLower(body)
	for _, marker := range []string{
		"context_length_exceeded", "contextwindowexceeded", "maximum context length", "context window", "too many tokens",
		"exceeds the available context size", "prompt is too long", "exceeds the maximum number of tokens",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
