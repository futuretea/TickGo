package main

import (
	"context"
	"time"
)

type externalChangeWatcher struct {
	checkVersion func(context.Context) (int64, error)
	onChange     func()
	interval     time.Duration
	wakeCh       chan struct{}
}

func newExternalChangeWatcher(
	checkVersion func(context.Context) (int64, error),
	onChange func(),
	interval time.Duration,
) *externalChangeWatcher {
	if interval <= 0 {
		interval = 1500 * time.Millisecond
	}
	return &externalChangeWatcher{
		checkVersion: checkVersion,
		onChange:     onChange,
		interval:     interval,
		wakeCh:       make(chan struct{}, 1),
	}
}

// Wake requests an immediate non-blocking data_version check on the watcher goroutine.
func (w *externalChangeWatcher) Wake() {
	if w == nil {
		return
	}
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

// Run polls PRAGMA data_version on a single goroutine until ctx is canceled.
func (w *externalChangeWatcher) Run(ctx context.Context) {
	if w == nil || w.checkVersion == nil {
		return
	}
	var lastVersion int64
	initialized := false
	poll := func() {
		qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		v, err := w.checkVersion(qCtx)
		cancel()
		if err != nil {
			return
		}
		if !initialized {
			lastVersion = v
			initialized = true
			return
		}
		if v != lastVersion {
			lastVersion = v
			if w.onChange != nil {
				w.onChange()
			}
		}
	}

	poll()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll()
		case <-w.wakeCh:
			poll()
		}
	}
}
