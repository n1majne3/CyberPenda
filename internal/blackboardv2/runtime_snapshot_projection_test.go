package blackboardv2_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/store"
)

func TestRuntimeSnapshotProjectionMatchesCompleteGoldenBytesAcrossRepeatAndReopen(t *testing.T) {
	for _, test := range []struct {
		name        string
		kind        string
		golden      string
		seed        func(*testing.T, projectionFixture)
		wantRecords int
	}{
		{name: "Pentest", kind: project.KindPentest, golden: "runtime_snapshot.pentest_complete", seed: seedPentestProjection, wantRecords: 9},
		{name: "CTF", kind: project.KindCTFChallenge, golden: "runtime_snapshot.ctf_complete", seed: seedCTFProjection, wantRecords: 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newProjectionFixture(t, test.kind)
			test.seed(t, fixture)
			harness := mustHarness(t)
			want, err := harness.Fixture(test.golden)
			if err != nil {
				t.Fatalf("load %s golden: %v", test.name, err)
			}

			for repeat := 0; repeat < 8; repeat++ {
				projection, err := fixture.service.ProjectRuntimeSnapshot(context.Background(), fixture.projectID)
				if err != nil {
					t.Fatalf("project %s repeat %d: %v", test.name, repeat, err)
				}
				assertCompleteProjection(t, projection, want, test.wantRecords)
				if err := harness.Validate("runtimeSnapshot", projection.Bytes); err != nil {
					t.Fatalf("%s projection violates runtimeSnapshot: %v", test.name, err)
				}
			}

			if err := fixture.db.Close(); err != nil {
				t.Fatalf("close %s store: %v", test.name, err)
			}
			reopened, err := store.Open(fixture.dbPath)
			if err != nil {
				t.Fatalf("reopen %s store: %v", test.name, err)
			}
			t.Cleanup(func() { _ = reopened.Close() })
			reopenedService := blackboardv2.NewService(reopened)
			projection, err := reopenedService.ProjectRuntimeSnapshot(context.Background(), fixture.projectID)
			if err != nil {
				t.Fatalf("project reopened %s snapshot: %v", test.name, err)
			}
			assertCompleteProjection(t, projection, want, test.wantRecords)
		})
	}
}

func TestAttentionBudgetUsesExactSnapshotByteBoundariesAndNeverBlocksLaunch(t *testing.T) {
	const bytesPerToken = 4
	for _, test := range []struct {
		name      string
		byteCount int
		want      blackboardv2.AttentionBudgetState
	}{
		{name: "16K minus one", byteCount: 16_000*bytesPerToken - 1, want: blackboardv2.AttentionWithinTarget},
		{name: "16K", byteCount: 16_000 * bytesPerToken, want: blackboardv2.AttentionWithinTarget},
		{name: "16K plus one", byteCount: 16_000*bytesPerToken + 1, want: blackboardv2.AttentionAboveTarget},
		{name: "32K minus one", byteCount: 32_000*bytesPerToken - 1, want: blackboardv2.AttentionWarning},
		{name: "32K", byteCount: 32_000 * bytesPerToken, want: blackboardv2.AttentionWarning},
		{name: "32K plus one", byteCount: 32_000*bytesPerToken + 1, want: blackboardv2.AttentionWarning},
		{name: "64K minus one", byteCount: 64_000*bytesPerToken - 1, want: blackboardv2.AttentionRequired},
		{name: "64K", byteCount: 64_000 * bytesPerToken, want: blackboardv2.AttentionRequired},
		{name: "64K plus one", byteCount: 64_000*bytesPerToken + 1, want: blackboardv2.AttentionRequired},
	} {
		t.Run(test.name, func(t *testing.T) {
			measurement := blackboardv2.MeasureRuntimeSnapshot(bytes.Repeat([]byte{'x'}, test.byteCount))
			if measurement.Bytes != test.byteCount || measurement.EstimatedTokens != (test.byteCount+3)/4 || measurement.State != test.want {
				t.Fatalf("measurement = %#v, want bytes=%d state=%s", measurement, test.byteCount, test.want)
			}
			if !measurement.Complete || !measurement.Launchable {
				t.Fatalf("attention state %s made a complete Snapshot unlaunchable: %#v", test.want, measurement)
			}
		})
	}
}

