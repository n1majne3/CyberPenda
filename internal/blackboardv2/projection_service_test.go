package blackboardv2_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/store"
	"pentest/internal/task"
)

func tamperedHistoryCursors(t *testing.T, cursor string) []string {
	t.Helper()
	encoded := strings.TrimPrefix(cursor, "opaque:")
	parts := strings.Split(encoded, ".")
	if len(parts) != 2 {
		t.Fatalf("cursor is not a signed opaque envelope: %s", cursor)
	}
	payload, err := base64.RawURLEncoding.Strict().DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode cursor payload: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(payload, &fields); err != nil {
		t.Fatalf("decode cursor fields: %v", err)
	}
	mutations := []func(map[string]any){
		func(value map[string]any) { value["offset"] = value["offset"].(float64) + 1 },
		func(value map[string]any) { value["limit"] = value["limit"].(float64) + 1 },
		func(value map[string]any) { value["key"] = "fact:other" },
		func(value map[string]any) { value["revision"] = value["revision"].(float64) + 1 },
	}
	result := make([]string, 0, len(mutations)+2)
	for _, mutate := range mutations {
		copyFields := make(map[string]any, len(fields))
		for key, value := range fields {
			copyFields[key] = value
		}
		mutate(copyFields)
		changed, err := json.Marshal(copyFields)
		if err != nil {
			t.Fatalf("encode tampered cursor: %v", err)
		}
		result = append(result, "opaque:"+base64.RawURLEncoding.EncodeToString(changed)+"."+parts[1])
	}
	tamperedPayload := append([]byte(nil), payload...)
	tamperedPayload[len(tamperedPayload)/2] ^= 1
	result = append(result, "opaque:"+base64.RawURLEncoding.EncodeToString(tamperedPayload)+"."+parts[1])
	signature, err := base64.RawURLEncoding.Strict().DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode cursor signature: %v", err)
	}
	signature[0] ^= 1
	result = append(result, "opaque:"+parts[0]+"."+base64.RawURLEncoding.EncodeToString(signature))
	return result
}

func assertOpaqueCursorPayload(t *testing.T, cursor, projectID string) {
	t.Helper()
	parts := strings.Split(strings.TrimPrefix(cursor, "opaque:"), ".")
	if len(parts) != 2 {
		t.Fatalf("cursor is not opaque and signed: %s", cursor)
	}
	payload, err := base64.RawURLEncoding.Strict().DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode cursor payload: %v", err)
	}
	if bytes.Contains(payload, []byte(projectID)) || bytes.Contains(payload, []byte("project_id")) {
		t.Fatalf("cursor payload exposed internal Project identity: %s", payload)
	}
	var fields map[string]any
	if err := json.Unmarshal(payload, &fields); err != nil {
		t.Fatalf("decode cursor payload JSON: %v", err)
	}
	if len(fields) != 5 || fields["schema"] != "semantic-history-cursor/v2" || fields["key"] != "fact:cursor" {
		t.Fatalf("cursor payload is not closed: %#v", fields)
	}
}
func reverseChanges(changes []blackboardv2.Change) {
	for left, right := 0, len(changes)-1; left < right; left, right = left+1, right-1 {
		changes[left], changes[right] = changes[right], changes[left]
	}
}

type projectionFixture struct {
	db             *store.DB
	dbPath         string
	service        *blackboardv2.Service
	projectID      string
	continuationID string
	workdir        string
	runtimeRoot    string
}

func newProjectionFixture(t *testing.T, kind string) projectionFixture {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(root, "pentest.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open projection store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	createdProject, err := projects.CreateWithKind("Projection fixture", "", kind, project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create projection Project: %v", err)
	}
	tasks := task.NewService(db, projects)
	createdTask, err := tasks.Create(task.CreateRequest{ProjectID: createdProject.ID, Type: task.Type(kind), Goal: "Project exact Runtime Snapshot", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatalf("create projection Task: %v", err)
	}
	continuation, err := tasks.CreateContinuation(createdTask.ID, "profile-projection", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create projection Continuation: %v", err)
	}
	runtimeRoot := filepath.Join(root, "runtime")
	workdir := filepath.Join(runtimeRoot, createdTask.ID, "workdir")
	if err := os.MkdirAll(workdir, 0o700); err != nil {
		t.Fatalf("create projection workdir: %v", err)
	}
	return projectionFixture{
		db: db, dbPath: dbPath,
		service:   blackboardv2.NewServiceWithEvidence(db, blackboardv2.EvidenceConfig{RuntimeRoot: runtimeRoot, ArtifactRoot: runtimeRoot}),
		projectID: createdProject.ID, continuationID: continuation.ID, workdir: workdir, runtimeRoot: runtimeRoot,
	}
}

