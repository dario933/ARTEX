package llmrec

import (
	"context"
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
