package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/llmpool"
	"github.com/Autumn-27/artex/llmrec"
	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/llm"
)

type scriptedLLMProvider struct {
	events []llm.StreamEvent
	err    error
	calls  int
}

func (p *scriptedLLMProvider) Stream(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		p.calls++
		for _, event := range p.events {
			if !yield(event, nil) {
				return
			}
		}
		if p.err != nil {
			yield(llm.StreamEvent{}, p.err)
		}
	}
}

func (p *scriptedLLMProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	return accumulateStreamForTest(ctx, p.Stream, req)
}

// accumulateStreamForTest drains a mock's Stream to satisfy the non-streaming
// Complete method.
func accumulateStreamForTest(ctx context.Context, stream func(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error], req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	acc := llm.NewAccumulator()
	for ev, err := range stream(ctx, req) {
		if err != nil {
			return llm.Message{}, "", llm.Usage{}, err
		}
		acc.Add(ev)
	}
	return acc.Message(), acc.StopReason, acc.Usage, nil
}

// withZeroRetryBackoff sets the same-provider retry backoff to zero for the
// duration of a (serial) test and returns a restore func for defer.
func withZeroRetryBackoff() func() {
	prev := sameProviderRetryBackoff
	sameProviderRetryBackoff = func(int) time.Duration { return 0 }
	return func() { sameProviderRetryBackoff = prev }
}

// flakyThenOKProvider fails its first failCount stream attempts pre-commit
// (emitting only a non-committing SEMessageStart before the error, mirroring a
// gateway that returns 200 then drops), then serves okEvents.
type flakyThenOKProvider struct {
	failCount int
	failErr   error
	okEvents  []llm.StreamEvent
	calls     int
}

func (p *flakyThenOKProvider) Stream(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		p.calls++
		if p.calls <= p.failCount {
			if !yield(llm.StreamEvent{Type: llm.SEMessageStart}, nil) {
				return
			}
			yield(llm.StreamEvent{}, p.failErr)
			return
		}
		for _, ev := range p.okEvents {
			if !yield(ev, nil) {
				return
			}
		}
	}
}

func (p *flakyThenOKProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	return accumulateStreamForTest(ctx, p.Stream, req)
}

func collectTaskLLMStream(seq iter.Seq2[llm.StreamEvent, error]) ([]llm.StreamEvent, error) {
	var events []llm.StreamEvent
	var streamErr error
	for event, err := range seq {
		if err != nil {
			streamErr = err
			break
		}
		events = append(events, event)
	}
	return events, streamErr
}

func TestIsQuotaExhaustedError(t *testing.T) {
	t.Parallel()
	positive := []string{
		`openai: code=insufficient_quota status=429`,
		`provider error: quota_exceeded`,
		`grpc code=RESOURCE_EXHAUSTED`,
		`You exceeded your current quota, please check your plan and billing details.`,
		`billing_hard_limit_reached`,
		`billing_not_active`,
		`HTTP status 402 Payment Required`,
		`insufficient balance, please top up`,
		`credit balance is too low`,
	}
	for _, message := range positive {
		if !isQuotaExhaustedError(errors.New(message)) {
			t.Errorf("expected quota classification for %q", message)
		}
	}

	negative := []string{
		`HTTP status 429: rate limit exceeded`,
		`RESOURCE_EXHAUSTED: rate limit exceeded`,
		`HTTP status 429: quota exceeded for quota metric GenerateRequestsPerMinutePerProjectPerBaseModel`,
		`RESOURCE_EXHAUSTED: TPM quota exceeded`,
		`HTTP status 401: invalid api key`,
		`HTTP status 401: insufficient_quota`,
		`HTTP status 403: forbidden`,
		`HTTP status 403: billing_hard_limit_reached`,
		`HTTP status 500: internal server error`,
		`HTTP status 503: quota_exceeded`,
		`dial tcp: network is unreachable`,
		`context length exceeded`,
		`invalid request parameter`,
	}
	for _, message := range negative {
		if isQuotaExhaustedError(errors.New(message)) {
			t.Errorf("unexpected quota classification for %q", message)
		}
	}
	if isQuotaExhaustedError(nil) {
		t.Error("nil error must not be classified as quota exhaustion")
	}
}

func TestTaskDTOUsesEmptyArrays(t *testing.T) {
	t.Parallel()
	dto := taskDTO(&Task{ID: "7"}, "created")
	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"source_task_ids", "llm_profile_ids"} {
		value, ok := payload[field].([]any)
		if !ok || len(value) != 0 {
			t.Fatalf("%s must serialize as [], payload=%s", field, raw)
		}
	}
}

