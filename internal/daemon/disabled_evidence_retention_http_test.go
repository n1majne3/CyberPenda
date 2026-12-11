package daemon

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

func TestDefaultLoopbackGeneratedOperatorRetainsSelectedDisabledAttachment(t *testing.T) {
	fixture := newDisabledOutputAuthorityFixture(t, "")
	contents := []byte("operator-selected proof\n")
	created := createDisabledOutputTask(t, fixture, task.BlackboardModeDisabled, "selected-output.txt", contents)
	before := readDisabledOutputTask(t, fixture, created.ID)
	base := "/api/v2/projects/" + fixture.projectID
	retainBody := `{"key":"evidence:disabled-selected","source_path":"selected-output.txt","artifact_type":"text","summary":"Operator-retained Disabled Task output","media_type":"text/plain"}`
	retained := mustOperatorV2Request(
		t, fixture, "operator-reviewer", http.MethodPost,
		base+"/tasks/"+created.ID+"/blackboard/evidence:retain",
		"operator-retain-disabled-output", retainBody, http.StatusOK,
	)
	var retainResult blackboardv2.EvidenceRetentionResult
	if err := json.Unmarshal(retained, &retainResult); err != nil || retainResult.Schema != "evidence-retention-result/v2" {
		t.Fatalf("decode operator Evidence retain result: result=%#v err=%v body=%s", retainResult, err, retained)
	}

	var evidence blackboardv2.CurrentDetail
	getDisabledOutputJSON(t, fixture, base+"/blackboard/records/evidence:disabled-selected", fixture.operatorToken, &evidence)
	digest := sha256.Sum256(contents)
	if evidence.Key != "evidence:disabled-selected" || evidence.Type != "evidence" ||
		evidence.Record.SourcePath != "selected-output.txt" || evidence.Record.ManagedPath == "" ||
		evidence.Record.SHA256 != hex.EncodeToString(digest[:]) || evidence.Record.Size != int64(len(contents)) {
		t.Fatalf("public retained Evidence detail = %#v", evidence)
	}

	after := readDisabledOutputTask(t, fixture, created.ID)
	if after.RunControls.BlackboardMode != task.BlackboardModeDisabled ||
		before.LatestContinuation == nil || after.LatestContinuation == nil ||
		before.LatestContinuation.ID != after.LatestContinuation.ID {
		t.Fatalf("operator retain changed Disabled Task mode or Continuation: before=%#v after=%#v", before, after)
	}
	for _, path := range []string{
		"/api/projects/" + fixture.projectID + "/tasks/" + created.ID + "/timeline",
		"/api/projects/" + fixture.projectID + "/tasks/" + created.ID + "/transcript",
	} {
		body := getDisabledOutputBody(t, fixture, path, fixture.operatorToken, http.StatusOK)
		if bytes.Contains(body, []byte("evidence:disabled-selected")) || bytes.Contains(body, []byte("Operator-retained Disabled Task output")) {
			t.Fatalf("operator Evidence was fed back through public Task state %s: %s", path, body)
		}
	}
}

func TestDisabledOutputDoesNotEnterReportsUntilOperatorRetainsEvidence(t *testing.T) {
	fixture := newDisabledOutputAuthorityFixture(t, disabledOutputOperatorToken)
	const unreviewed = "UNREVIEWED_DISABLED_RUNTIME_CONCLUSION"
	created := createDisabledOutputTask(
		t, fixture, task.BlackboardModeDisabled, "state.txt", []byte(unreviewed+"\n"),
	)
	if _, err := fixture.server.tasks.AppendEvent(created.ID, task.EventKindRuntimeOutput, task.EventPayload{"text": unreviewed}); err != nil {
		t.Fatalf("append unreviewed Runtime Transcript output: %v", err)
	}

	base := "/api/v2/projects/" + fixture.projectID
	beforeReport := mustOperatorV2Request(t, fixture, "operator-reviewer", http.MethodGet, base+"/reports/pentest?format=json", "", "", http.StatusOK)
	if bytes.Contains(beforeReport, []byte(unreviewed)) {
		t.Fatalf("Report inferred a conclusion from Disabled Runtime output: %s", beforeReport)
	}
	beforeDashboard := readDisabledOutputDashboard(t, fixture)
	if beforeDashboard.Counts.Facts != 0 || beforeDashboard.Counts.Evidence != 0 {
		t.Fatalf("Project Dashboard inferred Blackboard records before operator action: %#v", beforeDashboard)
	}

	retainBody := `{"key":"evidence:disabled-reviewed","source_path":"state.txt","artifact_type":"text","summary":"Operator selected Disabled output","media_type":"text/plain"}`
	mustOperatorV2Request(
		t, fixture, "operator-reviewer", http.MethodPost, base+"/tasks/"+created.ID+"/blackboard/evidence:retain",
		"operator-disabled-evidence-retain", retainBody, http.StatusOK,
	)
	afterReport := mustOperatorV2Request(t, fixture, "operator-reviewer", http.MethodGet, base+"/reports/pentest?format=json", "", "", http.StatusOK)
	if bytes.Contains(afterReport, []byte(unreviewed)) {
		t.Fatalf("Report copied raw Disabled Runtime output: %s", afterReport)
	}
	afterDashboard := readDisabledOutputDashboard(t, fixture)
	if afterDashboard.Counts.Facts != 0 || afterDashboard.Counts.Evidence != 1 {
		t.Fatalf("Project Dashboard did not count exactly the operator Evidence: %#v", afterDashboard)
	}
}

