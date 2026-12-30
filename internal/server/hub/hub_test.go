package hub

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func TestHubTryRegisterEnforcesPerUserAndGlobalCaps(t *testing.T) {
	h := NewWithLimits(2, 3)

	_, unregA1, ok := h.TryRegister("user-a", "dev-1", nil)
	if !ok {
		t.Fatal("expected user-a conn 1 to succeed")
	}
	_, unregA2, ok := h.TryRegister("user-a", "dev-2", nil)
	if !ok {
		t.Fatal("expected user-a conn 2 to succeed")
	}

	// Exceeding per-user cap must reject without disturbing existing slots.
	if c, unreg, ok := h.TryRegister("user-a", "dev-3", nil); ok || c != nil || unreg != nil {
		t.Fatalf("expected user-a conn 3 to be rejected, got ok=%v client=%v", ok, c)
	}

	// Another user can still register until global cap is reached.
	_, unregB1, ok := h.TryRegister("user-b", "dev-1", nil)
	if !ok {
		t.Fatal("expected user-b conn 1 to succeed within global cap")
	}

	// Exceeding global cap must reject even for a brand-new user.
	if c, unreg, ok := h.TryRegister("user-c", "dev-1", nil); ok || c != nil || unreg != nil {
		t.Fatalf("expected user-c conn 1 to be rejected at global cap, got ok=%v client=%v", ok, c)
	}

	// Idempotent double unregister must release only ONE slot, never underflow total.
	unregA1()
	unregA1()

	_, unregC1, ok := h.TryRegister("user-c", "dev-1", nil)
	if !ok {
		t.Fatal("expected user-c conn 1 to succeed after user-a released 1 slot")
	}
	// Global cap (3) is full again; double-unregister must NOT have freed a phantom 2nd slot.
	if _, _, ok := h.TryRegister("user-d", "dev-1", nil); ok {
		t.Fatal("expected global cap to remain enforced after idempotent double unregister")
	}

	// User-a now has 1 slot used and can re-register once global space is freed.
	unregB1()
	_, unregA3, ok := h.TryRegister("user-a", "dev-3", nil)
	if !ok {
		t.Fatal("expected user-a conn 3 to succeed after slots were released")
	}

	unregA2()
	unregA3()
	unregC1()
}

func TestHubTryRegisterConcurrentLimitsAndIdempotentUnregister(t *testing.T) {
	const (
		maxPerUser = 2
		maxTotal   = 5
		users      = 6
		attempts   = 8
	)
	h := NewWithLimits(maxPerUser, maxTotal)

	var (
		wg            sync.WaitGroup
		totalAccepted atomic.Int32
		perUserMu     sync.Mutex
		perUserCount  = make(map[string]int)
		unregsMu      sync.Mutex
		unregs        []func()
		startCh       = make(chan struct{})
	)

	for u := 0; u < users; u++ {
		uid := fmt.Sprintf("user-%d", u)
		for a := 0; a < attempts; a++ {
			dev := fmt.Sprintf("dev-%d", a)
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startCh
				_, cancel := context.WithCancel(context.Background())
				_, unreg, ok := h.TryRegister(uid, dev, cancel)
				if !ok {
					cancel()
					return
				}
				totalAccepted.Add(1)
				perUserMu.Lock()
				perUserCount[uid]++
				perUserMu.Unlock()
				unregsMu.Lock()
				unregs = append(unregs, func() {
					unreg()
					unreg()
					cancel()
				})
				unregsMu.Unlock()
			}()
		}
	}

	close(startCh)
	wg.Wait()

	if got := int(totalAccepted.Load()); got != maxTotal {
		t.Fatalf("concurrent total accepted = %d, want exact maxTotal=%d", got, maxTotal)
	}
	for uid, cnt := range perUserCount {
		if cnt > maxPerUser {
			t.Fatalf("user %s accepted %d concurrent connections, exceeds maxPerUser=%d", uid, cnt, maxPerUser)
		}
	}

	// Release all slots concurrently (including concurrent Disconnect/CloseAll) and verify full recovery.
	var relWG sync.WaitGroup
	for _, fn := range unregs {
		relWG.Add(1)
		go func(f func()) {
			defer relWG.Done()
			f()
		}(fn)
	}
	h.Disconnect("user-0", "")
	h.CloseAll()
	relWG.Wait()

	// All maxTotal slots must be reusable again.
	var reused []func()
	for i := 0; i < maxTotal; i++ {
		_, unreg, ok := h.TryRegister(fmt.Sprintf("fresh-%d", i), "dev-1", nil)
		if !ok {
			t.Fatalf("expected fresh registration %d/%d to succeed after cleanup", i+1, maxTotal)
		}
		reused = append(reused, unreg)
	}
	if _, _, ok := h.TryRegister("overflow", "dev-1", nil); ok {
		t.Fatal("expected registration beyond maxTotal to fail after reuse")
	}
	for _, unreg := range reused {
		unreg()
	}
}
