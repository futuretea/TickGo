package store

import (
	"context"
	"strings"
	"testing"

	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func queryTagRowForTest(t *testing.T, st *Store, id string) (name, norm string, updatedAt int64, deleted bool) {
	t.Helper()
	rows, err := st.db.Query(context.Background(), `SELECT name, normalized_name, updated_at_ms, deleted_at_ms FROM tags WHERE id = ?`, id)
	if err != nil {
		t.Fatalf("query tag %q failed: %v", id, err)
	}
	if len(rows.Values) != 1 {
		t.Fatalf("query tag %q returned %d rows, want 1", id, len(rows.Values))
	}
	r := rows.Values[0]
	return asString(r[0]), asString(r[1]), asInt64(r[2]), r[3] != nil
}

func makeTagChange(t *testing.T, tg domain.Tag, seq, ts int64, dev string, deleted bool) syncproto.ChangeRecord {
	t.Helper()
	tg.UpdatedAtMs = ts
	tg.UpdatedByDevice = dev
	if deleted {
		tg.DeletedAtMs = &ts
	} else {
		tg.DeletedAtMs = nil
	}
	return syncproto.ChangeRecord{
		ServerSeq:       seq,
		EntityType:      syncproto.EntityTag,
		EntityID:        tg.ID,
		UpdatedAtMs:     ts,
		UpdatedByDevice: dev,
		DeletedAtMs:     tg.DeletedAtMs,
		Payload:         mustMarshalRawJSON(t, tg),
	}
}

func ackAllOutboxForTest(t *testing.T, st *Store) {
	t.Helper()
	ctx := context.Background()
	out, err := st.ReadOutbox(ctx, 200)
	if err != nil {
		t.Fatalf("ReadOutbox failed: %v", err)
	}
	acks := make([]OutboxAck, 0, len(out))
	for _, c := range out {
		acks = append(acks, OutboxAck{EntityType: c.EntityType, EntityID: c.EntityID, UpdatedAtMs: c.UpdatedAtMs})
	}
	if err := st.AckOutbox(ctx, acks); err != nil {
		t.Fatalf("AckOutbox failed: %v", err)
	}
}

func TestRemoteTagNormalizationParityAndMalformedFallback(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ts := int64(1_700_000_001_000)
	delTs := ts + 500
	changes := []syncproto.ChangeRecord{
		makeTagChange(t, domain.Tag{ID: "01950000-0000-7000-8000-000000000001", Name: "  #Deep   Work ", Color: "#0ea5e9"}, 1, ts, "dev-remote", false),
		makeTagChange(t, domain.Tag{ID: "01950000-0000-7000-8000-000000000002", Name: "  #Work  ", Color: "#22c55e"}, 2, ts+1, "dev-remote", false),
		// Malformed active remote tags and empty-payload tombstone must never abort ApplyRemoteChanges.
		makeTagChange(t, domain.Tag{ID: "01950000-0000-7000-8000-000000000003", Name: "", Color: "#94a3b8"}, 3, ts+2, "dev-remote", false),
		makeTagChange(t, domain.Tag{ID: "01950000-0000-7000-8000-000000000004", Name: "   #   ", Color: "#94a3b8"}, 4, ts+3, "dev-remote", false),
		{
			ServerSeq:       5,
			EntityType:      syncproto.EntityTag,
			EntityID:        "01950000-0000-7000-8000-000000000005",
			UpdatedAtMs:     delTs,
			UpdatedByDevice: "dev-remote",
			DeletedAtMs:     &delTs,
			Payload:         nil,
		},
	}
	applied, err := st.ApplyRemoteChanges(ctx, changes, 5, delTs, false)
	if err != nil {
		t.Fatalf("ApplyRemoteChanges failed: %v", err)
	}
	if applied != 5 {
		t.Fatalf("ApplyRemoteChanges applied = %d, want 5", applied)
	}

	name1, norm1, _, _ := queryTagRowForTest(t, st, "01950000-0000-7000-8000-000000000001")
	if name1 != "Deep Work" || norm1 != "deep work" {
		t.Fatalf("normalized remote tag 1 = (%q, %q), want (%q, %q)", name1, norm1, "Deep Work", "deep work")
	}
	name2, norm2, _, _ := queryTagRowForTest(t, st, "01950000-0000-7000-8000-000000000002")
	if name2 != "Work" || norm2 != "work" {
		t.Fatalf("normalized remote tag 2 = (%q, %q), want (%q, %q)", name2, norm2, "Work", "work")
	}
	_, norm3, _, _ := queryTagRowForTest(t, st, "01950000-0000-7000-8000-000000000003")
	if norm3 != "01950000-0000-7000-8000-000000000003" {
		t.Fatalf("malformed empty tag norm = %q, want fallback ID", norm3)
	}
	_, norm4, _, _ := queryTagRowForTest(t, st, "01950000-0000-7000-8000-000000000004")
	if norm4 != "01950000-0000-7000-8000-000000000004" {
		t.Fatalf("malformed hash-only tag norm = %q, want fallback ID", norm4)
	}
	_, norm5, _, del5 := queryTagRowForTest(t, st, "01950000-0000-7000-8000-000000000005")
	if !del5 || norm5 != "01950000-0000-7000-8000-000000000005" {
		t.Fatalf("empty-payload tombstone = (norm=%q, deleted=%v), want (fallback ID, true)", norm5, del5)
	}

	// Malformed active tag whose ID collides with an existing literal tag name must still not brick sync.
	collideID := "01950000-0000-7000-8000-0000000000ee"
	if _, err := st.CreateTag(ctx, TagInput{Name: collideID}); err != nil {
		t.Fatalf("CreateTag(collideID) failed: %v", err)
	}
	if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
		makeTagChange(t, domain.Tag{ID: collideID, Name: "", Color: "#94a3b8"}, 6, delTs+10, "dev-remote", false),
	}, 6, delTs+10, false); err != nil {
		t.Fatalf("ApplyRemoteChanges malformed ID collision failed: %v", err)
	}
	_, normCollide, _, _ := queryTagRowForTest(t, st, collideID)
	if normCollide != collideID+"#"+collideID {
		t.Fatalf("malformed colliding tag norm = %q, want %q", normCollide, collideID+"#"+collideID)
	}

	// CreateTag and QuickAddTask must reuse the normalized remote tags instead of creating duplicates.
	reusedDeep, err := st.CreateTag(ctx, TagInput{Name: "deep   work"})
	if err != nil {
		t.Fatalf("CreateTag(deep work) failed: %v", err)
	}
	if reusedDeep.ID != "01950000-0000-7000-8000-000000000001" {
		t.Fatalf("CreateTag spawned duplicate %q, want remote tag %q", reusedDeep.ID, "01950000-0000-7000-8000-000000000001")
	}
	task, err := st.QuickAddTask(ctx, QuickAddInput{RawText: "Prepare demo #Work", NowMs: ts + 1000, Timezone: "UTC"})
	if err != nil {
		t.Fatalf("QuickAddTask failed: %v", err)
	}
	detail, err := st.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail failed: %v", err)
	}
	if len(detail.TagIDs) != 1 || detail.TagIDs[0] != "01950000-0000-7000-8000-000000000002" {
		t.Fatalf("QuickAddTask tagIDs = %v, want [01950000-0000-7000-8000-000000000002]", detail.TagIDs)
	}
}