func TestRuntimeSnapshotProjectionIsIndependentOfSemanticInsertionOrder(t *testing.T) {
	ctx := context.Background()
	forward := newProjectionFixture(t, project.KindPentest)
	reverse := newProjectionFixture(t, project.KindPentest)
	records := []blackboardv2.Change{
		{Op: "create", Key: "entity:order-a", Type: "entity", Record: blackboardv2.EntityRecord{Status: "active", Kind: "service", Name: "Order A", ScopeStatus: "in_scope"}},
		{Op: "create", Key: "entity:order-b", Type: "entity", Record: blackboardv2.EntityRecord{Status: "active", Kind: "endpoint", Name: "Order B", ScopeStatus: "unknown"}},
		{Op: "create", Key: "objective:order", Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: "Verify canonical insertion ordering"}},
		{Op: "create", Key: "fact:order-a", Type: "fact", Record: blackboardv2.FactRecord{Category: "ordering", Summary: "First lexical Fact", Confidence: "tentative", ScopeStatus: "in_scope"}},
		{Op: "create", Key: "fact:order-b", Type: "fact", Record: blackboardv2.FactRecord{Category: "ordering", Summary: "Second lexical Fact", Confidence: "tentative", ScopeStatus: "unknown"}},
	}
	relations := []blackboardv2.Change{
		{Op: "relate", From: "fact:order-b", Relation: "about", To: "entity:order-b"},
		{Op: "relate", From: "fact:order-a", Relation: "supports", To: "fact:order-b", Reason: "The first observation explains the second"},
		{Op: "relate", From: "fact:order-a", Relation: "satisfies", To: "objective:order"},
		{Op: "relate", From: "entity:order-b", Relation: "part_of", To: "entity:order-a"},
	}
	applyOrdered := func(t *testing.T, fixture projectionFixture, reverseOrder bool) []byte {
		t.Helper()
		changes := append([]blackboardv2.Change(nil), records...)
		orderedRelations := append([]blackboardv2.Change(nil), relations...)
		if reverseOrder {
			reverseChanges(changes)
			reverseChanges(orderedRelations)
		}
		changes = append(changes, orderedRelations...)
		if _, err := fixture.service.Apply(ctx, fixture.projectID, blackboardv2.ChangeBatch{Schema: "semantic-change-batch/v2", IdempotencyKey: "seed-order", Changes: changes}); err != nil {
			t.Fatalf("seed insertion order: %v", err)
		}
		projection, err := fixture.service.ProjectRuntimeSnapshot(ctx, fixture.projectID)
		if err != nil {
			t.Fatalf("project insertion order: %v", err)
		}
		return projection.Bytes
	}
	forwardBytes := applyOrdered(t, forward, false)
	reverseBytes := applyOrdered(t, reverse, true)
	if !bytes.Equal(forwardBytes, reverseBytes) {
		t.Fatalf("insertion order changed canonical bytes:\nforward=%s\nreverse=%s", forwardBytes, reverseBytes)
	}
}

func TestRealRuntimeSnapshotsRemainCompleteAndLaunchableInEveryAttentionState(t *testing.T) {
	for _, test := range []struct {
		name      string
		factCount int
		want      blackboardv2.AttentionBudgetState
	}{
		{name: "within target", factCount: 1, want: blackboardv2.AttentionWithinTarget},
		{name: "above target", factCount: 60, want: blackboardv2.AttentionAboveTarget},
		{name: "warning", factCount: 120, want: blackboardv2.AttentionWarning},
		{name: "required", factCount: 230, want: blackboardv2.AttentionRequired},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newProjectionFixture(t, project.KindPentest)
			changes := make([]blackboardv2.Change, 0, test.factCount)
			for index := 0; index < test.factCount; index++ {
				prefix := fmt.Sprintf("Fact %03d ", index)
				changes = append(changes, blackboardv2.Change{
					Op: "create", Key: fmt.Sprintf("fact:budget:%03d", index), Type: "fact",
					Record: blackboardv2.FactRecord{Category: "budget", Summary: prefix + strings.Repeat("x", 1024-len(prefix)), Confidence: "tentative", ScopeStatus: "unknown"},
				})
			}
			if _, err := fixture.service.Apply(context.Background(), fixture.projectID, blackboardv2.ChangeBatch{Schema: "semantic-change-batch/v2", IdempotencyKey: "seed-budget", Changes: changes}); err != nil {
				t.Fatalf("seed %s Snapshot: %v", test.name, err)
			}
			projection, err := fixture.service.ProjectRuntimeSnapshot(context.Background(), fixture.projectID)
			if err != nil {
				t.Fatalf("project %s Snapshot: %v", test.name, err)
			}
			if projection.AttentionState != test.want || !projection.Complete || !projection.Launchable {
				t.Fatalf("%s projection state = %s complete=%t launchable=%t", test.name, projection.AttentionState, projection.Complete, projection.Launchable)
			}
			if len(projection.Snapshot.Knowledge.Facts) != test.factCount || projection.Snapshot.Revision != test.factCount {
				t.Fatalf("%s projection filtered records: facts=%d revision=%d, want %d", test.name, len(projection.Snapshot.Knowledge.Facts), projection.Snapshot.Revision, test.factCount)
			}
		})
	}
}