func seedPentestProjection(t *testing.T, fixture projectionFixture) {
	t.Helper()
	ctx := context.Background()
	_, err := fixture.service.ApplyForContinuation(ctx, fixture.projectID, fixture.continuationID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "seed-pentest-projection",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "entity:web", Type: "entity", Record: blackboardv2.EntityRecord{Status: "active", Kind: "service", Name: "Web application", Description: "Primary application boundary", ScopeStatus: "in_scope", CredentialRef: "credential:web-test"}},
			{Op: "create", Key: "entity:admin", Type: "entity", Record: blackboardv2.EntityRecord{Status: "active", Kind: "endpoint", Name: "Admin endpoint", Locator: "https://example.test/admin", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "objective:prerequisite", Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: "Establish the admin authorization boundary"}},
			{Op: "create", Key: "objective:admin", Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: "Determine whether admin access can be bypassed"}},
			{Op: "create", Key: "attempt:admin", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Testing the admin endpoint authorization checks"}},
			{Op: "create", Key: "fact:boundary", Type: "fact", Record: blackboardv2.FactRecord{Category: "authorization", Summary: "The admin route is intended for privileged identities", Body: "Application code checks an administrator role before rendering the route.", Confidence: "tentative", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "fact:admin", Type: "fact", Record: blackboardv2.FactRecord{Category: "authorization", Summary: "The admin route responds without a privileged session", Body: "A retained response contains the administrative page without an authenticated cookie.", Confidence: "tentative", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "finding:admin", Type: "finding", Record: blackboardv2.FindingRecord{Status: "unconfirmed", Title: "Admin access control bypass", Target: "https://example.test/admin", Description: "The admin route may be reachable without a privileged session", Proof: "Full response is retained as Evidence", Impact: "Administrative functions may be exposed", Recommendation: "Enforce authorization before route handling", CVSSVersion: "4.0", CVSSVector: "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:N/SC:N/SI:N/SA:N"}},
			{Op: "relate", From: "entity:admin", Relation: "part_of", To: "entity:web"},
			{Op: "relate", From: "objective:admin", Relation: "part_of", To: "objective:prerequisite"},
			{Op: "relate", From: "objective:admin", Relation: "derived_from", To: "fact:boundary"},
			{Op: "relate", From: "objective:admin", Relation: "depends_on", To: "objective:prerequisite", Reason: "The intended authorization boundary must be established first"},
			{Op: "relate", From: "attempt:admin", Relation: "tests", To: "objective:admin"},
			{Op: "relate", From: "attempt:admin", Relation: "about", To: "entity:admin"},
			{Op: "relate", From: "attempt:admin", Relation: "produced", To: "fact:admin"},
			{Op: "relate", From: "fact:admin", Relation: "about", To: "entity:admin"},
			{Op: "relate", From: "fact:admin", Relation: "supports", To: "finding:admin", Reason: "The unauthenticated response supports the access-control concern"},
			{Op: "relate", From: "fact:boundary", Relation: "contradicts", To: "fact:admin", Reason: "The intended role check conflicts with the observed response"},
			{Op: "relate", From: "fact:admin", Relation: "satisfies", To: "objective:prerequisite"},
			{Op: "relate", From: "finding:admin", Relation: "about", To: "entity:admin"},
		},
	})
	if err != nil {
		t.Fatalf("seed Pentest projection: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fixture.workdir, "admin.http"), []byte("HTTP/1.1 200 OK\n\nadmin\n"), 0o600); err != nil {
		t.Fatalf("write Pentest Evidence source: %v", err)
	}
	seedHistoricalEvidenceWithMetadata(t, fixture.db, fixture.projectID, fixture.runtimeRoot, "evidence:admin", "admin.http", []byte("HTTP/1.1 200 OK\n\nadmin\n"), "http_exchange", "Captured unauthenticated admin response", "message/http", "2026-07-17T12:00:00Z", blackboardv2.EvidenceLink{"evidences", "finding:admin"}, blackboardv2.EvidenceLink{"about", "entity:admin"})
	if _, err := fixture.db.Exec(`INSERT INTO blackboard_v2_relationships(project_id,from_key,relation,to_key,version,reason,created_at,updated_at) VALUES(?,?,?,?,1,'',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, fixture.projectID, "attempt:admin", "produced", "evidence:admin"); err != nil {
		t.Fatalf("seed historical Evidence production relation: %v", err)
	}
	if _, err := fixture.db.Exec(`UPDATE blackboard_v2_project_state SET revision=revision+1 WHERE project_id=?`, fixture.projectID); err != nil {
		t.Fatalf("advance historical Evidence production revision: %v", err)
	}
}

func seedCTFProjection(t *testing.T, fixture projectionFixture) {
	t.Helper()
	_, err := fixture.service.ApplyForContinuation(context.Background(), fixture.projectID, fixture.continuationID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "seed-ctf-projection",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "entity:challenge", Type: "entity", Record: blackboardv2.EntityRecord{Status: "active", Kind: "service", Name: "Challenge service", Locator: "https://ctf.example.test", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "objective:solve", Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: "Recover and verify the challenge flag"}},
			{Op: "create", Key: "attempt:solve", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Testing the challenge input parser"}},
			{Op: "create", Key: "fact:clue", Type: "fact", Record: blackboardv2.FactRecord{Category: "challenge", Summary: "The parser decodes a reversed hexadecimal token", Body: "The decompiled parser reverses bytes after hexadecimal decoding.", Confidence: "tentative", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "solution:flag", Type: "solution", Record: blackboardv2.SolutionRecord{Status: "verified", Kind: "flag", Summary: "Recovered the challenge flag", Value: "FLAG{deterministic}", VerificationSummary: "Accepted by the local challenge verifier"}},
			{Op: "relate", From: "attempt:solve", Relation: "about", To: "entity:challenge"},
			{Op: "relate", From: "attempt:solve", Relation: "tests", To: "objective:solve"},
			{Op: "relate", From: "attempt:solve", Relation: "produced", To: "solution:flag"},
			{Op: "relate", From: "fact:clue", Relation: "about", To: "entity:challenge"},
			{Op: "relate", From: "fact:clue", Relation: "supports", To: "solution:flag", Reason: "The parser behavior explains the recovered flag"},
			{Op: "relate", From: "solution:flag", Relation: "satisfies", To: "objective:solve"},
		},
	})
	if err != nil {
		t.Fatalf("seed CTF projection: %v", err)
	}
}

func prepareEvidenceAttempt(t *testing.T, fixture projectionFixture) {
	t.Helper()
	_, err := fixture.service.ApplyForContinuation(context.Background(), fixture.projectID, fixture.continuationID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "prepare-limit-evidence",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "objective:evidence-limit", Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: "Retain bounded Evidence"}},
			{Op: "create", Key: "attempt:evidence-limit", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Retain bounded Evidence"}},
			{Op: "relate", From: "attempt:evidence-limit", Relation: "tests", To: "objective:evidence-limit"},
		},
	})
	if err != nil {
		t.Fatalf("prepare Evidence limit Attempt: %v", err)
	}
}

func assertCompleteProjection(t *testing.T, projection blackboardv2.RuntimeSnapshotProjection, want []byte, wantRecords int) {
	t.Helper()
	if !bytes.Equal(projection.Bytes, want) {
		t.Fatalf("projection bytes =\n%s\nwant =\n%s", projection.Bytes, want)
	}
	if projection.ByteCount != len(want) || projection.EstimatedTokens != (len(want)+3)/4 {
		t.Fatalf("projection measurement = bytes %d tokens %d, want %d/%d", projection.ByteCount, projection.EstimatedTokens, len(want), (len(want)+3)/4)
	}
	if !projection.Complete || !projection.Launchable {
		t.Fatalf("projection is incomplete or unlaunchable: %#v", projection)
	}
	var document struct {
		Work struct {
			Objectives map[string]any `json:"objectives"`
			Attempts   map[string]any `json:"attempts"`
		} `json:"work"`
		Knowledge struct {
			Entities  map[string]any `json:"entities"`
			Facts     map[string]any `json:"facts"`
			Findings  map[string]any `json:"findings"`
			Solutions map[string]any `json:"solutions"`
			Evidence  map[string]any `json:"evidence"`
		} `json:"knowledge"`
	}
	if err := json.Unmarshal(projection.Bytes, &document); err != nil {
		t.Fatalf("decode complete projection: %v", err)
	}
	gotRecords := len(document.Work.Objectives) + len(document.Work.Attempts) + len(document.Knowledge.Entities) + len(document.Knowledge.Facts) + len(document.Knowledge.Findings) + len(document.Knowledge.Solutions) + len(document.Knowledge.Evidence)
	if gotRecords != wantRecords {
		t.Fatalf("projected records = %d, want %d", gotRecords, wantRecords)
	}
	for _, forbidden := range []string{"Full detail body", "Application code checks", "retained response contains", "proof", "impact", "recommendation", "managed_path", "source_path", "sha256", "project_id", "continuation", "trusted_origin", "created_at", "updated_at", "diagnostic", "redirect"} {
		if bytes.Contains(bytes.ToLower(projection.Bytes), []byte(strings.ToLower(forbidden))) {
			t.Fatalf("projection leaked forbidden content %q: %s", forbidden, projection.Bytes)
		}
	}
}

func assertSemanticPath(t *testing.T, err error, code, path string) {
	t.Helper()
	var semanticErr *blackboardv2.Error
	if !errors.As(err, &semanticErr) || semanticErr.Code != code || semanticErr.Path != path {
		t.Fatalf("semantic error = %#v, want %s on %s", err, code, path)
	}
}

func assertAbsentAtRevision(t *testing.T, fixture projectionFixture, key string, wantRevision int) {
	t.Helper()
	if _, err := fixture.service.ReadCurrent(context.Background(), fixture.projectID, key); !isSemanticCode(err, "not_found") {
		t.Fatalf("atomic rejection retained %s: %v", key, err)
	}
	snapshot, err := fixture.service.RuntimeSnapshot(context.Background(), fixture.projectID)
	if err != nil {
		t.Fatalf("read snapshot after atomic rejection: %v", err)
	}
	if snapshot.Revision != wantRevision {
		t.Fatalf("atomic rejection revision = %d, want %d", snapshot.Revision, wantRevision)
	}
}