func TestRemoteTagCollisionWithLiteralHashNameDoesNotBrickSync(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	tagA, err := st.CreateTag(ctx, TagInput{Name: "Work"})
	if err != nil {
		t.Fatalf("CreateTag(Work) failed: %v", err)
	}
	tagBId := "01950000-0000-7000-8000-000000000002"
	tagLit, err := st.CreateTag(ctx, TagInput{Name: "work#" + tagBId})
	if err != nil {
		t.Fatalf("CreateTag(literal) failed: %v", err)
	}
	tagCSharp, err := st.CreateTag(ctx, TagInput{Name: "c#1"})
	if err != nil {
		t.Fatalf("CreateTag(c#1) failed: %v", err)
	}

	ts := tagA.UpdatedAtMs + 1000
	tagB := domain.Tag{ID: tagBId, Name: "Work", Color: "#f97316"}
	if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
		makeTagChange(t, tagB, 10, ts, "dev-remote", false),
	}, 10, ts, false); err != nil {
		t.Fatalf("ApplyRemoteChanges collided with literal hash tag and failed: %v", err)
	}

	_, normB, _, _ := queryTagRowForTest(t, st, tagBId)
	wantFallback := "work#" + tagBId + "#2"
	if normB != wantFallback {
		t.Fatalf("tagB normalized_name = %q, want %q", normB, wantFallback)
	}

	// Deleting tagA heals tagB to canonical "work" without disturbing literal "#"-containing tags.
	if err := st.DeleteTag(ctx, tagA.ID); err != nil {
		t.Fatalf("DeleteTag(tagA) failed: %v", err)
	}
	_, normB, _, _ = queryTagRowForTest(t, st, tagBId)
	if normB != "work" {
		t.Fatalf("tagB normalized_name after DeleteTag(tagA) = %q, want %q", normB, "work")
	}
	_, normLit, _, _ := queryTagRowForTest(t, st, tagLit.ID)
	if normLit != "work#"+tagBId {
		t.Fatalf("literal tag norm altered: got %q, want %q", normLit, "work#"+tagBId)
	}
	_, normCSharp, _, _ := queryTagRowForTest(t, st, tagCSharp.ID)
	if normCSharp != "c#1" {
		t.Fatalf("c#1 literal tag norm altered: got %q, want %q", normCSharp, "c#1")
	}

	// Cascading multi-hop healing: lower-ID literal tag displaced by higher-ID collided tag settles in one call.
	stCascade, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open stCascade failed: %v", err)
	}
	defer stCascade.Close()

	baseTag, err := stCascade.CreateTag(ctx, TagInput{Name: "Work"})
	if err != nil {
		t.Fatalf("CreateTag(Work) failed: %v", err)
	}
	higherID := "01950000-0000-7000-8000-000000000020"
	lowerID := "01950000-0000-7000-8000-000000000010"
	tsCascade := baseTag.UpdatedAtMs + 1000
	if _, err := stCascade.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
		makeTagChange(t, domain.Tag{ID: higherID, Name: "Work"}, 1, tsCascade, "dev-h", false),
		makeTagChange(t, domain.Tag{ID: lowerID, Name: "work#" + higherID}, 2, tsCascade+1, "dev-l", false),
	}, 2, tsCascade+1, false); err != nil {
		t.Fatalf("ApplyRemoteChanges(cascade setup) failed: %v", err)
	}
	if err := stCascade.DeleteTag(ctx, baseTag.ID); err != nil {
		t.Fatalf("DeleteTag(baseTag) failed: %v", err)
	}
	_, normHigher, _, _ := queryTagRowForTest(t, stCascade, higherID)
	_, normLower, _, _ := queryTagRowForTest(t, stCascade, lowerID)
	if normHigher != "work" || normLower != "work#"+higherID {
		t.Fatalf("cascading heal = (higher=%q, lower=%q), want (work, %q)", normHigher, normLower, "work#"+higherID)
	}
}