func TestDisabledEvidenceRetentionEnforcesOperatorProvenanceReplayAndConfinement(t *testing.T) {
	fixture := newDisabledOutputAuthorityFixture(t, "")
	created := createDisabledOutputTask(
		t, fixture, task.BlackboardModeDisabled, "proof.txt", []byte("confined proof\n"),
	)
	base := "/api/v2/projects/" + fixture.projectID

	retainBody := `{"key":"evidence:retention-controls","source_path":"proof.txt","artifact_type":"text","summary":"Retained with operator provenance","media_type":"text/plain"}`
	first := mustOperatorV2Request(
		t, fixture, "operator-a", http.MethodPost, base+"/tasks/"+created.ID+"/blackboard/evidence:retain",
		"retention-controls-retain", retainBody, http.StatusOK,
	)
	replay := mustOperatorV2Request(
		t, fixture, "operator-a", http.MethodPost, base+"/tasks/"+created.ID+"/blackboard/evidence:retain",
		"retention-controls-retain", retainBody, http.StatusOK,
	)
	if !bytes.Equal(first, replay) {
		t.Fatalf("exact operator Evidence replay changed response: first=%s replay=%s", first, replay)
	}
	conflictBody := strings.Replace(retainBody, "Retained with operator provenance", "Changed replay semantics", 1)
	conflict := disabledOutputRequest(
		fixture, http.MethodPost, base+"/tasks/"+created.ID+"/blackboard/evidence:retain",
		fixture.operatorToken, "operator-a", "retention-controls-retain", conflictBody,
	)
	assertBlackboardV2Error(t, conflict, http.StatusConflict, "idempotency_conflict")

	escapeBody := `{"key":"evidence:escaped-output","source_path":"../outside.txt","artifact_type":"text","summary":"Escaped output must fail"}`
	escape := disabledOutputRequest(
		fixture, http.MethodPost, base+"/tasks/"+created.ID+"/blackboard/evidence:retain",
		fixture.operatorToken, "operator-a", "retention-controls-escape", escapeBody,
	)
	assertBlackboardV2Error(t, escape, http.StatusUnprocessableEntity, "evidence_source_forbidden")
	missing := disabledOutputRequest(
		fixture, http.MethodGet, base+"/blackboard/records/evidence:escaped-output",
		fixture.operatorToken, "operator-a", "", "",
	)
	assertBlackboardV2Error(t, missing, http.StatusNotFound, "not_found")
}

