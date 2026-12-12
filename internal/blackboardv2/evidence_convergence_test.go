package blackboardv2_test

import (
	"context"
	"os"
	"reflect"
	"testing"

	"pentest/internal/blackboardv2"
)

func TestRetainEvidenceConvergesAcrossPublicationSemanticAndLostResponseFailures(t *testing.T) {
	for _, point := range []blackboardv2.EvidenceFailurePoint{
		blackboardv2.EvidenceFailureBeforeFilePublish,
		blackboardv2.EvidenceFailureAfterFilePublish,
		blackboardv2.EvidenceFailureAfterGraphCommit,
		blackboardv2.EvidenceFailureAfterResultStore,
	} {
		t.Run(string(point), func(t *testing.T) {
			fixture := newEvidenceV2Fixture(t, "Evidence Failure "+string(point))
			injector := &failEvidenceV2Once{point: point}
			fixture.service = blackboardv2.NewServiceWithEvidence(fixture.db, blackboardv2.EvidenceConfig{
				RuntimeRoot: fixture.runtimeRoot, ArtifactRoot: fixture.runtimeRoot, Failures: injector,
			})
			fixture.writeSource(t, "failure.txt", "one durable payload\n")
			request := blackboardv2.RetainEvidenceRequest{
				IdempotencyKey: "failure-" + string(point), Key: "evidence:failure-" + string(point),
				SourcePath: "failure.txt", ArtifactType: "text", Summary: "Evidence retained across an uncertain boundary",
			}
			if _, err := fixture.retain(context.Background(), fixture.service, request); err == nil {
				t.Fatal("injected Evidence failure unexpectedly succeeded")
			}
			if point == blackboardv2.EvidenceFailureBeforeFilePublish {
				assertNoRetainedEvidenceFiles(t, fixture.runtimeRoot)
			}
			first, err := fixture.retain(context.Background(), fixture.service, request)
			if err != nil {
				t.Fatalf("retry Retain Evidence: %v", err)
			}
			replay, err := fixture.retain(context.Background(), fixture.service, request)
			if err != nil {
				t.Fatalf("replay Retain Evidence: %v", err)
			}
			if !reflect.DeepEqual(first, replay) {
				t.Fatalf("Retain Evidence replay drifted:\nfirst %#v\nreplay %#v", first, replay)
			}
			detail, err := fixture.service.ReadCurrent(context.Background(), fixture.projectID, request.Key)
			if err != nil || detail.Version != 1 || detail.Record.Status != "available" {
				t.Fatalf("converged Evidence = %#v, err = %v", detail, err)
			}
			matches := retainedEvidenceFiles(t, fixture.runtimeRoot)
			if len(matches) != 1 {
				t.Fatalf("managed Evidence files = %v", matches)
			}
			payload, err := os.ReadFile(matches[0])
			if err != nil || string(payload) != "one durable payload\n" {
				t.Fatalf("managed Evidence payload = %q, err = %v", payload, err)
			}
		})
	}
}

func TestRetainEvidenceReplacementUsesCurrentVersionWithoutPublishingStalePayload(t *testing.T) {
	fixture := newEvidenceV2Fixture(t, "Evidence Replacement")
	fixture.writeSource(t, "first.txt", "first payload\n")
	firstRequest := blackboardv2.RetainEvidenceRequest{
		IdempotencyKey: "retain-first", Key: "evidence:replace",
		SourcePath: "first.txt", ArtifactType: "text", Summary: "First retained payload",
	}
	if _, err := fixture.retain(context.Background(), fixture.service, firstRequest); err != nil {
		t.Fatalf("retain first Evidence version: %v", err)
	}
	fixture.writeSource(t, "second.txt", "second payload\n")
	secondRequest := blackboardv2.RetainEvidenceRequest{
		IdempotencyKey: "retain-second", Key: "evidence:replace", Version: 1,
		SourcePath: "second.txt", ArtifactType: "text", Summary: "Second retained payload",
	}
	second, err := fixture.retain(context.Background(), fixture.service, secondRequest)
	if err != nil {
		t.Fatalf("replace retained Evidence: %v", err)
	}
	if second.Key != "evidence:replace" || second.Version != 2 {
		t.Fatalf("replacement result = %#v, want evidence:replace version 2", second)
	}
	detail, err := fixture.service.ReadCurrent(context.Background(), fixture.projectID, "evidence:replace")
	if err != nil || detail.Version != 2 || detail.Record.Summary != "Second retained payload" || detail.Record.SourcePath != "second.txt" {
		t.Fatalf("replacement detail = %#v, err = %v", detail, err)
	}
	history, err := fixture.service.ReadHistory(context.Background(), fixture.projectID, "evidence:replace", blackboardv2.HistoryOptions{})
	if err != nil {
		t.Fatalf("read replacement history: %v", err)
	}
	if len(history.Items) != 1 || history.Items[0].Record == nil || history.Items[0].Record.SourcePath != "first.txt" || history.Items[0].Record.SHA256 == detail.Record.SHA256 {
		t.Fatalf("replacement history = %#v", history)
	}
	matchesBefore := retainedEvidenceFiles(t, fixture.runtimeRoot)
	if len(matchesBefore) != 2 {
		t.Fatalf("managed replacement files before stale write = %v", matchesBefore)
	}
	noOp, err := fixture.retain(context.Background(), fixture.service, blackboardv2.RetainEvidenceRequest{
		IdempotencyKey: "retain-second-no-op", Key: "evidence:replace", Version: 2,
		SourcePath: "second.txt", ArtifactType: "text", Summary: "Second retained payload",
	})
	if err != nil {
		t.Fatalf("repeat semantic replacement: %v", err)
	}
	if noOp.Version != 2 || noOp.Revision != second.Revision {
		t.Fatalf("semantic replacement no-op = %#v, want unchanged revision %d", noOp, second.Revision)
	}

	fixture.writeSource(t, "stale.txt", "stale payload must not publish\n")
	_, err = fixture.retain(context.Background(), fixture.service, blackboardv2.RetainEvidenceRequest{
		IdempotencyKey: "retain-stale", Key: "evidence:replace", Version: 1,
		SourcePath: "stale.txt", ArtifactType: "text", Summary: "Stale replacement payload",
	})
	if !isSemanticCode(err, "version_conflict") {
		t.Fatalf("stale Evidence replacement error = %#v, want version_conflict", err)
	}
	matchesAfter := retainedEvidenceFiles(t, fixture.runtimeRoot)
	if !reflect.DeepEqual(matchesAfter, matchesBefore) {
		t.Fatalf("stale replacement changed managed files:\nbefore %v\nafter %v", matchesBefore, matchesAfter)
	}
}