func TestMultiLeadingHashTagIdempotencyAcrossSyncCreateUpdate(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	// 1) Remote sync with "##Work" and "###" must stay canonical/non-bricking with zero same-tx drift.
	ts := int64(1_700_000_020_000)
	remoteWorkID := "01950000-0000-7000-8000-000000000101"
	remoteHashesID := "01950000-0000-7000-8000-000000000102"
	if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
		makeTagChange(t, domain.Tag{ID: remoteWorkID, Name: "##Work", Color: "#0ea5e9"}, 1, ts, "dev-r", false),
		makeTagChange(t, domain.Tag{ID: remoteHashesID, Name: "###", Color: "#94a3b8"}, 2, ts+1, "dev-r", false),
	}, 2, ts+1, false); err != nil {
		t.Fatalf("ApplyRemoteChanges multi-hash failed: %v", err)
	}
	rName, rNorm, _, _ := queryTagRowForTest(t, st, remoteWorkID)
	if rName != "Work" || rNorm != "work" {
		t.Fatalf("remote ##Work = (%q, %q), want (Work, work)", rName, rNorm)
	}
	_, hNorm, _, _ := queryTagRowForTest(t, st, remoteHashesID)
	if hNorm != remoteHashesID {
		t.Fatalf("remote ### norm = %q, want fallback ID %q", hNorm, remoteHashesID)
	}

	// 2) Pure local CreateTag("##Focus") -> CreateTag("Other") -> CreateTag("##Focus") / CreateTag("Focus")
	//    must stay idempotent with zero duplicates and zero slot hijacking.
	tFocus, err := st.CreateTag(ctx, TagInput{Name: "##Focus"})
	if err != nil {
		t.Fatalf("CreateTag(##Focus) failed: %v", err)
	}
	if tFocus.Name != "Focus" {
		t.Fatalf("CreateTag(##Focus).Name = %q, want Focus", tFocus.Name)
	}
	if _, err := st.CreateTag(ctx, TagInput{Name: "Other"}); err != nil {
		t.Fatalf("CreateTag(Other) failed: %v", err)
	}
	tFocusAgain, err := st.CreateTag(ctx, TagInput{Name: "##Focus"})
	if err != nil {
		t.Fatalf("second CreateTag(##Focus) failed: %v", err)
	}
	tFocusPlain, err := st.CreateTag(ctx, TagInput{Name: "Focus"})
	if err != nil {
		t.Fatalf("CreateTag(Focus) failed: %v", err)
	}
	if tFocusAgain.ID != tFocus.ID || tFocusPlain.ID != tFocus.ID {
		t.Fatalf("multi-hash CreateTag spawned duplicate: first=%q again=%q plain=%q", tFocus.ID, tFocusAgain.ID, tFocusPlain.ID)
	}

	// 3) UpdateTag renaming another tag to "#Work" or "##Work" must still fail with UNIQUE constraint error.
	tOther, err := st.CreateTag(ctx, TagInput{Name: "Personal"})
	if err != nil {
		t.Fatalf("CreateTag(Personal) failed: %v", err)
	}
	for _, attemptName := range []string{"#Work", "##Work", "# # Work"} {
		if _, err := st.UpdateTag(ctx, tOther.ID, TagInput{Name: attemptName}); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			t.Fatalf("UpdateTag(%q) err = %v, want UNIQUE constraint failed", attemptName, err)
		}
	}
}

