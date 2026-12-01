package llmrec

import (
	"context"
	"errors"
	"io"
	"iter"
	"strings"
	"testing"

	"github.com/Autumn-27/norma/llm"
)

// rawCyberPolicyResponse is the verbatim raw wire body of the openai/gpt-6.2-astra
// call that logged status=ok with 0 tokens (llm_records id=1): three HTTP-200
// attempts, each an SSE data: frame with choices:[] and a top-level error object.
// That is the exact shape the recorder used to log as a clean empty "ok".
const rawCyberPolicyResponse = `===== attempt 1/3 — HTTP 200 =====
: OPENROUTER PROCESSING

data: {"id":"gen-1795664784-XBLdhU2OnnUPzWVvIeqh","object":"chat.completion.chunk","created":1795664784,"model":"openai/gpt-6.2-astra","provider":"OpenAI","choices":[],"error":{"code":403,"message":"This content was flagged for possible cybersecurity risk. If this seems wrong, try rephrasing your request. If you're doing authorized security work that requires more cyber permissive safeguards, apply for Daybreak access via https://platform.openai.com/settings/organization/status-and-access before retrying.","metadata":{"error_type":"refusal","provider_code":"cyber_policy"}}}

===== attempt 2/3 — HTTP 200 =====
data: {"id":"gen-1795664792-KKlNxu83W8DhTKDidiuo","object":"chat.completion.chunk","created":1795664792,"model":"openai/gpt-6.2-astra","provider":"OpenAI","choices":[],"error":{"code":403,"message":"This content was flagged for possible cybersecurity risk. apply for Daybreak access before retrying.","metadata":{"error_type":"refusal","provider_code":"cyber_policy"}}}
`

// The parser recovers the embedded provider error from a 200-with-choices:[] SSE
// body, carrying the human message and the distinguishing refusal/provider code.
func TestSSEEmbeddedErrorRecoversCyberPolicyFrame(t *testing.T) {
	got := sseEmbeddedError(rawCyberPolicyResponse)
	if got == "" {
		t.Fatal("no embedded error recovered from a body that has one")
	}
	for _, want := range []string{"403", "cybersecurity risk", "error_type=refusal", "provider_code=cyber_policy"} {
		if !strings.Contains(got, want) {
			t.Fatalf("recovered %q does not contain %q", got, want)
		}
	}
}

// A normal stream (data frames with choices, no error object) yields no error.
func TestSSEEmbeddedErrorIgnoresNormalStream(t *testing.T) {
	const normal = `data: {"id":"g1","object":"chat.completion.chunk","choices":[{"delta":{"content":"he"}}]}
data: {"id":"g1","object":"chat.completion.chunk","choices":[{"delta":{"content":"llo"},"finish_reason":null}]}
data: [DONE]
`
	if got := sseEmbeddedError(normal); got != "" {
		t.Fatalf("normal stream misread as an error: %q", got)
	}
}

// A body that mentions the word "error" only inside content text is not an error
// frame (the top-level error object is absent), so nothing is reported.
func TestSSEEmbeddedErrorIgnoresErrorWordInContent(t *testing.T) {
	const body = `data: {"id":"g1","choices":[{"delta":{"content":"the error was a typo"}}]}
`
	if got := sseEmbeddedError(body); got != "" {
		t.Fatalf("content text misread as an error: %q", got)
	}
}

// emptyStreamProvider yields no events at all — exactly what norma's frame parser
// does for a choices:[]+error frame: zero events, no transport error.
type emptyStreamProvider struct{ completeProvider }

func (emptyStreamProvider) Stream(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(func(llm.StreamEvent, error) bool) {}
}

