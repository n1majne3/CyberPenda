package finding_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"pentest/internal/finding"
)

func TestAppendEvidenceKeepsConcurrentAppends(t *testing.T) {
	service, _, _, found, _ := newFindingService(t)
	created, err := service.Create(context.Background(), found.ID, finding.Input{
		Title: "Concurrent evidence", Status: finding.StatusDraft, Severity: finding.SeverityInfo,
	}, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	errs := make(chan error, 2)
	for _, id := range []string{"evidence-one", "evidence-two"} {
		wait.Add(1)
		go func(id string) {
			defer wait.Done()
			_, err := service.AppendEvidence(context.Background(), found.ID, created.ID, finding.EvidenceInput{
				ID: id, ArtifactType: "http_traffic_exchange", Summary: id, SHA256: strings.Repeat("a", 64), Snapshot: id,
			}, finding.Origin{Kind: finding.OriginOperator})
			errs <- err
		}(id)
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	updated, err := service.Get(context.Background(), found.ID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Evidence) != 2 {
		t.Fatalf("evidence lost: %#v", updated.Evidence)
	}
}

func TestAppendEvidenceExactDuplicateDoesNotRewriteFinding(t *testing.T) {
	service, _, _, found, _ := newFindingService(t)
	created, err := service.Create(context.Background(), found.ID, finding.Input{
		Title: "Idempotent evidence", Status: finding.StatusDraft, Severity: finding.SeverityInfo,
	}, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatal(err)
	}
	input := finding.EvidenceInput{
		ID: "evidence-one", ArtifactType: "http_traffic_exchange", Summary: "proof", SHA256: strings.Repeat("a", 64), Snapshot: "proof",
	}
	first, err := service.AppendEvidence(context.Background(), found.ID, created.ID, input, finding.Origin{Kind: finding.OriginOperator, ActorID: "first-operator"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.AppendEvidence(context.Background(), found.ID, created.ID, input, finding.Origin{Kind: finding.OriginOperator, ActorID: "second-operator"})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Evidence) != 1 || !second.UpdatedAt.Equal(first.UpdatedAt) || second.UpdatedByActorID != "first-operator" {
		t.Fatalf("duplicate append rewrote Finding: first=%s second=%s actor=%q evidence=%#v", first.UpdatedAt, second.UpdatedAt, second.UpdatedByActorID, second.Evidence)
	}
}

func TestAppendEvidenceHookFailureRollsBackEvidence(t *testing.T) {
	service, _, _, found, _ := newFindingService(t)
	created, err := service.Create(context.Background(), found.ID, finding.Input{
		Title: "Hooked evidence", Status: finding.StatusDraft, Severity: finding.SeverityInfo,
	}, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatal(err)
	}
	input := finding.EvidenceInput{
		ID: "evidence-one", ArtifactType: "browser_screenshot", Summary: "proof", SHA256: strings.Repeat("a", 64), Snapshot: "proof",
	}
	_, err = service.AppendEvidenceWithHook(context.Background(), found.ID, created.ID, input, finding.Origin{Kind: finding.OriginOperator}, func(context.Context, finding.EvidenceInput) error {
		return context.Canceled
	})
	if err == nil {
		t.Fatal("hook failure accepted evidence")
	}
	updated, getErr := service.Get(context.Background(), found.ID, created.ID)
	if getErr != nil {
		t.Fatal(getErr)
	}
	if len(updated.Evidence) != 0 {
		t.Fatalf("hook failure committed evidence: %#v", updated.Evidence)
	}
}
