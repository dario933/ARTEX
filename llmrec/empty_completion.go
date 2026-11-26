package llmrec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// errEmptyCompletion is the fallback when a stream ended "successfully" but
// produced no observable output and no embedded error could be recovered from
// the raw capture (e.g. body recording was off).
var errEmptyCompletion = errors.New("llmrec: provider returned 200 OK but produced no output (no text, no tool call, zero usage); the response may have been swallowed by a gateway or safety policy")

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
	if msg := sseEmbeddedError(capt.RawResponse()); msg != "" {
		return fmt.Errorf("llmrec: provider returned 200 OK but produced no output; the response carried an embedded provider error: %s", msg)
	}
	return errEmptyCompletion
}

// sseEmbeddedError scans a raw SSE response body for a top-level "error" object
// embedded in a data: frame and returns a compact, human-readable description,
// or "" when no such error frame is present.
//
// Only the head of the body is scanned: an error frame arrives early (before any
// content), and bounding the scan keeps a runaway successful stream from being
// copied and searched in full.
func sseEmbeddedError(raw string) string {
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
		var b strings.Builder
		if e.Code != nil {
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
		return b.String()
	}
	return ""
}
