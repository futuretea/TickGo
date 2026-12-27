package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestExternalChangeWatcher(t *testing.T) {
	var version atomic.Int64
	version.Store(1)
	var failNext atomic.Bool
	changedCh := make(chan struct{}, 4)

	w := newExternalChangeWatcher(
		func(ctx context.Context) (int64, error) {
			if failNext.Swap(false) {
				return 0, errors.New("transient busy")
			}
			return version.Load(), nil
		},
		func() {
			select {
			case changedCh <- struct{}{}:
			default:
			}
		},
		20*time.Millisecond,
	)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		w.Run(ctx)
		close(done)
	}()

	// Initial baseline must not trigger false-positive change event.
	select {
	case <-changedCh:
		t.Fatal("unexpected change notification on initial baseline")
	case <-time.After(45 * time.Millisecond):
	}

	// Transient error must recover cleanly without spurious callback.
	failNext.Store(true)
	w.Wake()
	time.Sleep(25 * time.Millisecond)

	// External version bump + concurrent non-blocking Wake() calls must notify promptly and race-free.
	version.Store(2)
	for i := 0; i < 8; i++ {
		go w.Wake()
	}
	select {
	case <-changedCh:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("timed out waiting for external change notification")
	}

	// Stable version must not fire a duplicate event.
	select {
	case <-changedCh:
		t.Fatal("unexpected duplicate notification for unchanged version")
	case <-time.After(50 * time.Millisecond):
	}

	cancel()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("watcher goroutine did not exit after context cancellation")
	}
}
