package eval

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestAcquireEvalLockSerializesParallelEval(t *testing.T) {
	dir := t.TempDir()
	release1, err := acquireEvalLock(context.Background(), dir, nil)
	if err != nil {
		t.Fatalf("first lock failed: %v", err)
	}

	var waited atomic.Bool
	acquired2 := make(chan func(), 1)
	go func() {
		rel, err := acquireEvalLock(context.Background(), dir, func(string) {
			waited.Store(true)
		})
		if err == nil {
			acquired2 <- rel
		}
	}()

	// Wait briefly to confirm second caller blocks while first holds the lock
	select {
	case rel := <-acquired2:
		rel()
		release1()
		t.Fatalf("second caller acquired lock while first still held it")
	case <-time.After(150 * time.Millisecond):
	}
	if !waited.Load() {
		release1()
		t.Fatalf("expected second caller to invoke onProgress while waiting")
	}

	release1()
	select {
	case rel2 := <-acquired2:
		rel2()
	case <-time.After(2 * time.Second):
		t.Fatalf("second caller did not acquire lock after release")
	}
}
