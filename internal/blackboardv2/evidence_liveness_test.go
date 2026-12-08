package blackboardv2_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/task"
)

const liveEvidenceFactKey = "fact:live-evidence"

func newLiveEvidenceFixture(t *testing.T, name string) evidenceV2Fixture {
	t.Helper()
	fixture := newEvidenceV2Fixture(t, name)
	_, err := fixture.service.ApplyForContinuation(context.Background(), fixture.projectID, fixture.continuationID, blackboardv2.ChangeBatch{
		Schema:         "semantic-change-batch/v2",
		IdempotencyKey: "seed-live-evidence-fact",
		Changes: []blackboardv2.Change{{
			Op: "create", Key: liveEvidenceFactKey, Type: "fact",
			Record: blackboardv2.FactRecord{Category: "web", Summary: "Runtime conclusion that needs live proof", Confidence: "tentative", ScopeStatus: "in_scope"},
		}},
	})
	if err != nil {
		t.Fatalf("seed live Evidence Fact: %v", err)
	}
	return fixture
}

// retainLiveEvidence retains one Evidence artifact linked to the seeded Fact.
// The Attempt must be owned by the retaining Continuation.
func retainLiveEvidence(t *testing.T, fixture evidenceV2Fixture, continuationID, workdir, attemptKey, idempotencyKey, capturedAt string) {
	t.Helper()
	name := idempotencyKey + ".txt"
	if err := os.WriteFile(filepath.Join(workdir, name), []byte("proof for "+idempotencyKey+"\n"), 0o600); err != nil {
		t.Fatalf("write live Evidence source: %v", err)
	}
	_, err := fixture.service.RetainEvidenceForContinuation(context.Background(), fixture.projectID, continuationID, blackboardv2.RetainEvidenceRequest{
		IdempotencyKey: idempotencyKey,
		Key:            "evidence:" + idempotencyKey,
		Attempt:        attemptKey,
		SourcePath:     name,
		ArtifactType:   "command_output",
		Summary:        "Live evidence " + idempotencyKey,
		CapturedAt:     capturedAt,
		Links:          []blackboardv2.EvidenceLink{{"evidences", liveEvidenceFactKey}},
	})
	if err != nil {
		t.Fatalf("retain live Evidence: %v", err)
	}
}

func confirmLiveEvidenceFact(fixture evidenceV2Fixture, continuationID, idempotencyKey string) error {
	_, err := fixture.service.ApplyForContinuation(context.Background(), fixture.projectID, continuationID, blackboardv2.ChangeBatch{
		Schema:         "semantic-change-batch/v2",
		IdempotencyKey: idempotencyKey,
		Changes: []blackboardv2.Change{{
			Op: "transition", Key: liveEvidenceFactKey, Version: 1, Status: "confirmed",
		}},
	})
	return err
}

func assertConfirmationRejected(t *testing.T, err error) {
	t.Helper()
	var semanticErr *blackboardv2.Error
	if !errors.As(err, &semanticErr) || semanticErr.Code != "semantic_validation" {
		t.Fatalf("confirmation error = %#v, want semantic_validation", err)
	}
}

func TestRuntimeFactConfirmationAcceptsEvidenceWithoutCapturedAtUsingRetentionTime(t *testing.T) {
	fixture := newLiveEvidenceFixture(t, "Live evidence without captured_at")
	retainLiveEvidence(t, fixture, fixture.continuationID, fixture.workdir, "attempt:evidence", "no-captured-at", "")
	if err := confirmLiveEvidenceFact(fixture, fixture.continuationID, "confirm-no-captured-at"); err != nil {
		t.Fatalf("confirm Fact from Evidence without captured_at: %v", err)
	}
}

func TestRuntimeFactConfirmationRejectsEvidenceCapturedBeforeContinuation(t *testing.T) {
	fixture := newLiveEvidenceFixture(t, "Live evidence from the past")
	capturedAt := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	retainLiveEvidence(t, fixture, fixture.continuationID, fixture.workdir, "attempt:evidence", "stale-capture", capturedAt)
	assertConfirmationRejected(t, confirmLiveEvidenceFact(fixture, fixture.continuationID, "confirm-stale-capture"))
}

func TestRuntimeFactConfirmationRejectsEvidenceFromPeerContinuation(t *testing.T) {
	fixture := newLiveEvidenceFixture(t, "Live evidence from a peer")
	peerContinuationID, peerWorkdir := createPeerContinuation(t, fixture)
	retainLiveEvidence(t, fixture, peerContinuationID, peerWorkdir, "attempt:peer-evidence", "peer-capture", time.Now().UTC().Format(time.RFC3339))
	assertConfirmationRejected(t, confirmLiveEvidenceFact(fixture, fixture.continuationID, "confirm-peer-capture"))
}

func TestRuntimeFactConfirmationAcceptsLiveEvidence(t *testing.T) {
	fixture := newLiveEvidenceFixture(t, "Live evidence accepted")
	retainLiveEvidence(t, fixture, fixture.continuationID, fixture.workdir, "attempt:evidence", "live-capture", time.Now().UTC().Format(time.RFC3339))
	if err := confirmLiveEvidenceFact(fixture, fixture.continuationID, "confirm-live-capture"); err != nil {
		t.Fatalf("confirm Fact from live Evidence: %v", err)
	}
	current, err := fixture.service.ReadCurrent(context.Background(), fixture.projectID, liveEvidenceFactKey)
	if err != nil {
		t.Fatalf("read confirmed Fact: %v", err)
	}
	if current.Record.Confidence != "confirmed" {
		t.Fatalf("Fact confidence = %q, want confirmed", current.Record.Confidence)
	}
}

func createPeerContinuation(t *testing.T, fixture evidenceV2Fixture) (string, string) {
	t.Helper()
	tasks := task.NewService(fixture.db, project.NewService(fixture.db))
	peerTask, err := tasks.Create(task.CreateRequest{ProjectID: fixture.projectID, Type: task.TypePentest, Goal: "Peer live evidence", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatalf("create peer Task: %v", err)
	}
	peer, err := tasks.CreateContinuation(peerTask.ID, "profile-peer-live", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create peer Continuation: %v", err)
	}
	workdir := filepath.Join(fixture.runtimeRoot, peerTask.ID, "workdir")
	if err := os.MkdirAll(workdir, 0o700); err != nil {
		t.Fatalf("create peer workdir: %v", err)
	}
	_, err = fixture.service.ApplyForContinuation(context.Background(), fixture.projectID, peer.ID, blackboardv2.ChangeBatch{
		Schema:         "semantic-change-batch/v2",
		IdempotencyKey: "seed-peer-evidence-attempt",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "attempt:peer-evidence", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Peer retains Evidence"}},
			{Op: "relate", From: "attempt:peer-evidence", Relation: "tests", To: "objective:evidence"},
		},
	})
	if err != nil {
		t.Fatalf("seed peer Attempt: %v", err)
	}
	return peer.ID, workdir
}