func TestDisambiguatedTagHealingAcrossAllVacancyPaths(t *testing.T) {
	setupCollidedPair := func(t *testing.T) (*Store, domain.Tag, domain.Tag) {
		t.Helper()
		ctx := context.Background()
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })

		tagA, err := st.CreateTag(ctx, TagInput{Name: "Work"})
		if err != nil {
			t.Fatalf("CreateTag failed: %v", err)
		}
		tagB := domain.Tag{ID: "01950000-0000-7000-8000-00000000000b", Name: "Work", Color: "#0ea5e9"}
		ts := tagA.UpdatedAtMs + 500
		if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
			makeTagChange(t, tagB, 1, ts, "dev-b", false),
		}, 1, ts, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(tagB) failed: %v", err)
		}
		tagB.UpdatedAtMs = ts
		ackAllOutboxForTest(t, st)
		return st, tagA, tagB
	}

	assertHealedWithoutOutbox := func(t *testing.T, st *Store, tagB domain.Tag, forbiddenOutboxID string) {
		t.Helper()
		ctx := context.Background()
		_, normB, updB, delB := queryTagRowForTest(t, st, tagB.ID)
		if delB || normB != "work" {
			t.Fatalf("tagB = (norm=%q, deleted=%v), want (norm=%q, deleted=false)", normB, delB, "work")
		}
		if updB != tagB.UpdatedAtMs {
			t.Fatalf("healing mutated tagB updated_at_ms from %d to %d", tagB.UpdatedAtMs, updB)
		}
		outbox, err := st.ReadOutbox(ctx, 100)
		if err != nil {
			t.Fatalf("ReadOutbox failed: %v", err)
		}
		for _, rec := range outbox {
			if rec.EntityType == syncproto.EntityTag && rec.EntityID == forbiddenOutboxID {
				t.Fatalf("healing unexpectedly enqueued tag %q into sync_outbox", forbiddenOutboxID)
			}
		}
		reused, err := st.CreateTag(ctx, TagInput{Name: "Work"})
		if err != nil {
			t.Fatalf("CreateTag(Work) failed: %v", err)
		}
		if reused.ID != tagB.ID {
			t.Fatalf("CreateTag after heal returned %q, want healed tag %q", reused.ID, tagB.ID)
		}
	}

	t.Run("remote_tombstone_separate_batch", func(t *testing.T) {
		st, tagA, tagB := setupCollidedPair(t)
		ts := tagB.UpdatedAtMs + 1000
		if _, err := st.ApplyRemoteChanges(context.Background(), []syncproto.ChangeRecord{
			makeTagChange(t, tagA, 2, ts, "dev-remote", true),
		}, 2, ts, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(delete tagA) failed: %v", err)
		}
		assertHealedWithoutOutbox(t, st, tagB, tagB.ID)
	})

	t.Run("remote_tombstone_same_batch_tagB_before_tagA", func(t *testing.T) {
		ctx := context.Background()
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		defer st.Close()

		tagA, err := st.CreateTag(ctx, TagInput{Name: "Work"})
		if err != nil {
			t.Fatalf("CreateTag failed: %v", err)
		}
		ackAllOutboxForTest(t, st)
		ts := tagA.UpdatedAtMs + 1000
		tagB := domain.Tag{ID: "01950000-0000-7000-8000-00000000000b", Name: "Work", Color: "#0ea5e9"}
		tagB.UpdatedAtMs = ts
		if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
			makeTagChange(t, tagB, 2, ts, "dev-b", false),
			makeTagChange(t, tagA, 3, ts+1, "dev-a", true),
		}, 3, ts+1, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(same batch) failed: %v", err)
		}
		assertHealedWithoutOutbox(t, st, tagB, tagB.ID)
	})

	t.Run("remote_rename", func(t *testing.T) {
		st, tagA, tagB := setupCollidedPair(t)
		ts := tagB.UpdatedAtMs + 1000
		renamed := tagA
		renamed.Name = "Archive"
		if _, err := st.ApplyRemoteChanges(context.Background(), []syncproto.ChangeRecord{
			makeTagChange(t, renamed, 2, ts, "dev-remote", false),
		}, 2, ts, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(rename tagA) failed: %v", err)
		}
		assertHealedWithoutOutbox(t, st, tagB, tagB.ID)
	})

	t.Run("full_snapshot_prune", func(t *testing.T) {
		st, tagA, tagB := setupCollidedPair(t)
		ts := tagB.UpdatedAtMs + 1000
		// Snapshot contains only tagB (server GC'd tagA's tombstone).
		if _, err := st.ApplyRemoteChanges(context.Background(), []syncproto.ChangeRecord{
			makeTagChange(t, tagB, 5, tagB.UpdatedAtMs, "dev-b", false),
		}, 5, ts, true); err != nil {
			t.Fatalf("ApplyRemoteChanges(fullSnapshot) failed: %v", err)
		}
		_, _, _, delA := queryTagRowForTest(t, st, tagA.ID)
		if !delA {
			t.Fatal("expected tagA to be pruned by fullSnapshot")
		}
		assertHealedWithoutOutbox(t, st, tagB, tagB.ID)
	})

	t.Run("local_delete_tag", func(t *testing.T) {
		st, tagA, tagB := setupCollidedPair(t)
		if err := st.DeleteTag(context.Background(), tagA.ID); err != nil {
			t.Fatalf("DeleteTag failed: %v", err)
		}
		assertHealedWithoutOutbox(t, st, tagB, tagB.ID)
	})

	t.Run("local_update_tag_rename", func(t *testing.T) {
		st, tagA, tagB := setupCollidedPair(t)
		if _, err := st.UpdateTag(context.Background(), tagA.ID, TagInput{Name: "Archive"}); err != nil {
			t.Fatalf("UpdateTag(rename) failed: %v", err)
		}
		assertHealedWithoutOutbox(t, st, tagB, tagB.ID)
	})

	t.Run("three_way_deterministic_lowest_id", func(t *testing.T) {
		ctx := context.Background()
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		defer st.Close()

		tagA, err := st.CreateTag(ctx, TagInput{Name: "Work"})
		if err != nil {
			t.Fatalf("CreateTag failed: %v", err)
		}
		ts := tagA.UpdatedAtMs + 500
		// Deliver higher ID (tagC) BEFORE lower ID (tagB) to prove promotion uses ORDER BY id ASC.
		tagC := domain.Tag{ID: "01950000-0000-7000-8000-00000000000c", Name: "Work"}
		tagB := domain.Tag{ID: "01950000-0000-7000-8000-00000000000b", Name: "Work"}
		if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
			makeTagChange(t, tagC, 1, ts, "dev-c", false),
			makeTagChange(t, tagB, 2, ts+1, "dev-b", false),
		}, 2, ts+1, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(3-way) failed: %v", err)
		}
		tagB.UpdatedAtMs = ts + 1
		ackAllOutboxForTest(t, st)

		if err := st.DeleteTag(ctx, tagA.ID); err != nil {
			t.Fatalf("DeleteTag(tagA) failed: %v", err)
		}
		assertHealedWithoutOutbox(t, st, tagB, tagB.ID)
		_, normC, updC, _ := queryTagRowForTest(t, st, tagC.ID)
		if normC != "work#"+tagC.ID {
			t.Fatalf("tagC norm = %q, want %q", normC, "work#"+tagC.ID)
		}
		if updC != ts {
			t.Fatalf("tagC updated_at_ms changed from %d to %d", ts, updC)
		}
		outbox, err := st.ReadOutbox(ctx, 100)
		if err != nil {
			t.Fatalf("ReadOutbox failed: %v", err)
		}
		for _, rec := range outbox {
			if rec.EntityType == syncproto.EntityTag && rec.EntityID == tagC.ID {
				t.Fatalf("tagC unexpectedly enqueued in sync_outbox")
			}
		}
	})

	t.Run("smaller_id_disambiguated_coexists_with_larger_id_canonical_and_remote_reapply_stays_stable", func(t *testing.T) {
		ctx := context.Background()
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		defer st.Close()

		// Seed a larger-ID canonical tag first, then receive a smaller-ID remote colliding tag.
		ts := int64(1_700_000_010_000)
		tagHigh := domain.Tag{ID: "01950000-0000-7000-8000-0000000000ff", Name: "Work", Color: "#0ea5e9"}
		tagLow := domain.Tag{ID: "01950000-0000-7000-8000-000000000001", Name: "Work", Color: "#22c55e"}
		if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
			makeTagChange(t, tagHigh, 1, ts, "dev-high", false),
		}, 1, ts, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(tagHigh) failed: %v", err)
		}
		// Receiving smaller-ID tagLow must not trip UNIQUE during post-sync healing even though tagLow sorts before tagHigh.
		if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
			makeTagChange(t, tagLow, 2, ts+10, "dev-low", false),
		}, 2, ts+10, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(tagLow) failed: %v", err)
		}
		_, normLow, _, _ := queryTagRowForTest(t, st, tagLow.ID)
		if normLow != "work#"+tagLow.ID {
			t.Fatalf("tagLow norm = %q, want %q", normLow, "work#"+tagLow.ID)
		}

		// Re-applying a remote color update to tagLow while tagHigh still holds "work" must keep "work#<tagLow.ID>" stably.
		tagLow.Color = "#ef4444"
		if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
			makeTagChange(t, tagLow, 3, ts+20, "dev-low", false),
		}, 3, ts+20, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(tagLow reapply) failed: %v", err)
		}
		_, normLow, _, _ = queryTagRowForTest(t, st, tagLow.ID)
		if normLow != "work#"+tagLow.ID {
			t.Fatalf("tagLow norm drifted on remote reapply: got %q, want %q", normLow, "work#"+tagLow.ID)
		}
	})
}

