package llmrec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// errEmptyCompletion is the fallback when a stream ended "successfully" but
// produced no observable output and no embedded error could be recovered from
// the raw capture (e.g. body recording was off).
var errEmptyCompletion = errors.New("llmrec: provider returned 200 OK but produced no output (no text, no tool call, zero usage); the response may have been swallowed by a gateway or safety policy")

// EmbeddedProviderError represents a provider/gateway error embedded inside an
// HTTP 200 SSE stream (such as OpenRouter's choices:[] + top-level "error").
// It implements HTTPStatus() int so failover pools and retry classifiers can
// inspect the embedded numeric HTTP status directly.
type EmbeddedProviderError struct {
	Status  int
	Message string
}

func (e *EmbeddedProviderError) Error() string {
	return fmt.Sprintf("llmrec: provider returned 200 OK but produced no output; the response carried an embedded provider error: %s", e.Message)
}

func (e *EmbeddedProviderError) HTTPStatus() int {
	return e.Status
}

// diagnoseEmptyCompletion decides what happened when a Stream call ended
// without error but produced no text, no thinking, no tool call, no stop
// reason and zero usage. Two causes:
//
//  1. A gateway (notably OpenRouter) returned HTTP 200 with an error object
//     embedded in an SSE data: frame — choices:[] alongside top-level
//     "error":{...}. Norma's frame parser treats such a frame as yielding no
//     events, so the stream surfaces as a clean empty completion and the turn
//     ends as ReasonCompleted ("terminal state completed") with an empty
//     summary. That is the silent swallow this exists to break: the raw wire
//     body still carries the real provider error, so recover it.
//  2. The response was genuinely empty for a reason the body doesn't explain.
//
// Either way the caller surfaces the returned error so the harness ends the
// turn as model_error and the ledger records status=error, instead of logging
// a 0-token "ok" row and a misleading "completed" terminal.
func diagnoseEmptyCompletion(ctx context.Context, capt *Capture) error {
	if capt == nil {
		return errEmptyCompletion
	}
	if msg, status := parseEmbeddedSSEError(capt.RawResponse()); msg != "" {
		return &EmbeddedProviderError{Status: status, Message: msg}
	}
	return errEmptyCompletion
}

func parseEmbeddedHTTPStatus(code any) int {
	switch v := code.(type) {
	case float64:
		n := int(v)
		if float64(n) == v && n >= 100 && n <= 599 {
			return n
		}
	case int:
		if v >= 100 && v <= 599 {
			return v
		}
	case int64:
		if v >= 100 && v <= 599 {
			return int(v)
		}
	case json.Number:
		if n, err := strconv.Atoi(strings.TrimSpace(v.String())); err == nil && n >= 100 && n <= 599 {
			return n
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 100 && n <= 599 {
			return n
		}
	}
	return 0
}

// sseEmbeddedError scans a raw SSE response body for a top-level "error" object
// embedded in a data: frame and returns a compact, human-readable description,
// or "" when no such error frame is present.
func sseEmbeddedError(raw string) string {
	msg, _ := parseEmbeddedSSEError(raw)
	return msg
}

// parseEmbeddedSSEError scans a raw SSE response body for a top-level "error"
// object embedded in a data: frame and returns its formatted description and
// numeric HTTP status code (0 when absent or non-HTTP-status).
//
// Only the head of the body is scanned: an error frame arrives early (before any
// content), and bounding the scan keeps a runaway successful stream from being
// copied and searched in full.
func parseEmbeddedSSEError(raw string) (string, int) {
	const scanLimit = 64 << 10
	if len(raw) > scanLimit {
		raw = raw[:scanLimit]
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		// Cheap prefilter before unmarshalling a potentially large frame.
		if !strings.Contains(payload, `"error"`) {
			continue
		}
		var frame struct {
			Error struct {
				Code     any             `json:"code"`
				Type     string          `json:"type"`
				Message  string          `json:"message"`
				Metadata json.RawMessage `json:"metadata"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(payload), &frame) != nil {
			continue
		}
		e := frame.Error
		if e.Message == "" && e.Type == "" && e.Code == nil {
			continue
		}
		status := parseEmbeddedHTTPStatus(e.Code)
		var b strings.Builder
		if status > 0 {
			fmt.Fprintf(&b, "status %d: ", status)
		} else if e.Code != nil {
			fmt.Fprintf(&b, "(%v) ", e.Code)
		}
		msg := e.Message
		if msg == "" {
			msg = e.Type
		}
		if msg == "" {
			msg = "embedded error (message unavailable)"
		}
		b.WriteString(msg)
		// The refusal/provider code is what tells a cyber_policy 403 apart from a
		// generic 403, so carry it through when the gateway provides it.
		var meta struct {
			ErrorType    string `json:"error_type"`
			ProviderCode string `json:"provider_code"`
		}
		if len(e.Metadata) > 0 && json.Unmarshal(e.Metadata, &meta) == nil {
			switch {
			case meta.ErrorType != "" && meta.ProviderCode != "":
				fmt.Fprintf(&b, " [error_type=%s provider_code=%s]", meta.ErrorType, meta.ProviderCode)
			case meta.ProviderCode != "":
				fmt.Fprintf(&b, " [provider_code=%s]", meta.ProviderCode)
			case meta.ErrorType != "":
				fmt.Fprintf(&b, " [error_type=%s]", meta.ErrorType)
			}
		}
		return b.String(), status
	}
	return "", 0
}
