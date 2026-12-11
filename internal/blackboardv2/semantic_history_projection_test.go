package blackboardv2_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/store"
)

func TestSemanticDetailAndHistoryAreDistinctClosedCursorBoundDTOs(t *testing.T) {
	fixture := newProjectionFixture(t, project.KindPentest)
	ctx := context.Background()
	_, err := fixture.service.Apply(ctx, fixture.projectID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "seed-detail-history",
		Changes: []blackboardv2.Change{{Op: "create", Key: "fact:history", Type: "fact", Record: blackboardv2.FactRecord{Category: "detail", Summary: "Version one", Body: "Full detail body", Confidence: "tentative", ScopeStatus: "in_scope"}}},
	})
	if err != nil {
		t.Fatalf("seed detail/history: %v", err)
	}
	for version, summary := range []string{"Version two", "Version three", "Version four"} {
		_, err = fixture.service.Apply(ctx, fixture.projectID, blackboardv2.ChangeBatch{
			Schema: "semantic-change-batch/v2", IdempotencyKey: "update-detail-history-" + summary,
			Changes: []blackboardv2.Change{{Op: "update", Key: "fact:history", Version: version + 1, Type: "fact", Record: blackboardv2.FactPatch{Summary: strPtr(summary)}}},
		})
		if err != nil {
			t.Fatalf("update detail/history to %q: %v", summary, err)
		}
	}

	detail, err := fixture.service.ReadCurrent(ctx, fixture.projectID, "fact:history")
	if err != nil {
		t.Fatalf("read current detail: %v", err)
	}
	detailBytes, err := json.Marshal(detail)
	if err != nil {
		t.Fatalf("marshal current detail: %v", err)
	}
	if !bytes.Contains(detailBytes, []byte(`"schema":"blackboard-record/v2"`)) || !bytes.Contains(detailBytes, []byte(`"body":"Full detail body"`)) || bytes.Contains(detailBytes, []byte("items")) {
		t.Fatalf("current detail DTO is not closed and distinct: %s", detailBytes)
	}

	first, err := fixture.service.ReadHistory(ctx, fixture.projectID, "fact:history", blackboardv2.HistoryOptions{Limit: 1})
	if err != nil {
		t.Fatalf("read first history page: %v", err)
	}
	firstBytes, _ := json.Marshal(first)
	if !bytes.Contains(firstBytes, []byte(`"schema":"semantic-history/v2"`)) || bytes.Contains(firstBytes, []byte(`"relationships"`)) || first.NextCursor == "" {
		t.Fatalf("Semantic History DTO is not closed and distinct: %s", firstBytes)
	}

	_, err = fixture.service.ReadHistory(ctx, fixture.projectID, "fact:other", blackboardv2.HistoryOptions{Cursor: first.NextCursor, Limit: 1})
	assertSemanticPath(t, err, "semantic_validation", "cursor")
	_, err = fixture.service.ReadHistory(ctx, fixture.projectID, "fact:history", blackboardv2.HistoryOptions{Cursor: first.NextCursor, Limit: 2})
	assertSemanticPath(t, err, "semantic_validation", "cursor")
	_, err = fixture.service.ReadHistory(ctx, fixture.projectID, "fact:history", blackboardv2.HistoryOptions{Limit: 101})
	assertSemanticPath(t, err, "semantic_validation", "limit")

	second, err := fixture.service.ReadHistory(ctx, fixture.projectID, "fact:history", blackboardv2.HistoryOptions{Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("cursor-carried page size rejected: %v", err)
	}
	if len(second.Items) != 1 || second.Items[0].Version != 2 || second.NextCursor == "" {
		t.Fatalf("second stable history page = %#v", second)
	}

	if err := fixture.db.Close(); err != nil {
		t.Fatalf("close history store: %v", err)
	}
	reopened, err := store.Open(fixture.dbPath)
	if err != nil {
		t.Fatalf("reopen history store: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	reopenedPage, err := blackboardv2.NewService(reopened).ReadHistory(ctx, fixture.projectID, "fact:history", blackboardv2.HistoryOptions{Cursor: second.NextCursor})
	if err != nil {
		t.Fatalf("continue history cursor after reopen: %v", err)
	}
	if len(reopenedPage.Items) != 1 || reopenedPage.Items[0].Version != 3 || reopenedPage.NextCursor != "" {
		t.Fatalf("reopened stable history page = %#v", reopenedPage)
	}
}

func TestSemanticHistoryCursorsAreProjectBoundTamperEvidentAndStableAcrossReopen(t *testing.T) {
	ctx := context.Background()
	projectA := newProjectionFixture(t, project.KindPentest)
	secondProject, err := project.NewService(projectA.db).Create("Cursor isolation peer", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create cursor isolation Project: %v", err)
	}
	projectB := projectionFixture{db: projectA.db, service: projectA.service, projectID: secondProject.ID}
	seedCursorHistory := func(t *testing.T, fixture projectionFixture) {
		t.Helper()
		if _, err := fixture.service.Apply(ctx, fixture.projectID, blackboardv2.ChangeBatch{
			Schema: "semantic-change-batch/v2", IdempotencyKey: "seed-cursor-history",
			Changes: []blackboardv2.Change{{Op: "create", Key: "fact:cursor", Type: "fact", Record: blackboardv2.FactRecord{Category: "cursor", Summary: "Cursor version one", Confidence: "tentative", ScopeStatus: "unknown"}}},
		}); err != nil {
			t.Fatalf("seed cursor Fact: %v", err)
		}
		for version := 1; version <= 3; version++ {
			summary := fmt.Sprintf("Cursor version %d", version+1)
			if _, err := fixture.service.Apply(ctx, fixture.projectID, blackboardv2.ChangeBatch{
				Schema: "semantic-change-batch/v2", IdempotencyKey: fmt.Sprintf("update-cursor-%d", version),
				Changes: []blackboardv2.Change{{Op: "update", Key: "fact:cursor", Version: version, Type: "fact", Record: blackboardv2.FactPatch{Summary: strPtr(summary)}}},
			}); err != nil {
				t.Fatalf("update cursor Fact: %v", err)
			}
		}
	}
	seedCursorHistory(t, projectA)
	seedCursorHistory(t, projectB)

	first, err := projectA.service.ReadHistory(ctx, projectA.projectID, "fact:cursor", blackboardv2.HistoryOptions{Limit: 1})
	if err != nil {
		t.Fatalf("read Project A first page: %v", err)
	}
	if len(first.Items) != 1 || first.Items[0].Version != 1 || first.NextCursor == "" {
		t.Fatalf("Project A first page = %#v", first)
	}
	assertOpaqueCursorPayload(t, first.NextCursor, projectA.projectID)

	_, err = projectB.service.ReadHistory(ctx, projectB.projectID, "fact:cursor", blackboardv2.HistoryOptions{Cursor: first.NextCursor})
	assertSemanticPath(t, err, "semantic_validation", "cursor")

	for _, tampered := range tamperedHistoryCursors(t, first.NextCursor) {
		_, err := projectA.service.ReadHistory(ctx, projectA.projectID, "fact:cursor", blackboardv2.HistoryOptions{Cursor: tampered})
		assertSemanticPath(t, err, "semantic_validation", "cursor")
	}

	if err := projectA.db.Close(); err != nil {
		t.Fatalf("close Project A store: %v", err)
	}
	reopened, err := store.Open(projectA.dbPath)
	if err != nil {
		t.Fatalf("reopen Project A store: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	reopenedService := blackboardv2.NewService(reopened)
	reissued, err := reopenedService.ReadHistory(ctx, projectA.projectID, "fact:cursor", blackboardv2.HistoryOptions{Limit: 1})
	if err != nil {
		t.Fatalf("reissue first page after reopen: %v", err)
	}
	if reissued.NextCursor != first.NextCursor {
		t.Fatalf("cursor bytes changed across reopen:\nfirst=%s\nreissued=%s", first.NextCursor, reissued.NextCursor)
	}
	second, err := reopenedService.ReadHistory(ctx, projectA.projectID, "fact:cursor", blackboardv2.HistoryOptions{Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("continue cursor after reopen: %v", err)
	}
	third, err := reopenedService.ReadHistory(ctx, projectA.projectID, "fact:cursor", blackboardv2.HistoryOptions{Cursor: second.NextCursor})
	if err != nil {
		t.Fatalf("continue second cursor after reopen: %v", err)
	}
	if len(second.Items) != 1 || second.Items[0].Version != 2 || len(third.Items) != 1 || third.Items[0].Version != 3 || third.NextCursor != "" {
		t.Fatalf("stable pagination duplicated or skipped history: second=%#v third=%#v", second, third)
	}
}