func TestDisambiguatedTagUpdateRecolorAndDuplicateRename(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	tagA, err := st.CreateTag(ctx, TagInput{Name: "Work"})
	if err != nil {
		t.Fatalf("CreateTag(Work) failed: %v", err)
	}
	tagOther, err := st.CreateTag(ctx, TagInput{Name: "Personal"})
	if err != nil {
		t.Fatalf("CreateTag(Personal) failed: %v", err)
	}
	tagB := domain.Tag{ID: "01950000-0000-7000-8000-00000000000b", Name: "Work", Color: "#0ea5e9"}
	ts := tagOther.UpdatedAtMs + 500
	if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
		makeTagChange(t, tagB, 1, ts, "dev-b", false),
	}, 1, ts, false); err != nil {
		t.Fatalf("ApplyRemoteChanges(tagB) failed: %v", err)
	}

	// Recoloring / case-editing an already-disambiguated tag with the same canonical name must succeed.
	updatedB, err := st.UpdateTag(ctx, tagB.ID, TagInput{Name: "WORK", Color: "#ef4444"})
	if err != nil {
		t.Fatalf("UpdateTag recolor on disambiguated tag failed: %v", err)
	}
	if updatedB.Name != "WORK" || updatedB.Color != "#ef4444" {
		t.Fatalf("updatedB = %+v, want Name=WORK Color=#ef4444", updatedB)
	}
	_, normB, _, _ := queryTagRowForTest(t, st, tagB.ID)
	if normB != "work#"+tagB.ID {
		t.Fatalf("disambiguated norm changed unexpectedly: got %q, want %q", normB, "work#"+tagB.ID)
	}

	// Renaming an unrelated tag to an existing tag's name must still fail with UNIQUE constraint error.
	if _, err := st.UpdateTag(ctx, tagOther.ID, TagInput{Name: "Work"}); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("UpdateTag duplicate rename err = %v, want UNIQUE constraint failed", err)
	}

	// Pre-existing orphaned disambiguated row (simulating pre-fix DB) must block duplicate rename too.
	orphanID := "01950000-0000-7000-8000-000000000099"
	if _, err := st.db.Execute(ctx,
		`INSERT INTO tags (id, name, normalized_name, color, updated_at_ms, updated_by_device, deleted_at_ms, server_seq)
		VALUES (?, 'Archive', ?, '#0ea5e9', ?, 'dev-old', NULL, 0)`,
		orphanID, "archive#"+orphanID, ts,
	); err != nil {
		t.Fatalf("seed orphaned tag failed: %v", err)
	}
	if _, err := st.UpdateTag(ctx, tagOther.ID, TagInput{Name: "Archive"}); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("UpdateTag into orphaned tag name err = %v, want UNIQUE constraint failed", err)
	}
	// Ensure tagA was not disturbed.
	_, normA, _, _ := queryTagRowForTest(t, st, tagA.ID)
	if normA != "work" {
		t.Fatalf("tagA norm = %q, want %q", normA, "work")
	}

	// Recoloring an orphaned disambiguated tag whose canonical slot is free reclaims the canonical slot.
	recoloredOrphan, err := st.UpdateTag(ctx, orphanID, TagInput{Name: "Archive", Color: "#a855f7"})
	if err != nil {
		t.Fatalf("UpdateTag recolor on orphaned tag failed: %v", err)
	}
	if recoloredOrphan.Color != "#a855f7" {
		t.Fatalf("recoloredOrphan.Color = %q, want #a855f7", recoloredOrphan.Color)
	}
	_, normOrphan, _, _ := queryTagRowForTest(t, st, orphanID)
	if normOrphan != "archive" {
		t.Fatalf("recolored orphan norm = %q, want %q", normOrphan, "archive")
	}
}