// A stream that ends with no transport error but no observable output must be
// surfaced as an error, not logged as a clean empty "ok".
func TestEmptyStreamSurfacesError(t *testing.T) {
	rec := Wrap(emptyStreamProvider{}, nil, "fixture", "profile", "", "", func() bool { return false })
	var sawErr error
	for ev, err := range rec.Stream(context.Background(), llm.CompletionRequest{}) {
		_ = ev
		if err != nil {
			sawErr = err
		}
	}
	if sawErr == nil {
		t.Fatal("an output-less 200 stream ended without error — the swallow is still live")
	}
	if !strings.Contains(sawErr.Error(), "no output") {
		t.Fatalf("error %q does not explain the empty completion", sawErr)
	}
}

// With body recording on in production the HTTP transport fills the Capture, so
// diagnoseEmptyCompletion recovers the embedded provider error from the raw
// wire body (the astra cyber_policy shape) instead of the generic fallback.
func TestDiagnoseRecoversEmbeddedErrorFromFilledCapture(t *testing.T) {
	capt := &Capture{}
	// TeeResponse mirrors reads into the attempt, exactly as norma's stream
	// reader does in production — so the caller must consume the body.
	rc := capt.TeeResponse(200, io.NopCloser(strings.NewReader(rawCyberPolicyResponse)))
	if _, err := io.ReadAll(rc); err != nil {
		t.Fatal(err)
	}
	err := diagnoseEmptyCompletion(context.Background(), capt)
	if err == nil {
		t.Fatal("no error diagnosed for an output-less 200 stream")
	}
	if !strings.Contains(err.Error(), "embedded provider error") ||
		!strings.Contains(err.Error(), "cyber_policy") {
		t.Fatalf("recovered error %q does not carry the embedded cyber_policy message", err)
	}
}

// A stream that produced real content must NOT be flagged as empty.
func TestNonEmptyStreamDoesNotTripEmptyGate(t *testing.T) {
	rec := Wrap(echoStreamProvider{start: llm.Usage{InputTokens: 5}, delta: llm.Usage{OutputTokens: 2}}, nil, "fixture", "profile", "", "", func() bool { return false })
	var sawErr error
	sawText := false
	for ev, err := range rec.Stream(context.Background(), llm.CompletionRequest{}) {
		if err != nil {
			sawErr = err
			break
		}
		if ev.Type == llm.SETextDelta && ev.Text == "answer" {
			sawText = true
		}
	}
	if sawErr != nil {
		t.Fatalf("a stream with content was wrongly errored: %v", sawErr)
	}
	if !sawText {
		t.Fatal("expected the answer text to flow through")
	}
}

// Regression test for Bug 2: when a provider emits trailing empty framing
// events (zero-usage SEMessageStart, empty SEMessageDelta, SEMessageStop) on an
// empty or embedded-error stream, Recorder.Stream must buffer and drop them so
// downstream failover/retry sees zero events before the error.
func TestEmptyStreamDropsBufferedEmptyFramingEvents(t *testing.T) {
	inner := funcStreamProvider(func(ctx context.Context, _ llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
		return func(yield func(llm.StreamEvent, error) bool) {
			if capt := CaptureFrom(ctx); capt != nil {
				rc := capt.TeeResponse(200, io.NopCloser(strings.NewReader(rawCyberPolicyResponse)))
				_, _ = io.ReadAll(rc)
			}
			for _, ev := range []llm.StreamEvent{
				{Type: llm.SEMessageStart},
				{Type: llm.SEMessageDelta},
				{Type: llm.SEMessageStop},
			} {
				if !yield(ev, nil) {
					return
				}
			}
		}
	})
	rec := Wrap(inner, nil, "fixture", "profile", "", "", func() bool { return true })
	var (
		events []llm.StreamEvent
		sawErr error
	)
	for ev, err := range rec.Stream(context.Background(), llm.CompletionRequest{}) {
		if err != nil {
			sawErr = err
			break
		}
		events = append(events, ev)
	}
	if len(events) != 0 {
		t.Fatalf("expected zero events before error, got %+v", events)
	}
	if sawErr == nil {
		t.Fatal("expected embedded error to be surfaced")
	}
	var statusErr interface{ HTTPStatus() int }
	if !errors.As(sawErr, &statusErr) || statusErr.HTTPStatus() != 403 {
		t.Fatalf("err=%v (%T), want HTTPStatus()=403", sawErr, sawErr)
	}
	if !strings.Contains(sawErr.Error(), "status 403:") {
		t.Fatalf("err=%q, want formatted 'status 403:'", sawErr.Error())
	}
}

