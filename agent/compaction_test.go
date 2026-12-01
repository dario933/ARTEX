package agent

import (
	"context"
	"errors"
	"iter"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/llm"
)

type blockingCompactionProvider struct {
	started chan struct{}
	calls   atomic.Int32
}

func (p *blockingCompactionProvider) Stream(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(func(llm.StreamEvent, error) bool) {}
}

func (p *blockingCompactionProvider) Complete(ctx context.Context, _ llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	p.calls.Add(1)
	if p.started != nil {
		select {
		case p.started <- struct{}{}:
		default:
		}
	}
	<-ctx.Done()
	return llm.Message{}, "", llm.Usage{}, ctx.Err()
}

func TestCompactorCancelAndWaitLifecycle(t *testing.T) {
	// Nil compactor and idle exploration IDs must be safe no-ops.
	var nilCompactor *Compactor
	nilCompactor.Cancel(1)
	nilCompactor.Wait(1)

	prov := &blockingCompactionProvider{started: make(chan struct{}, 1)}
	c := NewCompactor(prov, "test-model")
	c.Cancel(99)
	c.Wait(99)

	bg, run, ok := c.tryStart(context.Background(), 42)
	if !ok || bg == nil || run == nil {
		t.Fatal("tryStart failed on idle exploration")
	}
	// Duplicate start while active must be rejected.
	if _, _, dup := c.tryStart(context.Background(), 42); dup {
		t.Fatal("tryStart allowed overlapping compaction for the same exploration")
	}

	g := newColdGraph(nil, nil)
	b := block{Members: []int64{1, 2}}
	nodes := map[int64]*db.Node{
		1: {ID: 1, Kind: db.KindFact, State: "done"},
		2: {ID: 2, Kind: db.KindFact, State: "done"},
	}

	var compressErr error
	go func() {
		defer c.finish(42, run)
		_, compressErr = c.compress(bg, g, b, nodes)
	}()

	select {
	case <-prov.started:
	case <-time.After(2 * time.Second):
		t.Fatal("compaction goroutine did not invoke provider.Complete")
	}

	c.Cancel(42)

	waited := make(chan struct{})
	go func() {
		c.Wait(42)
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait did not return after Cancel")
	}

	if !errors.Is(compressErr, context.Canceled) {
		t.Fatalf("compress error = %v, want context.Canceled", compressErr)
	}

	// Once finished, Cancel and Wait return immediately without blocking.
	c.Cancel(42)
	c.Wait(42)
	if got := c.ActiveCount(); got != 0 {
		t.Fatalf("ActiveCount after completion = %d, want 0", got)
	}
}

func TestCompactorCancelAllAndActiveCount(t *testing.T) {
	var nilCompactor *Compactor
	nilCompactor.CancelAll()
	if got := nilCompactor.ActiveCount(); got != 0 {
		t.Fatalf("nil ActiveCount = %d, want 0", got)
	}

	c := NewCompactor(&blockingCompactionProvider{}, "test-model")
	bg1, run1, ok1 := c.tryStart(context.Background(), 101)
	bg2, run2, ok2 := c.tryStart(context.Background(), 102)
	if !ok1 || !ok2 {
		t.Fatal("tryStart failed for two distinct explorations")
	}
	if got := c.ActiveCount(); got != 2 {
		t.Fatalf("ActiveCount = %d, want 2", got)
	}
	done1 := make(chan struct{})
	done2 := make(chan struct{})
	go func() {
		defer c.finish(101, run1)
		defer close(done1)
		<-bg1.Done()
	}()
	go func() {
		defer c.finish(102, run2)
		defer close(done2)
		<-bg2.Done()
	}()

	c.CancelAll()
	select {
	case <-done1:
	case <-time.After(2 * time.Second):
		t.Fatal("exp 101 did not exit after CancelAll")
	}
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("exp 102 did not exit after CancelAll")
	}
	c.Wait(101)
	c.Wait(102)
	if got := c.ActiveCount(); got != 0 {
		t.Fatalf("ActiveCount after CancelAll = %d, want 0", got)
	}
}

func TestCompactorFoldBlockSkipsWhenContextCanceled(t *testing.T) {
	prov := &blockingCompactionProvider{}
	c := NewCompactor(prov, "test-model")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	g := newColdGraph(nil, nil)
	c.foldBlock(ctx, nil, g, block{Members: []int64{1, 2}}, nil, nil, 1)
	if got := prov.calls.Load(); got != 0 {
		t.Fatalf("foldBlock called provider %d times despite cancelled ctx", got)
	}
}