func TestPreExistingOrphanedTagSelfHealsOnCreateAndImport(t *testing.T) {
	ctx := context.Background()
	orphanTs := int64(1_700_000_000_000)

	seedOrphanTag := func(t *testing.T, id, name, norm string) *Store {
		t.Helper()
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		if _, err := st.db.Execute(ctx,
			`INSERT INTO tags (id, name, normalized_name, color, updated_at_ms, updated_by_device, deleted_at_ms, server_seq)
			VALUES (?, ?, ?, '#0ea5e9', ?, 'dev-old', NULL, 0)`,
			id, name, norm, orphanTs,
		); err != nil {
			t.Fatalf("seed orphan %s failed: %v", id, err)
		}
		_, curNorm, _, _ := queryTagRowForTest(t, st, id)
		if curNorm != norm {
			t.Fatalf("seeded norm = %q, want %q", curNorm, norm)
		}
		return st
	}

	assertOrphanHealedZeroOutbox := func(t *testing.T, st *Store, id, wantNorm string) {
		t.Helper()
		_, norm, upd, del := queryTagRowForTest(t, st, id)
		if del || norm != wantNorm || upd != orphanTs {
			t.Fatalf("healed orphan %q = (norm=%q, updated=%d, deleted=%v), want (%q, %d, false)", id, norm, upd, del, wantNorm, orphanTs)
		}
		outbox, err := st.ReadOutbox(ctx, 100)
		if err != nil {
			t.Fatalf("ReadOutbox failed: %v", err)
		}
		for _, rec := range outbox {
			if rec.EntityType == syncproto.EntityTag && rec.EntityID == id {
				t.Fatalf("healed orphan tag %q unexpectedly enqueued into sync_outbox", id)
			}
		}
	}

	t.Run("create_tag_heals_preexisting_orphan", func(t *testing.T) {
		orphanID := "01950000-0000-7000-8000-0000000000aa"
		st := seedOrphanTag(t, orphanID, "Work", "work#"+orphanID)
		got, err := st.CreateTag(ctx, TagInput{Name: "Work"})
		if err != nil {
			t.Fatalf("CreateTag failed: %v", err)
		}
		if got.ID != orphanID {
			t.Fatalf("CreateTag spawned duplicate %q instead of healing %q", got.ID, orphanID)
		}
		assertOrphanHealedZeroOutbox(t, st, orphanID, "work")
	})

	t.Run("legacy_unnormalized_row_heals_on_create", func(t *testing.T) {
		legacyID := "01950000-0000-7000-8000-0000000000a9"
		st := seedOrphanTag(t, legacyID, "  #Deep   Work ", "#deep   work")
		got, err := st.CreateTag(ctx, TagInput{Name: "Deep Work"})
		if err != nil {
			t.Fatalf("CreateTag(Deep Work) failed: %v", err)
		}
		if got.ID != legacyID {
			t.Fatalf("CreateTag spawned duplicate %q instead of healing legacy row %q", got.ID, legacyID)
		}
		assertOrphanHealedZeroOutbox(t, st, legacyID, "deep work")
	})

	t.Run("quickadd_task_heals_preexisting_orphan", func(t *testing.T) {
		orphanQA := "01950000-0000-7000-8000-0000000000ab"
		st := seedOrphanTag(t, orphanQA, "Focus", "focus#"+orphanQA)
		qaTask, err := st.QuickAddTask(ctx, QuickAddInput{RawText: "Write doc #Focus", NowMs: orphanTs + 1000, Timezone: "UTC"})
		if err != nil {
			t.Fatalf("QuickAddTask failed: %v", err)
		}
		qaDetail, err := st.GetTaskDetail(ctx, qaTask.ID)
		if err != nil || len(qaDetail.TagIDs) != 1 || qaDetail.TagIDs[0] != orphanQA {
			t.Fatalf("QuickAddTask TagIDs = %v (err=%v), want [%s]", qaDetail.TagIDs, err, orphanQA)
		}
		assertOrphanHealedZeroOutbox(t, st, orphanQA, "focus")
	})

	t.Run("apply_action_batch_heals_preexisting_orphan", func(t *testing.T) {
		orphanAI := "01950000-0000-7000-8000-0000000000ac"
		st := seedOrphanTag(t, orphanAI, "Sprint", "sprint#"+orphanAI)
		batchRes, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "ai",
			Summary: "Create sprint task",
			Ops: []ActionOp{{
				Op:       OpCreateTask,
				Title:    strPtr("Sprint kickoff"),
				TagNames: []string{"Sprint"},
			}},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch failed: %v", err)
		}
		if len(batchRes.Effects) != 1 || batchRes.Effects[0].TargetID == "" {
			t.Fatalf("batchRes.Effects = %+v, want 1 created task effect", batchRes.Effects)
		}
		aiDetail, err := st.GetTaskDetail(ctx, batchRes.Effects[0].TargetID)
		if err != nil || len(aiDetail.TagIDs) != 1 || aiDetail.TagIDs[0] != orphanAI {
			t.Fatalf("ApplyActionBatch TagIDs = %v (err=%v), want [%s]", aiDetail.TagIDs, err, orphanAI)
		}
		assertOrphanHealedZeroOutbox(t, st, orphanAI, "sprint")
	})

	t.Run("import_snapshot_skip_heals_preexisting_orphan", func(t *testing.T) {
		orphanImp := "01950000-0000-7000-8000-0000000000ad"
		st := seedOrphanTag(t, orphanImp, "Ops", "ops#"+orphanImp)
		impTagID := "01950000-0000-7000-8000-0000000000ae"
		impTaskID := "01950000-0000-7000-8000-0000000000af"
		impSnap := DataSnapshot{
			Version:      ExportSnapshotVersion,
			ExportedAtMs: orphanTs + 2000,
			Tags:         []domain.Tag{{ID: impTagID, Name: "Ops", Color: "#0ea5e9"}},
			Tasks:        []domain.Task{{ID: impTaskID, Title: "Ops audit", Status: domain.StatusTodo, CreatedAtMs: orphanTs}},
			TaskTags:     []TaskTagPayload{{TaskID: impTaskID, TagID: impTagID}},
		}
		impRes, err := st.ImportSnapshot(ctx, mustMarshalRawJSON(t, impSnap), ImportConflictSkip)
		if err != nil {
			t.Fatalf("ImportSnapshot(skip) failed: %v", err)
		}
		if impRes.TagsImported != 0 || impRes.TagsSkipped != 1 {
			t.Fatalf("ImportSnapshot(skip) tags = (imported=%d, skipped=%d), want (0, 1)", impRes.TagsImported, impRes.TagsSkipped)
		}
		impDetail, err := st.GetTaskDetail(ctx, impTaskID)
		if err != nil || len(impDetail.TagIDs) != 1 || impDetail.TagIDs[0] != orphanImp {
			t.Fatalf("ImportSnapshot(skip) TagIDs = %v (err=%v), want [%s]", impDetail.TagIDs, err, orphanImp)
		}
		assertOrphanHealedZeroOutbox(t, st, orphanImp, "ops")
	})

	t.Run("import_overwrite_heals_survivor_mid_batch_for_subsequent_dedup", func(t *testing.T) {
		dst, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open dst failed: %v", err)
		}
		defer dst.Close()

		tagA, err := dst.CreateTag(ctx, TagInput{Name: "Work"})
		if err != nil {
			t.Fatalf("CreateTag(tagA) failed: %v", err)
		}
		tagB := domain.Tag{ID: "01950000-0000-7000-8000-00000000000b", Name: "Work", Color: "#0ea5e9"}
		ts := tagA.UpdatedAtMs + 500
		if _, err := dst.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{
			makeTagChange(t, tagB, 1, ts, "dev-b", false),
		}, 1, ts, false); err != nil {
			t.Fatalf("ApplyRemoteChanges(tagB) failed: %v", err)
		}
		ackAllOutboxForTest(t, dst)

		// Backup overwrites tagA to "Personal" and also imports a new tagC named "Work" linked to a task.
		// After tagA is renamed to "Personal", tagB must immediately heal to "work" so tagC remaps to tagB.
		tagCID := "01950000-0000-7000-8000-00000000000c"
		taskID := "01950000-0000-7000-8000-0000000000dd"
		snap := DataSnapshot{
			Version:      ExportSnapshotVersion,
			ExportedAtMs: ts,
			AppVersion:   "0.1.0",
			Tags: []domain.Tag{
				{ID: tagA.ID, Name: "Personal", Color: "#22c55e"},
				{ID: tagCID, Name: "Work", Color: "#f97316"},
			},
			Tasks: []domain.Task{
				{ID: taskID, Title: "Imported work task", Status: domain.StatusTodo, CreatedAtMs: ts},
			},
			TaskTags: []TaskTagPayload{
				{TaskID: taskID, TagID: tagCID},
			},
		}
		raw := mustMarshalRawJSON(t, snap)
		res, err := dst.ImportSnapshot(ctx, raw, ImportConflictOverwrite)
		if err != nil {
			t.Fatalf("ImportSnapshot(overwrite) failed: %v", err)
		}
		if res.TagsImported != 1 || res.TagsSkipped != 1 {
			t.Fatalf("ImportResult tags = (imported=%d, skipped=%d), want (1, 1)", res.TagsImported, res.TagsSkipped)
		}
		_, normB, updB, delB := queryTagRowForTest(t, dst, tagB.ID)
		if delB || normB != "work" || updB != ts {
			t.Fatalf("tagB after import overwrite = (norm=%q, updated=%d, deleted=%v), want (work, %d, false)", normB, updB, delB, ts)
		}
		outbox, err := dst.ReadOutbox(ctx, 100)
		if err != nil {
			t.Fatalf("ReadOutbox failed: %v", err)
		}
		for _, rec := range outbox {
			if rec.EntityType == syncproto.EntityTag && rec.EntityID == tagB.ID {
				t.Fatalf("mid-batch healed tagB unexpectedly enqueued in sync_outbox")
			}
		}
		detail, err := dst.GetTaskDetail(ctx, taskID)
		if err != nil {
			t.Fatalf("GetTaskDetail failed: %v", err)
		}
		if len(detail.TagIDs) != 1 || detail.TagIDs[0] != tagB.ID {
			t.Fatalf("imported task TagIDs = %v, want remapped healed survivor [%s]", detail.TagIDs, tagB.ID)
		}
	})
}