// Regression test for Bug 3: diagnoseEmptyCompletion preserves numeric HTTP
// status codes via EmbeddedProviderError.HTTPStatus() and "status <code>:".
func TestDiagnosePreservesEmbeddedHTTPStatus(t *testing.T) {
	for _, tc := range []struct {
		name       string
		body       string
		wantStatus int
		wantSubstr string
	}{
		{
			name:       "numeric 400",
			body:       `data: {"choices":[],"error":{"code":400,"message":"Invalid grammar specification"}}` + "\n",
			wantStatus: 400,
			wantSubstr: "status 400: Invalid grammar specification",
		},
		{
			name:       "string 402",
			body:       `data: {"choices":[],"error":{"code":"402","message":"Insufficient credits"}}` + "\n",
			wantStatus: 402,
			wantSubstr: "status 402: Insufficient credits",
		},
		{
			name:       "non-numeric code",
			body:       `data: {"choices":[],"error":{"code":"overloaded_error","message":"try again"}}` + "\n",
			wantStatus: 0,
			wantSubstr: "(overloaded_error) try again",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capt := &Capture{}
			rc := capt.TeeResponse(200, io.NopCloser(strings.NewReader(tc.body)))
			_, _ = io.ReadAll(rc)
			err := diagnoseEmptyCompletion(context.Background(), capt)
			var emb *EmbeddedProviderError
			if !errors.As(err, &emb) {
				t.Fatalf("err=%v (%T), want *EmbeddedProviderError", err, err)
			}
			if emb.HTTPStatus() != tc.wantStatus {
				t.Fatalf("HTTPStatus()=%d, want %d", emb.HTTPStatus(), tc.wantStatus)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("err=%q, want substring %q", err.Error(), tc.wantSubstr)
			}
		})
	}
}

// Regression test for Bug 4: with recordBodies=false, a stream carrying real
// text or thinking deltas (even with zero usage and empty stop_reason) must NOT
// falsely trip errEmptyCompletion.
func TestRecordBodiesOffDoesNotFalsePositiveEmptyCompletion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event llm.StreamEvent
	}{
		{"text delta", llm.StreamEvent{Type: llm.SETextDelta, Text: "hello"}},
		{"thinking delta", llm.StreamEvent{Type: llm.SEThinkingDelta, Text: "reasoning"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inner := funcStreamProvider(func(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
				return func(yield func(llm.StreamEvent, error) bool) {
					if !yield(llm.StreamEvent{Type: llm.SEMessageStart}, nil) {
						return
					}
					if !yield(tc.event, nil) {
						return
					}
					if !yield(llm.StreamEvent{Type: llm.SEMessageDelta}, nil) {
						return
					}
					yield(llm.StreamEvent{Type: llm.SEMessageStop}, nil)
				}
			})
			rec := Wrap(inner, nil, "fixture", "profile", "", "", func() bool { return false })
			var got []llm.StreamEvent
			for ev, err := range rec.Stream(context.Background(), llm.CompletionRequest{}) {
				if err != nil {
					t.Fatalf("unexpected empty-completion error when recordBodies=false: %v", err)
				}
				got = append(got, ev)
			}
			if len(got) != 4 || got[0].Type != llm.SEMessageStart || got[1] != tc.event || got[3].Type != llm.SEMessageStop {
				t.Fatalf("unexpected events: %+v", got)
			}
		})
	}
}

type funcStreamProvider func(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error]

func (f funcStreamProvider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return f(ctx, req)
}

func (funcStreamProvider) Complete(context.Context, llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	return llm.Message{}, "", llm.Usage{}, nil
}
