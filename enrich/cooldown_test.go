package enrich

import (
	"testing"
	"time"
)

func TestCooldownPrunesExpiredAndCapsSize(t *testing.T) {
	e := &Engine{}

	// Seed expired entries and force the next prune window to be due.
	expired := time.Now().Add(-cooldown - time.Minute)
	for i := int64(1); i <= 50; i++ {
		key := string(rune(jobDNS)) + ":" + itoa(i)
		e.cool.Store(key, expired)
	}
	e.coolCount.Store(50)
	e.coolLastPrune = expired

	// Calling onCooldown triggers pruning of expired entries while keeping the new one.
	if e.onCooldown(job{kind: jobDNS, id: 999999}) {
		t.Fatal("fresh job should not be on cooldown")
	}
	var count int
	e.cool.Range(func(_, _ any) bool {
		count++
		return true
	})
	if count != 1 {
		t.Fatalf("expected expired entries to be pruned leaving 1 entry, got %d", count)
	}

	// Verify hard cap prevents unbounded growth even when all entries are fresh.
	e2 := &Engine{}
	for i := int64(1); i <= maxCooldownEntries+500; i++ {
		e2.onCooldown(job{kind: jobHTTP, id: i})
	}
	var count2 int
	e2.cool.Range(func(_, _ any) bool {
		count2++
		return true
	})
	if count2 > maxCooldownEntries {
		t.Fatalf("cooldown map grew past cap: got %d, max %d", count2, maxCooldownEntries)
	}
}