func TestApplyTaskArchiveBlocker(t *testing.T) {
	t.Parallel()
	dto := taskDTO(&Task{ID: "7"}, "paused")
	applyTaskArchiveBlocker(&dto, map[int64]int64{7: 11})
	if dto.ArchiveBlockedBy != "11" {
		t.Fatalf("archive blocker=%q, want 11", dto.ArchiveBlockedBy)
	}
	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"archive_blocked_by_task_id":"11"`) {
		t.Fatalf("archive blocker missing from payload: %s", raw)
	}

	byID := taskDTO(&Task{ID: "7"}, "paused")
	applyTaskArchiveBlockerID(&byID, 12)
	if byID.ArchiveBlockedBy != "12" {
		t.Fatalf("archive blocker by id=%q, want 12", byID.ArchiveBlockedBy)
	}
	none := taskDTO(&Task{ID: "7"}, "paused")
	applyTaskArchiveBlockerID(&none, 0)
	if none.ArchiveBlockedBy != "" {
		t.Fatalf("no blocker set %q", none.ArchiveBlockedBy)
	}
	applyTaskArchiveBlockerID(nil, 12) // must not panic
}

func TestTaskLLMStateSnapshotIsConcurrentAndDetached(t *testing.T) {
	t.Parallel()
	task := &Task{ID: "7"}
	var wg sync.WaitGroup
	for writer := 0; writer < 2; writer++ {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				id := int64(offset*1000 + i + 1)
				task.setLLMState(&id, &id, []int64{id, id + 1}, int64(i), "ready", "")
			}
		}(writer)
	}
	for reader := 0; reader < 4; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				state := task.llmStateSnapshot()
				if len(state.ProfileIDs) > 0 {
					state.ProfileIDs[0] = -1
				}
				_ = taskDTO(task, "running")
			}
		}()
	}
	wg.Wait()
	state := task.llmStateSnapshot()
	if len(state.ProfileIDs) != 2 || state.ProfileIDs[0] <= 0 {
		t.Fatalf("snapshot mutation leaked into task state: %+v", state)
	}
}

func TestTaskLLMStateRejectsOlderRevision(t *testing.T) {
	t.Parallel()
	task := &Task{ID: "7"}
	current := int64(22)
	stale := int64(11)
	if !task.setLLMState(&current, &current, []int64{current}, 2, "ready", "") {
		t.Fatal("initial LLM state was rejected")
	}
	if task.setLLMState(&stale, &stale, []int64{stale}, 1, "ready", "stale") {
		t.Fatal("older LLM snapshot was accepted")
	}
	state := task.llmStateSnapshot()
	if state.ChainRevision != 2 || state.ActiveID == nil || *state.ActiveID != current ||
		len(state.ProfileIDs) != 1 || state.ProfileIDs[0] != current || state.FailoverReason != "" {
		t.Fatalf("older LLM snapshot overwrote current state: %+v", state)
	}
}

func TestTaskLLMStreamRetriesPreStreamQuotaOnNextProfile(t *testing.T) {
	t.Parallel()
	quota := errors.New("openai: status 402: insufficient_quota")
	first := &scriptedLLMProvider{err: quota}
	second := &scriptedLLMProvider{events: []llm.StreamEvent{{Type: llm.SETextDelta, Text: "fallback"}}}
	active := int64(11)
	transitions := 0
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			if active == 11 {
				return taskLLMSelection{profileID: 11, provider: first}, nil
			}
			return taskLLMSelection{profileID: 22, provider: second}, nil
		},
		exhaust: func(selection taskLLMSelection, _ error) (db.TaskLLMTransition, error) {
			if selection.profileID != 11 {
				t.Fatalf("unexpected exhausted profile %d", selection.profileID)
			}
			active = 22
			next := active
			return db.TaskLLMTransition{PreviousProfileID: 11, NextProfileID: &next, Advanced: true}, nil
		},
		transition: func(taskLLMSelection, db.TaskLLMTransition, error) { transitions++ },
	}

	events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Text != "fallback" {
		t.Fatalf("unexpected fallback events: %+v", events)
	}
	if first.calls != 1 || second.calls != 1 || transitions != 1 {
		t.Fatalf("calls first=%d second=%d transitions=%d", first.calls, second.calls, transitions)
	}
}

func TestTaskLLMStreamRetriesAfterNonContentStartEvent(t *testing.T) {
	t.Parallel()
	quota := errors.New("anthropic: status 402: insufficient credit balance")
	first := &scriptedLLMProvider{
		events: []llm.StreamEvent{{Type: llm.SEMessageStart}},
		err:    quota,
	}
	second := &scriptedLLMProvider{events: []llm.StreamEvent{
		{Type: llm.SEMessageStart},
		{Type: llm.SETextDelta, Text: "fallback"},
	}}
	active := int64(11)
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			if active == 11 {
				return taskLLMSelection{profileID: 11, provider: first}, nil
			}
			return taskLLMSelection{profileID: 22, provider: second}, nil
		},
		exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
			active = 22
			next := active
			return db.TaskLLMTransition{PreviousProfileID: 11, NextProfileID: &next, Advanced: true}, nil
		},
	}

	events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Type != llm.SEMessageStart || events[1].Text != "fallback" {
		t.Fatalf("non-content event from failed attempt leaked or fallback missing: %+v", events)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("calls first=%d second=%d", first.calls, second.calls)
	}
}

func TestTaskLLMStreamRetriesStalePreStreamFailureAgainstReplacementChain(t *testing.T) {
	t.Parallel()
	first := &scriptedLLMProvider{err: errors.New("status 402: insufficient_quota")}
	second := &scriptedLLMProvider{events: []llm.StreamEvent{{Type: llm.SETextDelta, Text: "replacement"}}}
	current := first
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			profileID := int64(11)
			if current == second {
				profileID = 22
			}
			return taskLLMSelection{profileID: profileID, provider: current}, nil
		},
		exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
			current = second
			return db.TaskLLMTransition{PreviousProfileID: 11, Stale: true}, nil
		},
	}

	events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if err != nil || len(events) != 1 || events[0].Text != "replacement" {
		t.Fatalf("stale call did not continue on replacement chain: events=%+v err=%v", events, err)
	}
}

func TestTaskLLMStreamDoesNotSwitchForOrdinaryErrors(t *testing.T) {
	// Not parallel: overrides the package-level backoff so the retryable cases
	// don't sleep. Serial tests never overlap the parallel batch, so this is safe.
	defer withZeroRetryBackoff()()
	tests := []string{
		"openai: status 429: rate limit exceeded",
		"openai: status 401: invalid api key",
		"openai: status 500: internal server error",
		"dial tcp: network is unreachable",
	}
	for _, message := range tests {
		t.Run(message, func(t *testing.T) {
			resetLLMFailStreaksForTest() // package-global streaks must not leak across subtests
			provider := &scriptedLLMProvider{err: errors.New(message)}
			exhausted := 0
			hooks := taskLLMStreamHooks{
				current: func(ctx context.Context) (taskLLMSelection, error) {
					return taskLLMSelection{profileID: 11, provider: provider}, nil
				},
				exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
					exhausted++
					return db.TaskLLMTransition{}, nil
				},
			}
			_, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
			if err == nil || err.Error() != message {
				t.Fatalf("error=%v, want %q", err, message)
			}
			if exhausted != 0 {
				t.Fatalf("ordinary error changed failover state %d times", exhausted)
			}
		})
	}
}

func TestTaskLLMStreamAdvancesAfterMidStreamQuotaWithoutReplay(t *testing.T) {
	t.Parallel()
	quota := errors.New("anthropic: status 402: credit balance is too low")
	first := &scriptedLLMProvider{
		events: []llm.StreamEvent{{Type: llm.SETextDelta, Text: "partial"}},
		err:    quota,
	}
	second := &scriptedLLMProvider{events: []llm.StreamEvent{{Type: llm.SETextDelta, Text: "next-call"}}}
	active := int64(11)
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			if active == 11 {
				return taskLLMSelection{profileID: 11, provider: first}, nil
			}
			return taskLLMSelection{profileID: 22, provider: second}, nil
		},
		exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
			active = 22
			next := active
			return db.TaskLLMTransition{PreviousProfileID: 11, NextProfileID: &next, Advanced: true}, nil
		},
	}

	events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if len(events) != 1 || events[0].Text != "partial" || err == nil {
		t.Fatalf("mid-stream result events=%+v err=%v", events, err)
	}
	if first.calls != 1 || second.calls != 0 {
		t.Fatalf("mid-stream call was replayed: first=%d second=%d", first.calls, second.calls)
	}

	nextEvents, nextErr := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if nextErr != nil || len(nextEvents) != 1 || nextEvents[0].Text != "next-call" || second.calls != 1 {
		t.Fatalf("next call did not use fallback: events=%+v err=%v calls=%d", nextEvents, nextErr, second.calls)
	}
}

func TestTaskLLMStreamMarkFailureAfterToolStartSkipsWorkerReplay(t *testing.T) {
	t.Parallel()
	quota := errors.New("openai: status 402: insufficient_quota")
	markFailure := errors.New("database temporarily unavailable")
	provider := &scriptedLLMProvider{
		events: []llm.StreamEvent{{Type: llm.SEToolUseStart}},
		err:    quota,
	}
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			return taskLLMSelection{profileID: 11, provider: provider}, nil
		},
		exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
			return db.TaskLLMTransition{}, markFailure
		},
	}

	events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if len(events) != 1 || events[0].Type != llm.SEToolUseStart || err == nil {
		t.Fatalf("committed tool stream events=%+v err=%v", events, err)
	}
	if !isTaskLLMRuntimeError(err) {
		t.Fatalf("committed mark failure must be router-classified: %T %v", err, err)
	}
	if retryableWorkerModelError(harness.ReasonModelError, err) {
		t.Fatal("worker must not replay after a committed tool stream when quota persistence fails")
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls=%d, want 1", provider.calls)
	}
}

func TestTaskLLMRuntimeErrorSkipsWorkerReplay(t *testing.T) {
	partialStreamErr := &taskLLMError{
		taskID:         "7",
		chainExhausted: false,
		cause:          errors.New("insufficient_quota after partial output"),
	}
	if retryableWorkerModelError(harness.ReasonModelError, partialStreamErr) {
		t.Fatal("worker must not replay an intent after the task router handled a mid-stream quota error")
	}
	if !retryableWorkerModelError(harness.ReasonModelError, errors.New("temporary network error")) {
		t.Fatal("ordinary model errors should retain the existing worker retry behavior")
	}
}

// A transient pre-commit stream failure (200-then-drop / overloaded / 5xx) is
// retried on the SAME provider, without switching profiles, and succeeds once the
// blip clears — instead of surfacing as a model_error.
func TestTaskLLMStreamRetriesTransientPreCommitOnSameProvider(t *testing.T) {
	defer withZeroRetryBackoff()()
	provider := &flakyThenOKProvider{
		failCount: 2, // fail twice, succeed on the 3rd attempt (initial + 2 retries)
		failErr:   errors.New("anthropic: overloaded_error"),
		okEvents:  []llm.StreamEvent{{Type: llm.SEMessageStart}, {Type: llm.SETextDelta, Text: "ok"}},
	}
	exhausted := 0
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			return taskLLMSelection{profileID: 11, provider: provider}, nil
		},
		exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
			exhausted++
			return db.TaskLLMTransition{}, nil
		},
	}
	events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if err != nil {
		t.Fatalf("transient pre-commit failure should have been retried to success, got %v", err)
	}
	if provider.calls != 3 {
		t.Fatalf("provider calls=%d, want 3 (1 initial + 2 retries)", provider.calls)
	}
	if exhausted != 0 {
		t.Fatalf("same-provider retry must not change failover state (exhausted=%d)", exhausted)
	}
	if len(events) == 0 || events[len(events)-1].Text != "ok" {
		t.Fatalf("recovered stream missing its committed output: %+v", events)
	}
}

// Once retries are exhausted, the transient error is surfaced (becoming a
// model_error upstream) after exactly sameProviderStreamRetries+1 attempts.
func TestTaskLLMStreamSurfacesTransientAfterRetriesExhausted(t *testing.T) {
	defer withZeroRetryBackoff()()
	provider := &flakyThenOKProvider{
		failCount: 99, // never recovers
		failErr:   errors.New("dial tcp: connection reset by peer"),
	}
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			return taskLLMSelection{profileID: 11, provider: provider}, nil
		},
		exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
			return db.TaskLLMTransition{}, nil
		},
	}
	_, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if err == nil {
		t.Fatal("persistent transient failure must still surface an error")
	}
	if provider.calls != sameProviderStreamRetries+1 {
		t.Fatalf("provider calls=%d, want %d", provider.calls, sameProviderStreamRetries+1)
	}
}

// A deterministic 4xx rejection is NOT retried on the same provider — replaying
// the identical request everywhere fails the same way.
func TestTaskLLMStreamDoesNotRetryDeterministicRejection(t *testing.T) {
	defer withZeroRetryBackoff()()
	provider := &flakyThenOKProvider{
		failCount: 99,
		failErr:   errors.New("anthropic: status 400: messages.1: invalid request"),
	}
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			return taskLLMSelection{profileID: 11, provider: provider}, nil
		},
		exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
			return db.TaskLLMTransition{}, nil
		},
	}
	_, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if err == nil {
		t.Fatal("expected the deterministic rejection to surface")
	}
	if provider.calls != 1 {
		t.Fatalf("deterministic 4xx must not be retried: provider calls=%d, want 1", provider.calls)
	}
}

func TestEngineReadyForTaskOverride(t *testing.T) {
	t.Parallel()
	e := &Engine{}
	if e.Ready() {
		t.Fatal("engine without a global provider must not be globally ready")
	}
	e.SetAgentResolver(func(*Task) (*agent.Planner, *agent.Worker) {
		return &agent.Planner{}, &agent.Worker{}
	})
	if !e.ReadyFor(&Task{ID: "7"}) {
		t.Fatal("task-specific provider chain must make that task ready")
	}
}

func TestResolvedTaskStatusKeepsExhaustedStartedTaskRunning(t *testing.T) {
	t.Parallel()
	engine := NewEngine(nil)
	engine.started.Store("7", true)
	task := &Task{ID: "7", Status: "running"}
	profileID := int64(11)
	task.setLLMState(&profileID, nil, []int64{profileID}, 1, "chain_exhausted", "quota exhausted")
	s := &Server{engine: engine}
	if got := s.resolvedTaskStatus(task); got != "running" {
		t.Fatalf("exhausted started status=%q, want running", got)
	}
	task.Paused = true
	if got := s.resolvedTaskStatus(task); got != "paused" {
		t.Fatalf("paused exhausted status=%q, want paused", got)
	}
}

// A role with no Agent binding falls through to the task chain, then to global —
// and an exhausted chain stays a hard stop instead of silently borrowing global.
func TestTaskRuntimeAvailableUnboundRoleFollowsChainThenGlobal(t *testing.T) {
	t.Parallel()
	// A nil pg means effectiveProfileForAgent finds no binding for any role, so
	// every role here resolves through the chain/global levels.
	s := &Server{m: &Manager{}}
	task := &Task{ID: "7"}

	if s.taskRuntimeAvailable(task, "worker") {
		t.Fatal("no binding, no chain and no global provider must not be runnable")
	}
	s.llmOn, s.llmProv = true, &scriptedLLMProvider{}
	if !s.taskRuntimeAvailable(task, "worker") {
		t.Fatal("global provider must serve a role with no binding and no chain")
	}
	if s.taskRuntimeAvailable(task) {
		t.Fatal("a task with no roles requested must not report as runnable")
	}

	profileID := int64(11)
	task.setLLMState(&profileID, nil, []int64{profileID}, 1, "chain_exhausted", "quota exhausted")
	if s.taskRuntimeAvailable(task, "worker") {
		t.Fatal("exhausted chain must not fall back to the global provider")
	}
}

func TestAuthoritativeTaskResolverDoesNotFallBackWhenChainUnavailable(t *testing.T) {
	t.Parallel()
	e := &Engine{}
	e.SetAuthoritativeAgentResolver(func(*Task) (*agent.Planner, *agent.Worker) {
		return &agent.Planner{}, &agent.Worker{}
	})
	if !e.ReadyFor(&Task{ID: "7"}) {
		t.Fatal("an available authoritative chain should make the task ready")
	}
	e.SetAuthoritativeAgentResolver(func(*Task) (*agent.Planner, *agent.Worker) {
		return nil, nil
	})
	if e.ReadyFor(&Task{ID: "7"}) {
		t.Fatal("unavailable authoritative task chain must not fall back to global provider")
	}
}

func TestTaskLLMStreamStopsWhenChainExhausted(t *testing.T) {
	t.Parallel()
	provider := &scriptedLLMProvider{err: errors.New("billing_not_active")}
	transitions := 0
	hooks := taskLLMStreamHooks{
		current: func(ctx context.Context) (taskLLMSelection, error) {
			return taskLLMSelection{profileID: 11, provider: provider}, nil
		},
		exhaust: func(taskLLMSelection, error) (db.TaskLLMTransition, error) {
			return db.TaskLLMTransition{PreviousProfileID: 11, Advanced: true, ChainExhausted: true}, nil
		},
		transition: func(taskLLMSelection, db.TaskLLMTransition, error) { transitions++ },
	}

	_, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if !isTaskLLMChainExhausted(err) {
		t.Fatalf("expected chain-exhausted error, got %v", err)
	}
	if provider.calls != 1 || transitions != 1 {
		t.Fatalf("calls=%d transitions=%d", provider.calls, transitions)
	}
}

func TestProfileDeleteRestoresQuotaBlockedIntentWhenFallbackAvailable(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = m.Close() })

	profileID, err := m.pg.SaveProfile(&db.LLMProfile{
		Name:   fmt.Sprintf("delete-quota-fallback-%d", time.Now().UnixNano()),
		Format: "openai",
		Model:  "test-model",
		APIKey: "test-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := m.CreateTaskWithOptions("quota fallback", "resume intent", db.TaskCreateOptions{
		LLMProfileIDs: []int64{profileID},
	})
	if err != nil {
		_ = m.pg.DeleteProfile(profileID)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = m.DeleteTask(task.ID, DeleteTaskOptions{})
		_ = m.pg.DeleteProfile(profileID)
	})

	intentID, err := task.Store.AddIntent(map[string]any{"action": "retry after fallback"}, 1, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := parseTaskID(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if transition, err := m.pg.MarkTaskLLMProfileQuotaExhausted(taskID, profileID, "insufficient_quota"); err != nil || !transition.ChainExhausted {
		t.Fatalf("exhaust task chain: transition=%+v err=%v", transition, err)
	}
	if err := task.Store.SetIntentBlockedReason(intentID, db.IntentBlockedLLMQuota); err != nil {
		t.Fatal(err)
	}
	task.Paused = true
	if err := m.SetTaskPaused(task.ID, true); err != nil {
		t.Fatal(err)
	}

	// Removing the final explicit entry restores the legacy/global fallback. The
	// post-delete sync must reopen only quota-blocked work without unpausing it.
	if err := m.pg.DeleteProfile(profileID); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		m:             m,
		llmOn:         true,
		llmProv:       &scriptedLLMProvider{},
		provByProfile: map[int64]*provEntry{},
	}
	s.restoreTasksAfterProfileDelete(m.pg)

	node, err := task.Store.GetNode(intentID)
	if err != nil {
		t.Fatal(err)
	}
	if node == nil || node.State != "open" || node.BlockedReason != "" {
		t.Fatalf("quota-blocked intent was not reopened: %+v", node)
	}
	if !task.Paused {
		t.Fatal("profile deletion must not resume a paused task")
	}
	state := task.llmStateSnapshot()
	if len(state.ProfileIDs) != 0 || state.FailoverState != "default" {
		t.Fatalf("task did not return to fallback state: %+v", state)
	}
}

// Regression test for Bug 3: embedded SSE HTTP status codes (400/401/402/403)
// are recognized via HTTPStatus() and "status NNN:" by both stream retry and
// worker model_error retry classifiers.
func TestEmbeddedHTTPStatusRetryClassification(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		err       error
		retryable bool
		quota     bool
	}{
		{
			name:      "embedded 400",
			err:       &llmrec.EmbeddedProviderError{Status: 400, Message: "status 400: Invalid grammar specification"},
			retryable: false,
		},
		{
			name:      "embedded 400 wrapped without status text",
			err:       fmt.Errorf("worker: %w", &llmrec.EmbeddedProviderError{Status: 400, Message: "(400) bad request"}),
			retryable: false,
		},
		{
			name:      "embedded 402 quota",
			err:       &llmrec.EmbeddedProviderError{Status: 402, Message: "status 402: Payment Required"},
			retryable: false,
			quota:     true,
		},
		{
			name:      "embedded 403 policy refusal",
			err:       &llmrec.EmbeddedProviderError{Status: 403, Message: "status 403: cybersecurity risk [provider_code=cyber_policy]"},
			retryable: false,
		},
		{
			name:      "embedded 500 transient",
			err:       &llmrec.EmbeddedProviderError{Status: 500, Message: "status 500: upstream failure"},
			retryable: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRetryableStreamError(tc.err); got != tc.retryable {
				t.Errorf("isRetryableStreamError(%v) = %v, want %v", tc.err, got, tc.retryable)
			}
			if got := retryableWorkerModelError(harness.ReasonModelError, tc.err); got != tc.retryable {
				t.Errorf("retryableWorkerModelError(%v) = %v, want %v", tc.err, got, tc.retryable)
			}
			if got := isQuotaExhaustedError(tc.err); got != tc.quota {
				t.Errorf("isQuotaExhaustedError(%v) = %v, want %v", tc.err, got, tc.quota)
			}
		})
	}
}

func TestTaskLLMStreamDoesNotRetryEmbedded400(t *testing.T) {
	resetLLMFailStreaksForTest()
	defer withZeroRetryBackoff()()
	emb400 := &llmrec.EmbeddedProviderError{Status: 400, Message: "status 400: Invalid grammar specification"}
	prov := &scriptedLLMProvider{err: emb400}
	hooks := taskLLMStreamHooks{
		current: func(context.Context) (taskLLMSelection, error) {
			return taskLLMSelection{provider: prov}, nil
		},
	}
	_, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "7", llm.CompletionRequest{}, hooks))
	if !errors.Is(err, emb400) {
		t.Fatalf("err = %v, want %v", err, emb400)
	}
	if prov.calls != 1 {
		t.Fatalf("embedded 400 was retried: calls=%d, want 1", prov.calls)
	}
}

func TestTaskLLMMaxTokensRoleOverrides(t *testing.T) {
	// Not parallel: mutates process environment via t.Setenv.
	allRoles := []struct {
		key string
		env string
	}{
		{"goals", "ARTEX_MAX_TOKENS_GOALS"},
		{"planner", "ARTEX_MAX_TOKENS_PLANNER"},
		{"worker", "ARTEX_MAX_TOKENS_WORKER"},
		{"reporter", "ARTEX_MAX_TOKENS_REPORTER"},
		{"mainagent", "ARTEX_MAX_TOKENS_MAINAGENT"},
		{"retester", "ARTEX_MAX_TOKENS_RETESTER"},
	}
	for _, r := range allRoles {
		t.Setenv(r.env, "")
	}

	// 1. Unset env preserves profile max_tokens 100% (both 0 and >0).
	for _, r := range allRoles {
		if got := applyRoleMaxTokens(r.key, 0); got != 0 {
			t.Fatalf("%s unset + profile=0: got %d, want 0", r.key, got)
		}
		if got := applyRoleMaxTokens(r.key, 4096); got != 4096 {
			t.Fatalf("%s unset + profile=4096: got %d, want 4096", r.key, got)
		}
	}

	// 2. Invalid / non-positive values are ignored and preserve profile value.
	for _, bad := range []string{"0", "-128", "not-a-number", "  "} {
		t.Setenv("ARTEX_MAX_TOKENS_WORKER", bad)
		if got := applyRoleMaxTokens("worker", 4096); got != 4096 {
			t.Fatalf("invalid env %q + profile=4096: got %d, want 4096", bad, got)
		}
		if got := applyRoleMaxTokens("worker", 0); got != 0 {
			t.Fatalf("invalid env %q + profile=0: got %d, want 0", bad, got)
		}
	}

	// 3. Ceiling semantics across all supported roles.
	for i, r := range allRoles {
		capVal := 1024 + i*256
		t.Setenv(r.env, fmt.Sprintf("%d", capVal))

		// profile == 0 -> use roleCap.
		if got := applyRoleMaxTokens(r.key, 0); got != capVal {
			t.Fatalf("%s profile=0 cap=%d: got %d, want %d", r.key, capVal, got, capVal)
		}
		// profile > roleCap -> min(profile, roleCap) == roleCap.
		if got := applyRoleMaxTokens(r.key, capVal+4096); got != capVal {
			t.Fatalf("%s profile=%d cap=%d: got %d, want %d", r.key, capVal+4096, capVal, got, capVal)
		}
		// profile < roleCap -> min(profile, roleCap) == profile.
		if got := applyRoleMaxTokens(r.key, capVal-256); got != capVal-256 {
			t.Fatalf("%s profile=%d cap=%d: got %d, want %d", r.key, capVal-256, capVal, got, capVal-256)
		}
	}

	// 4. End-to-end through taskLLMRuntime.maxTokens() with active global config.
	t.Setenv("ARTEX_MAX_TOKENS_GOALS", "1536")
	t.Setenv("ARTEX_MAX_TOKENS_PLANNER", "8192")
	t.Setenv("ARTEX_MAX_TOKENS_WORKER", "")

	s := &Server{
		llmOn:   true,
		llmProv: &scriptedLLMProvider{},
		llmCfg:  agent.Config{MaxTokens: 4096},
	}
	if got := (&taskLLMRuntime{s: s, taskID: "1", agentKey: "goals"}).maxTokens(); got != 1536 {
		t.Fatalf("goals runtime maxTokens = %d, want 1536 (min(4096, 1536))", got)
	}
	if got := (&taskLLMRuntime{s: s, taskID: "1", agentKey: "planner"}).maxTokens(); got != 4096 {
		t.Fatalf("planner runtime maxTokens = %d, want 4096 (min(4096, 8192))", got)
	}
	if got := (&taskLLMRuntime{s: s, taskID: "1", agentKey: "worker"}).maxTokens(); got != 4096 {
		t.Fatalf("worker runtime maxTokens = %d, want 4096 (unset env)", got)
	}

	// Profile has max_tokens == 0 -> roleCap applies directly.
	s.llmCfg.MaxTokens = 0
	if got := (&taskLLMRuntime{s: s, taskID: "1", agentKey: "goals"}).maxTokens(); got != 1536 {
		t.Fatalf("goals runtime (profile=0) maxTokens = %d, want 1536", got)
	}
	if got := (&taskLLMRuntime{s: s, taskID: "1", agentKey: "worker"}).maxTokens(); got != 0 {
		t.Fatalf("worker runtime (profile=0, unset env) maxTokens = %d, want 0", got)
	}
}

// TestPoolBindingFailoverToDefaultProfile verifies that an agent bound to a
// dedicated profile (e.g. goals/reporter bound to Profile 4 STRATA 5080) cleanly
// fails over to the priority-0 default profile (Profile 3) through the binding
// pool when Profile 4 fails, is busy (429/503), or has an open circuit breaker.
func TestPoolBindingFailoverToDefaultProfile(t *testing.T) {
	resetLLMFailStreaksForTest()
	defer withZeroRetryBackoff()()

	// agentBindingProvider without PG safely returns ok=false (no panic).
	if prov, _, id, ok := (&Server{}).agentBindingProvider("goals"); ok || prov != nil || id != 0 {
		t.Fatalf("empty Server.agentBindingProvider = (%v, %d, %v), want (nil, 0, false)", prov, id, ok)
	}

	// Construct the exact member chain poolChain builds for a bound Profile 4
	// (RankActive) with Profile 3 as the priority-0 default fallback (RankActive-1).
	buildBindingPool := func(reg *llmpool.Registry, p4, p3 llm.Provider) *llmpool.Pool {
		return llmpool.New([]*llmpool.Member{
			{ID: 4, Name: "STRATA-5080", Model: "strata-5080", Format: "openai", Priority: 0, Active: false, Rank: llmpool.RankActive, WindowTokens: 131072, Prov: p4},
			{ID: 3, Name: "default-p3", Model: "default-model", Format: "openai", Priority: 0, Active: true, Rank: llmpool.RankActive - 1, WindowTokens: 131072, Prov: p3},
		}, reg)
	}

	makeHooks := func(pool *llmpool.Pool, reg *llmpool.Registry) taskLLMStreamHooks {
		return taskLLMStreamHooks{
			current: func(context.Context) (taskLLMSelection, error) {
				return taskLLMSelection{
					provider:        pool,
					healthProfileID: healthIDFor(pool, 4), // must be 0 so Pool owns health recording
				}, nil
			},
			recordHealth: func(ctx context.Context, profileID int64, stream, committed bool, err error) {
				if profileID != 0 {
					reg.RecordCall(ctx, profileID, stream, committed, err)
				}
			},
		}
	}

	t.Run("stream_busy_429_fails_over_to_default_profile3", func(t *testing.T) {
		reg := llmpool.NewRegistry(nil, nil)
		p4 := &scriptedLLMProvider{err: errors.New("openai: status 429: server busy")}
		p3 := &scriptedLLMProvider{events: []llm.StreamEvent{
			{Type: llm.SEMessageStart, Usage: llm.Usage{InputTokens: 10}},
			{Type: llm.SETextDelta, Text: "served-by-profile-3"},
			{Type: llm.SEMessageDelta, StopReason: "end_turn", Usage: llm.Usage{OutputTokens: 5}},
		}}
		pool := buildBindingPool(reg, p4, p3)
		if hid := healthIDFor(pool, 4); hid != 0 {
			t.Fatalf("healthIDFor(pool, 4) = %d, want 0", hid)
		}

		events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "42", llm.CompletionRequest{}, makeHooks(pool, reg)))
		if err != nil {
			t.Fatalf("stream failed despite healthy fallback Profile 3: %v", err)
		}
		if p4.calls != 1 || p3.calls != 1 {
			t.Fatalf("calls p4=%d p3=%d, want 1/1", p4.calls, p3.calls)
		}
		if len(events) < 2 || events[1].Text != "served-by-profile-3" {
			t.Fatalf("unexpected fallback events: %+v", events)
		}
		// Pool recorded exactly 1 failure on Profile 4 (no double-record) and clean state on Profile 3.
		if st4 := reg.Get(4); st4.Fails != 1 {
			t.Fatalf("profile 4 fails = %d, want 1", st4.Fails)
		}
		if st3 := reg.Get(3); st3.Fails != 0 {
			t.Fatalf("profile 3 fails = %d, want 0", st3.Fails)
		}
	})

	t.Run("complete_503_fails_over_to_default_profile3", func(t *testing.T) {
		reg := llmpool.NewRegistry(nil, nil)
		p4 := &scriptedLLMProvider{err: errors.New("openai: status 503: service unavailable")}
		p3 := &scriptedLLMProvider{events: []llm.StreamEvent{
			{Type: llm.SETextDelta, Text: "complete-fallback-p3"},
			{Type: llm.SEMessageDelta, StopReason: "end_turn"},
		}}
		pool := buildBindingPool(reg, p4, p3)

		msg, sr, _, err := completeTaskLLM(context.Background(), "42", llm.CompletionRequest{}, makeHooks(pool, reg))
		if err != nil {
			t.Fatalf("complete failed despite healthy fallback Profile 3: %v", err)
		}
		if p4.calls != 1 || p3.calls != 1 {
			t.Fatalf("calls p4=%d p3=%d, want 1/1", p4.calls, p3.calls)
		}
		if sr != "end_turn" || msg.Text() != "complete-fallback-p3" {
			t.Fatalf("got (%q, %q), want (complete-fallback-p3, end_turn)", msg.Text(), sr)
		}
	})

	t.Run("open_breaker_on_profile4_routes_directly_to_profile3", func(t *testing.T) {
		reg := llmpool.NewRegistry(nil, nil)
		// Trip Profile 4's circuit breaker with a cooling window.
		reg.Restore(4, llmpool.State{Fails: 3, Trips: 1, OpenUntil: time.Now().Add(time.Minute)})
		p4 := &scriptedLLMProvider{events: []llm.StreamEvent{{Type: llm.SETextDelta, Text: "should-not-hit-p4"}}}
		p3 := &scriptedLLMProvider{events: []llm.StreamEvent{{Type: llm.SETextDelta, Text: "direct-p3"}}}
		pool := buildBindingPool(reg, p4, p3)

		events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "42", llm.CompletionRequest{}, makeHooks(pool, reg)))
		if err != nil {
			t.Fatalf("stream failed with open Profile 4 breaker: %v", err)
		}
		if p4.calls != 0 || p3.calls != 1 {
			t.Fatalf("calls p4=%d p3=%d, want 0/1 (Profile 4 skipped while cooling)", p4.calls, p3.calls)
		}
		if len(events) != 1 || events[0].Text != "direct-p3" {
			t.Fatalf("unexpected events: %+v", events)
		}
	})

	t.Run("healthy_profile4_handles_request_without_hitting_profile3", func(t *testing.T) {
		reg := llmpool.NewRegistry(nil, nil)
		p4 := &scriptedLLMProvider{events: []llm.StreamEvent{{Type: llm.SETextDelta, Text: "served-by-p4"}}}
		p3 := &scriptedLLMProvider{events: []llm.StreamEvent{{Type: llm.SETextDelta, Text: "unused-p3"}}}
		pool := buildBindingPool(reg, p4, p3)

		events, err := collectTaskLLMStream(streamTaskLLM(context.Background(), "42", llm.CompletionRequest{}, makeHooks(pool, reg)))
		if err != nil {
			t.Fatalf("stream failed on healthy Profile 4: %v", err)
		}
		if p4.calls != 1 || p3.calls != 0 {
			t.Fatalf("calls p4=%d p3=%d, want 1/0", p4.calls, p3.calls)
		}
		if len(events) != 1 || events[0].Text != "served-by-p4" {
			t.Fatalf("unexpected events: %+v", events)
		}
	})
}
