package syncer

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/client/secrets"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/server/api"
	serverstore "github.com/futuretea/tickgo/internal/server/store"
)

func TestTwoDeviceOfflineSyncConflictsAndRealtimeWakeup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Start real in-memory sync server
	srvStore, err := serverstore.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open server store: %v", err)
	}
	defer srvStore.Close()

	secret, err := srvStore.EnsureJWTSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureJWTSecret: %v", err)
	}
	handler, err := api.New(srvStore, api.Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         secret,
		DisableRateLimit:  true,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	// Device A and Device B local SQLite stores
	storeA, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open storeA: %v", err)
	}
	defer storeA.Close()

	storeB, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open storeB: %v", err)
	}
	defer storeB.Close()

	// 1. Device A creates offline data BEFORE ever signing in
	listA, err := storeA.CreateList(ctx, store.ListInput{Name: "Work"})
	if err != nil {
		t.Fatalf("storeA.CreateList: %v", err)
	}
	taskA, err := storeA.CreateTaskWithInput(ctx, store.TaskCreateInput{
		ListID:   &listA.ID,
		Title:    "Offline created task",
		Priority: domain.PriorityHigh,
	})
	if err != nil {
		t.Fatalf("storeA.CreateTask: %v", err)
	}
	subA, err := storeA.CreateSubtask(ctx, taskA.ID, "Subtask 1")
	if err != nil {
		t.Fatalf("storeA.CreateSubtask: %v", err)
	}

	syncA := New(ctx, storeA, secrets.NewMemorySecrets(), Callbacks{})
	defer syncA.Close()

	appliedOnB := make(chan int, 10)
	syncB := New(ctx, storeB, secrets.NewMemorySecrets(), Callbacks{
		OnDataApplied: func(n int) { appliedOnB <- n },
	})
	defer syncB.Close()

	// Register on A -> uploads offline records; Login on B -> pulls them
	if _, err := syncA.Register(ctx, httpSrv.URL, "tea@example.com", "supersecret123"); err != nil {
		t.Fatalf("syncA.Register: %v", err)
	}
	if _, err := syncB.Login(ctx, httpSrv.URL, "tea@example.com", "supersecret123"); err != nil {
		t.Fatalf("syncB.Login: %v", err)
	}

	detailB, err := storeB.GetTaskDetail(ctx, taskA.ID)
	if err != nil {
		t.Fatalf("storeB missing synced task: %v", err)
	}
	if detailB.Title != "Offline created task" || len(detailB.Subtasks) != 1 || detailB.ListID == nil || *detailB.ListID != listA.ID {
		t.Fatalf("unexpected synced detail on B: %+v", detailB)
	}

	// 2. Concurrent offline edits:
	//    - A edits task notes
	//    - B toggles Subtask 1 done (independent table -> zero clobber!)
	//    - Both edit task title, with B editing slightly later -> LWW converges both to B's title
	notesA := "Notes from Mac"
	titleA := "Title from Mac"
	if _, err := storeA.UpdateTask(ctx, taskA.ID, store.TaskUpdateInput{Title: &titleA, Notes: &notesA}); err != nil {
		t.Fatalf("storeA.UpdateTask: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	titleB := "Title from iPhone (later)"
	if _, err := storeB.UpdateTask(ctx, taskA.ID, store.TaskUpdateInput{Title: &titleB}); err != nil {
		t.Fatalf("storeB.UpdateTask: %v", err)
	}
	if _, err := storeB.ToggleSubtask(ctx, subA.ID); err != nil {
		t.Fatalf("storeB.ToggleSubtask: %v", err)
	}

	// Sync A then B then A -> both converge deterministically
	if err := syncA.SyncNow(ctx); err != nil {
		t.Fatalf("syncA.SyncNow: %v", err)
	}
	if err := syncB.SyncNow(ctx); err != nil {
		t.Fatalf("syncB.SyncNow: %v", err)
	}
	if err := syncA.SyncNow(ctx); err != nil {
		t.Fatalf("syncA second SyncNow: %v", err)
	}

	finalA, err := storeA.GetTaskDetail(ctx, taskA.ID)
	if err != nil {
		t.Fatalf("finalA GetTaskDetail: %v", err)
	}
	finalB, err := storeB.GetTaskDetail(ctx, taskA.ID)
	if err != nil {
		t.Fatalf("finalB GetTaskDetail: %v", err)
	}
	if finalA.Title != titleB || finalB.Title != titleB {
		t.Fatalf("expected LWW convergence to %q, got A=%q B=%q", titleB, finalA.Title, finalB.Title)
	}
	if len(finalA.Subtasks) != 1 || !finalA.Subtasks[0].Done {
		t.Fatalf("expected Subtask 1 done on A without clobber, got %+v", finalA.Subtasks)
	}

	// 3. Real-time WebSocket wakeup: run syncB loop, push from A -> B receives automatically!
	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()
	// Drain earlier notifications
	for len(appliedOnB) > 0 {
		<-appliedOnB
	}
	go syncB.Run(runCtx)
	time.Sleep(150 * time.Millisecond)

	liveTask, err := storeA.CreateTaskWithInput(ctx, store.TaskCreateInput{Title: "Real-time pushed task"})
	if err != nil {
		t.Fatalf("storeA create live task: %v", err)
	}
	if err := syncA.SyncNow(ctx); err != nil {
		t.Fatalf("syncA live push: %v", err)
	}

	select {
	case <-appliedOnB:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Device B to receive real-time WS wakeup sync")
	}

	if _, err := storeB.GetTaskDetail(ctx, liveTask.ID); err != nil {
		t.Fatalf("Device B did not receive live pushed task: %v", err)
	}

	// 4. Logout clears tokens but preserves local SQLite data
	stAfterLogout := syncB.Logout(ctx)
	if stAfterLogout.LoggedIn || stAfterLogout.State != StateLocalOnly {
		t.Fatalf("unexpected status after logout: %+v", stAfterLogout)
	}
	if _, err := storeB.GetTaskDetail(ctx, liveTask.ID); err != nil {
		t.Fatalf("Logout should preserve local tasks: %v", err)
	}

	// 5. Signing into a DIFFERENT account on Device B refuses to upload previous owner's local DB
	if _, err := syncB.Register(ctx, httpSrv.URL, "other@example.com", "anotherpass123"); err == nil {
		t.Fatal("expected switching to a different account on an owned local DB to be rejected")
	}
}

func TestSplitPagePullMinSeqResyncConcurrentRefreshAndTagCollisions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	srvStore, err := serverstore.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open server store: %v", err)
	}
	defer srvStore.Close()

	secret, err := srvStore.EnsureJWTSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureJWTSecret: %v", err)
	}
	handler, err := api.New(srvStore, api.Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         secret,
		DisableRateLimit:  true,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	defer handler.Close()
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	storeA, _ := store.Open(ctx, ":memory:")
	defer storeA.Close()
	storeB, _ := store.Open(ctx, ":memory:")
	defer storeB.Close()
	storeC, _ := store.Open(ctx, ":memory:")
	defer storeC.Close()

	syncA := New(ctx, storeA, secrets.NewMemorySecrets(), Callbacks{})
	defer syncA.Close()
	syncB := New(ctx, storeB, secrets.NewMemorySecrets(), Callbacks{})
	defer syncB.Close()
	syncC := New(ctx, storeC, secrets.NewMemorySecrets(), Callbacks{})
	defer syncC.Close()

	if _, err := syncA.Register(ctx, httpSrv.URL, "multi@example.com", "supersecret123"); err != nil {
		t.Fatalf("syncA.Register: %v", err)
	}

	// P1-4: 3 devices create identically-named "work" tag within the same UUIDv7 timestamp window
	tagA, _ := storeA.CreateTag(ctx, store.TagInput{Name: "work"})
	tagB, _ := storeB.CreateTag(ctx, store.TagInput{Name: "work"})
	tagC, _ := storeC.CreateTag(ctx, store.TagInput{Name: "work"})
	if tagA.ID[:6] != tagB.ID[:6] || tagB.ID[:6] != tagC.ID[:6] {
		t.Log("UUIDv7 6-char prefix happened to cross boundary")
	}

	// P0-1: Create parent list L1, task T1 in L1, subtask S1, tag link (T1, tagA), focus F1,
	// plus 520 filler tasks so pull spans multiple 500-item pages, THEN edit L1 and T1 so
	// parents land on Page 2 while children sit on Page 1.
	list1, err := storeA.CreateList(ctx, store.ListInput{Name: "Project Alpha"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	parentTask, err := storeA.CreateTaskWithInput(ctx, store.TaskCreateInput{
		ListID: &list1.ID,
		Title:  "Parent task",
		TagIDs: []string{tagA.ID},
	})
	if err != nil {
		t.Fatalf("CreateTask parent: %v", err)
	}
	sub1, err := storeA.CreateSubtask(ctx, parentTask.ID, "Child subtask")
	if err != nil {
		t.Fatalf("CreateSubtask: %v", err)
	}
	focus1, err := storeA.SaveFocusSession(ctx, domain.FocusSession{
		TaskID:     &parentTask.ID,
		Mode:       domain.FocusModePomodoro,
		PlannedSec: 1500,
		ActualSec:  1500,
		Status:     domain.FocusStatusCompleted,
	})
	if err != nil {
		t.Fatalf("SaveFocusSession: %v", err)
	}
	if err := syncA.SyncNow(ctx); err != nil {
		t.Fatalf("initial syncA: %v", err)
	}

	for i := 0; i < 520; i++ {
		if _, err := storeA.CreateTaskWithInput(ctx, store.TaskCreateInput{
			Title: fmt.Sprintf("Filler %03d", i),
		}); err != nil {
			t.Fatalf("create filler %d: %v", i, err)
		}
	}
	if err := syncA.SyncNow(ctx); err != nil {
		t.Fatalf("filler syncA: %v", err)
	}

	// Edit parents AFTER the 520 fillers so L1 and parentTask move to Page 2 (>500)
	if _, err := storeA.UpdateList(ctx, list1.ID, store.ListInput{Name: "Project Alpha Renamed"}); err != nil {
		t.Fatalf("UpdateList: %v", err)
	}
	renamed := "Parent task edited on page 2"
	if _, err := storeA.UpdateTask(ctx, parentTask.ID, store.TaskUpdateInput{Title: &renamed}); err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	if err := syncA.SyncNow(ctx); err != nil {
		t.Fatalf("parent-update syncA: %v", err)
	}

	// P0-2: Advance global min_available_seq ABOVE all existing rows (e.g. 5000) so even multi-page
	// initial pull from 0 crosses sequences < min_available_seq.
	if err := srvStore.SetMinAvailableSeq(ctx, 5000); err != nil {
		t.Fatalf("SetMinAvailableSeq: %v", err)
	}

	// Device B & C login (uploading their colliding "work" tags) and pull all 520+ items across pages
	if _, err := syncB.Login(ctx, httpSrv.URL, "multi@example.com", "supersecret123"); err != nil {
		t.Fatalf("syncB.Login failed (P0-1/P0-2/P1-4): %v", err)
	}
	if _, err := syncC.Login(ctx, httpSrv.URL, "multi@example.com", "supersecret123"); err != nil {
		t.Fatalf("syncC.Login failed (P1-4 3rd colliding tag): %v", err)
	}
	if err := syncB.SyncNow(ctx); err != nil {
		t.Fatalf("syncB follow-up SyncNow must NOT loop RESYNC_REQUIRED: %v", err)
	}

	// Verify zero dropped children & intact parent FKs on Device B
	detailB, err := storeB.GetTaskDetail(ctx, parentTask.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail on B: %v", err)
	}
	if detailB.ListID == nil || *detailB.ListID != list1.ID {
		t.Fatalf("parentTask ListID corrupted on split-page pull: %v, want %s", detailB.ListID, list1.ID)
	}
	if len(detailB.Subtasks) != 1 || detailB.Subtasks[0].ID != sub1.ID {
		t.Fatalf("subtask dropped on split-page pull: %+v", detailB.Subtasks)
	}
	if len(detailB.TagIDs) != 1 || detailB.TagIDs[0] != tagA.ID {
		t.Fatalf("task_tag dropped on split-page pull: %+v", detailB.TagIDs)
	}
	fStats, err := storeB.FocusStats(ctx, time.Now().UnixMilli(), "UTC")
	if err != nil || len(fStats.RecentSessions) != 1 || fStats.RecentSessions[0].ID != focus1.ID ||
		fStats.RecentSessions[0].TaskID == nil || *fStats.RecentSessions[0].TaskID != parentTask.ID {
		t.Fatalf("focus session TaskID corrupted on split-page pull: %+v (err=%v)", fStats.RecentSessions, err)
	}
	lastSeqB, err := storeB.LastServerSeq(ctx)
	if err != nil || lastSeqB < 5000 {
		t.Fatalf("expected Device B last_server_seq clamped >= 5000, got %d (err=%v)", lastSeqB, err)
	}

	// P0-3: Concurrent refreshTokens calls singleflight cleanly without triggering token reuse revocation
	syncB.mu.Lock()
	epochB := syncB.sessionEpoch
	baseURLB := syncB.serverURL
	syncB.mu.Unlock()
	oldAccess, _ := syncB.secrets.Get(secretAccessToken)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := syncB.refreshTokens(ctx, baseURLB, epochB, oldAccess)
			if err != nil {
				errs <- err
				return
			}
			if tok == "" {
				errs <- fmt.Errorf("empty refreshed token")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent refreshTokens failed (reuse race): %v", err)
	}
	// Session must remain healthy after concurrent refreshes
	if err := syncB.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after concurrent refreshes failed: %v", err)
	}

	// P0-2 zombie reconciliation: simulate server GC purging a previously synced row completely
	// while Device B also has a brand-new unsynced local task in sync_outbox.
	unsyncedLocal, err := storeB.CreateTaskWithInput(ctx, store.TaskCreateInput{Title: "Keep me unsynced"})
	if err != nil {
		t.Fatalf("CreateTaskWithInput unsynced: %v", err)
	}
	// Apply an empty full snapshot representing a server where all previously synced items were GC'd.
	if _, err := storeB.ApplyRemoteChanges(ctx, nil, 6000, time.Now().UnixMilli(), true); err != nil {
		t.Fatalf("ApplyRemoteChanges full snapshot prune: %v", err)
	}
	if _, err := storeB.GetTaskDetail(ctx, parentTask.ID); err == nil {
		t.Fatal("expected GC'd parentTask absent from full snapshot to be pruned locally (no zombie)")
	}
	if _, err := storeB.GetTaskDetail(ctx, unsyncedLocal.ID); err != nil {
		t.Fatalf("expected unsynced local task in outbox to survive full snapshot prune: %v", err)
	}
}

type countingSecretStore struct {
	inner    SecretStore
	mu       sync.Mutex
	getCalls int
}

func (c *countingSecretStore) Get(key string) (string, error) {
	c.mu.Lock()
	c.getCalls++
	c.mu.Unlock()
	return c.inner.Get(key)
}

func (c *countingSecretStore) Set(key, value string) error { return c.inner.Set(key, value) }
func (c *countingSecretStore) Delete(key string) error     { return c.inner.Delete(key) }

func TestLocalOnlyStartupSkipsKeychainRead(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Without persisted server_url/user_id, startup must not poke OS Keychain.
	sec := &countingSecretStore{inner: secrets.NewMemorySecrets()}
	eng := New(ctx, st, sec, Callbacks{})
	defer eng.Close()
	if sec.getCalls != 0 {
		t.Fatalf("local-only startup Get() calls = %d, want 0", sec.getCalls)
	}
	if status := eng.Status(ctx); status.LoggedIn {
		t.Fatalf("expected LoggedIn=false for local-only store, got %+v", status)
	}

	// Once server_url and user_id are persisted, startup reads refresh token once to restore session.
	if err := st.SetMeta(ctx, "server_url", "https://sync.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMeta(ctx, "user_id", "user-1"); err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(secretRefreshToken, "tok-refresh"); err != nil {
		t.Fatal(err)
	}
	eng2 := New(ctx, st, sec, Callbacks{})
	defer eng2.Close()
	if sec.getCalls != 1 {
		t.Fatalf("logged-in startup Get() calls = %d, want 1", sec.getCalls)
	}
	if status := eng2.Status(ctx); !status.LoggedIn {
		t.Fatalf("expected LoggedIn=true when server_url/user_id/refresh present, got %+v", status)
	}
}

func TestDeletedUserTransitionsToAuthExpiredAndPreservesLocalData(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	srvStore, err := serverstore.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open server store: %v", err)
	}
	defer srvStore.Close()

	secret, err := srvStore.EnsureJWTSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureJWTSecret: %v", err)
	}
	handler, err := api.New(srvStore, api.Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         secret,
		DisableRateLimit:  true,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	defer handler.Close()
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	storeA, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open storeA: %v", err)
	}
	defer storeA.Close()
	storeB, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open storeB: %v", err)
	}
	defer storeB.Close()

	listA, err := storeA.CreateList(ctx, store.ListInput{Name: "Work"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	taskA, err := storeA.CreateTaskWithInput(ctx, store.TaskCreateInput{
		ListID: &listA.ID,
		Title:  "Critical synced task",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := storeA.CreateSubtask(ctx, taskA.ID, "Keep subtask"); err != nil {
		t.Fatalf("CreateSubtask: %v", err)
	}

	syncA := New(ctx, storeA, secrets.NewMemorySecrets(), Callbacks{})
	defer syncA.Close()
	syncB := New(ctx, storeB, secrets.NewMemorySecrets(), Callbacks{})
	defer syncB.Close()

	if _, err := syncA.Register(ctx, httpSrv.URL, "deleted-e2e@example.com", "supersecret123"); err != nil {
		t.Fatalf("syncA.Register: %v", err)
	}
	if _, err := syncB.Login(ctx, httpSrv.URL, "deleted-e2e@example.com", "supersecret123"); err != nil {
		t.Fatalf("syncB.Login: %v", err)
	}
	if _, err := storeB.GetTaskDetail(ctx, taskA.ID); err != nil {
		t.Fatalf("storeB missing initial synced task: %v", err)
	}

	// Admin deletes the user on the server while both clients still hold unexpired 15m JWTs.
	if _, err := srvStore.DeleteUser(ctx, "deleted-e2e@example.com"); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if err := srvStore.SetMinAvailableSeq(ctx, 5000); err != nil {
		t.Fatalf("SetMinAvailableSeq: %v", err)
	}

	t.Run("PushAfterDeleteEntersAuthExpired", func(t *testing.T) {
		unsynced, err := storeA.CreateTaskWithInput(ctx, store.TaskCreateInput{Title: "Unsynced after delete"})
		if err != nil {
			t.Fatalf("CreateTask on A: %v", err)
		}
		if err := syncA.SyncNow(ctx); err == nil {
			t.Fatal("expected syncA.SyncNow to fail after account deletion")
		}
		if st := syncA.Status(ctx); st.State != StateAuthExpired {
			t.Fatalf("syncA state = %q (err=%q), want %q", st.State, st.LastError, StateAuthExpired)
		}
		if _, err := storeA.GetTaskDetail(ctx, taskA.ID); err != nil {
			t.Fatalf("synced task lost on A: %v", err)
		}
		if _, err := storeA.GetTaskDetail(ctx, unsynced.ID); err != nil {
			t.Fatalf("unsynced task lost on A: %v", err)
		}
	})

	t.Run("ResyncAndFullPullAfterDeleteNeverWipeLocalData", func(t *testing.T) {
		// 1) Stale cursor (< min_available_seq) with empty outbox must fail with StateAuthExpired, not resync empty.
		if err := syncB.SyncNow(ctx); err == nil {
			t.Fatal("expected syncB.SyncNow (stale cursor) to fail after account deletion")
		}
		if st := syncB.Status(ctx); st.State != StateAuthExpired {
			t.Fatalf("syncB state (stale cursor) = %q (err=%q), want %q", st.State, st.LastError, StateAuthExpired)
		}

		// 2) Direct full=1 snapshot pull (last_server_seq=0) must ALSO fail 401 -> StateAuthExpired and never prune local rows.
		if err := storeB.SetMeta(ctx, "last_server_seq", "0"); err != nil {
			t.Fatalf("reset last_server_seq on B: %v", err)
		}
		syncB.mu.Lock()
		syncB.state = StateIdle
		syncB.mu.Unlock()
		if err := syncB.SyncNow(ctx); err == nil {
			t.Fatal("expected syncB.SyncNow (full=1) to fail after account deletion")
		}
		if st := syncB.Status(ctx); st.State != StateAuthExpired {
			t.Fatalf("syncB state (full=1) = %q (err=%q), want %q", st.State, st.LastError, StateAuthExpired)
		}

		detailB, err := storeB.GetTaskDetail(ctx, taskA.ID)
		if err != nil {
			t.Fatalf("local synced task was wiped on B after deleted-user full pull: %v", err)
		}
		if detailB.ListID == nil || *detailB.ListID != listA.ID || len(detailB.Subtasks) != 1 || detailB.Subtasks[0].Title != "Keep subtask" {
			t.Fatalf("local task hierarchy corrupted on B: %+v", detailB)
		}
	})

	t.Run("WSDialAfterDeleteEntersAuthExpired", func(t *testing.T) {
		syncB.mu.Lock()
		baseURL := syncB.serverURL
		epoch := syncB.sessionEpoch
		syncB.state = StateIdle
		syncB.mu.Unlock()

		conn, err := syncB.dialSyncWS(ctx, baseURL, epoch)
		if conn != nil {
			_ = conn.CloseNow()
		}
		if !errors.Is(err, errAuthExpired) {
			t.Fatalf("dialSyncWS(deleted user) err = %v, want errAuthExpired", err)
		}
	})
}