func TestDisabledEvidenceReplayAfterReplacementKeepsOriginalSourceContinuation(t *testing.T) {
	fixture := newDisabledOutputAuthorityFixture(t, "")
	const sourcePath = "replacement-proof.txt"
	originalContents := []byte("proof from original Continuation\n")
	created := createDisabledOutputTask(
		t, fixture, task.BlackboardModeDisabled, sourcePath, originalContents,
	)
	original := readDisabledOutputTask(t, fixture, created.ID)
	if original.LatestContinuation == nil {
		t.Fatal("Disabled Task public detail omitted original Continuation")
	}

	base := "/api/v2/projects/" + fixture.projectID
	retainPath := base + "/tasks/" + created.ID + "/blackboard/evidence:retain"
	retainBody := `{"key":"evidence:replacement-replay","source_path":"replacement-proof.txt","artifact_type":"text","summary":"Original Continuation proof","media_type":"text/plain"}`
	first := mustOperatorV2Request(
		t, fixture, "operator-replay", http.MethodPost, retainPath,
		"replacement-replay-retain", retainBody, http.StatusOK,
	)
	var before blackboardv2.CurrentDetail
	getDisabledOutputJSON(t, fixture, base+"/blackboard/records/evidence:replacement-replay", fixture.operatorToken, &before)

	// Setup a replacement Continuation and different source bytes. Final
	// behavior assertions below use only public HTTP responses and DTOs.
	replacement, err := fixture.server.tasks.CreateContinuation(
		created.ID, fixture.profileID, string(runtimeprofile.ProviderCodex), task.RunnerHost,
	)
	if err != nil {
		t.Fatalf("create replacement Continuation fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fixture.runtimeRoot, created.ID, "workdir", sourcePath), []byte("proof from replacement Continuation\n"), 0o600); err != nil {
		t.Fatalf("replace source fixture: %v", err)
	}
	afterReplacement := readDisabledOutputTask(t, fixture, created.ID)
	if afterReplacement.LatestContinuation == nil || afterReplacement.LatestContinuation.ID != replacement.ID ||
		afterReplacement.LatestContinuation.ID == original.LatestContinuation.ID {
		t.Fatalf("public Task detail did not expose replacement Continuation: original=%#v replacement=%#v task=%#v", original.LatestContinuation, replacement, afterReplacement)
	}

	replay := mustOperatorV2Request(
		t, fixture, "operator-replay", http.MethodPost, retainPath,
		"replacement-replay-retain", retainBody, http.StatusOK,
	)
	if !bytes.Equal(first, replay) {
		t.Fatalf("replacement retry did not replay original public response: first=%s replay=%s", first, replay)
	}
	var after blackboardv2.CurrentDetail
	getDisabledOutputJSON(t, fixture, base+"/blackboard/records/evidence:replacement-replay", fixture.operatorToken, &after)
	originalDigest := sha256.Sum256(originalContents)
	if before.Record.SHA256 != hex.EncodeToString(originalDigest[:]) ||
		after.Record.SHA256 != before.Record.SHA256 || after.Record.ManagedPath != before.Record.ManagedPath {
		t.Fatalf("replacement retry changed public Evidence artifact: before=%#v after=%#v", before.Record, after.Record)
	}
}

func TestDisabledEvidenceRetryAfterPreReservationFailureDoesNotReadReplacementWorkdir(t *testing.T) {
	fixture := newDisabledOutputAuthorityFixture(t, "")
	const sourcePath = "failed-before-reservation.txt"
	created := createDisabledOutputTask(
		t, fixture, task.BlackboardModeDisabled, sourcePath, []byte("original bytes\n"),
	)
	base := "/api/v2/projects/" + fixture.projectID
	retainPath := base + "/tasks/" + created.ID + "/blackboard/evidence:retain"
	retainBody := `{"key":"evidence:failed-retain","source_path":"failed-before-reservation.txt","artifact_type":"text","summary":"Bound source must not drift","media_type":"text/plain"}`

	// Setup injects a failure after the Task-scoped source binding but before the
	// continuation-scoped Evidence request reserves the source bytes.
	fixture.server.blackboardV2 = blackboardv2.NewServiceWithEvidence(fixture.server.db, blackboardv2.EvidenceConfig{
		RuntimeRoot: fixture.runtimeRoot, ArtifactRoot: fixture.artifactRoot,
		Failures: failBeforeEvidenceReservation{},
	})
	failed := disabledOutputRequest(
		fixture, http.MethodPost, retainPath, fixture.operatorToken, "operator-retry",
		"failed-retain-request", retainBody,
	)
	if failed.Code != http.StatusInternalServerError {
		t.Fatalf("injected retain status=%d body=%s, want internal server error", failed.Code, failed.Body.String())
	}
	fixture.server.blackboardV2 = blackboardv2.NewServiceWithEvidence(fixture.server.db, blackboardv2.EvidenceConfig{
		RuntimeRoot: fixture.runtimeRoot, ArtifactRoot: fixture.artifactRoot,
	})
	if _, err := fixture.server.tasks.CreateContinuation(
		created.ID, fixture.profileID, string(runtimeprofile.ProviderCodex), task.RunnerHost,
	); err != nil {
		t.Fatalf("create replacement Continuation fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fixture.runtimeRoot, created.ID, "workdir", sourcePath), []byte("replacement bytes must not be retained\n"), 0o600); err != nil {
		t.Fatalf("replace source fixture: %v", err)
	}

	retry := disabledOutputRequest(
		fixture, http.MethodPost, retainPath, fixture.operatorToken, "operator-retry",
		"failed-retain-request", retainBody,
	)
	assertBlackboardV2Error(t, retry, http.StatusUnprocessableEntity, "evidence_source_forbidden")
	missing := disabledOutputRequest(
		fixture, http.MethodGet, base+"/blackboard/records/evidence:failed-retain",
		fixture.operatorToken, "operator-retry", "", "",
	)
	assertBlackboardV2Error(t, missing, http.StatusNotFound, "not_found")
}
