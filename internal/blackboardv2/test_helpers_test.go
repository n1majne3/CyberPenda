package blackboardv2_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/blackboardv2contract"
	"pentest/internal/store"
)

func isSemanticCode(err error, code string) bool {
	var semanticErr *blackboardv2.Error
	return errors.As(err, &semanticErr) && semanticErr.Code == code
}

func mustHarness(t *testing.T) *blackboardv2contract.Harness {
	t.Helper()
	harness, err := blackboardv2contract.NewHarness()
	if err != nil {
		t.Fatalf("load v2 contract harness: %v", err)
	}
	return harness
}

func assertContractJSON(t *testing.T, harness *blackboardv2contract.Harness, schema string, value any) {
	t.Helper()
	raw := mustJSON(t, value)
	if err := harness.Validate(schema, raw); err != nil {
		t.Fatalf("%s contract validation failed: %v\n%s", schema, err, raw)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal JSON: %v", err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		t.Fatalf("compact JSON: %v", err)
	}
	return compact.Bytes()
}

func strPtr(value string) *string { return &value }

func seedHistoricalEvidence(t *testing.T, db *store.DB, projectID, artifactRoot, key, sourceName string, payload []byte, artifactType, summary string, links ...blackboardv2.EvidenceLink) {
	seedHistoricalEvidenceWithMetadata(t, db, projectID, artifactRoot, key, sourceName, payload, artifactType, summary, "", "", links...)
}

func seedHistoricalEvidenceWithMetadata(t *testing.T, db *store.DB, projectID, artifactRoot, key, sourceName string, payload []byte, artifactType, summary, mediaType, capturedAt string, links ...blackboardv2.EvidenceLink) {
	t.Helper()
	digestBytes := sha256.Sum256(payload)
	digest := hex.EncodeToString(digestBytes[:])
	projectDigest := sha256.Sum256([]byte(projectID))
	base := filepath.Base(sourceName)
	internalPath := filepath.Join("projects", hex.EncodeToString(projectDigest[:]), "retained", digest, base)
	fullPath := filepath.Join(artifactRoot, internalPath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o700); err != nil {
		t.Fatalf("prepare managed Evidence: %v", err)
	}
	if err := os.WriteFile(fullPath, payload, 0o600); err != nil {
		t.Fatalf("write managed Evidence: %v", err)
	}
	managedPath := filepath.ToSlash(filepath.Join("artifacts", "retained", digest, base))
	record := blackboardv2.EvidenceRecord{
		Status: "available", ArtifactType: artifactType, Summary: summary,
		ManagedPath: managedPath, SHA256: digest, Size: int64(len(payload)), MediaType: mediaType, CapturedAt: capturedAt,
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("encode Evidence fixture: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin Evidence fixture: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	var revision int
	if err := tx.QueryRow(`SELECT revision FROM blackboard_v2_project_state WHERE project_id=?`, projectID).Scan(&revision); err != nil {
		t.Fatalf("read fixture revision: %v", err)
	}
	revision++
	if _, err := tx.Exec(`UPDATE blackboard_v2_project_state SET revision=? WHERE project_id=?`, revision, projectID); err != nil {
		t.Fatalf("advance fixture revision: %v", err)
	}
	if _, err := tx.Exec(`INSERT INTO blackboard_v2_records(project_id,key,type,version,record_json,created_at,updated_at) VALUES(?,?,'evidence',1,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, projectID, key, string(raw)); err != nil {
		t.Fatalf("insert Evidence fixture: %v", err)
	}
	for _, link := range links {
		revision++
		if _, err := tx.Exec(`UPDATE blackboard_v2_project_state SET revision=? WHERE project_id=?`, revision, projectID); err != nil {
			t.Fatalf("advance fixture link revision: %v", err)
		}
		if _, err := tx.Exec(`INSERT INTO blackboard_v2_relationships(project_id,from_key,relation,to_key,version,reason,created_at,updated_at) VALUES(?,?,?,?,1,'',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, projectID, key, link[0], link[1]); err != nil {
			t.Fatalf("insert Evidence fixture link: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit Evidence fixture: %v", err)
	}
}
