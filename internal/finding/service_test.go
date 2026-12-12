package finding_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"pentest/internal/asset"
	"pentest/internal/finding"
	"pentest/internal/project"
	"pentest/internal/report"
	"pentest/internal/store"
)

func newFindingService(t *testing.T) (*finding.Service, *asset.Service, *project.Service, project.Project, *store.DB) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open Store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	found, err := projects.Create("Acme", "customer test", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	return finding.NewService(db, projects), asset.NewService(db, projects), projects, found, db
}

func seedFindingRefs(t *testing.T, assets *asset.Service, db *store.DB, projectID string) (string, string) {
	t.Helper()
	ctx := context.Background()
	batch, err := assets.Upsert(ctx, projectID, []asset.Input{{Type: asset.TypeRootDomain, Value: "example.com"}}, asset.Origin{Kind: asset.OriginOperator})
	if err != nil {
		t.Fatalf("seed Asset: %v", err)
	}
	if len(batch.Assets) != 1 {
		t.Fatalf("seed Asset result: %#v", batch)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO fgs_boards(kind,owner_id,revision) VALUES('project',?,1)`, projectID); err != nil {
		t.Fatalf("seed FGS board: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO fgs_nodes(board_kind,board_id,node_key,body_json) VALUES('project',?,?,?)`, projectID, "fact:login-response",
		`{"key":"fact:login-response","type":"fact","version":2,"summary":"Login reflects input","body":"The login endpoint reflects the marker."}`); err != nil {
		t.Fatalf("seed FGS Fact: %v", err)
	}
	return batch.Assets[0].ID, "fact:login-response"
}

func TestFindingLifecycleLinksEvidenceAndExport(t *testing.T) {
	service, assets, projects, found, db := newFindingService(t)
	assetID, factKey := seedFindingRefs(t, assets, db, found.ID)
	input := finding.Input{
		Title: "Reflected XSS in login", Status: finding.StatusConfirmed, Severity: finding.SeverityHigh,
		Category: "xss", Summary: "Attacker-controlled markup executes in the login page.",
		Proof: "The marker payload executes.", Impact: "Session theft is possible.", Recommendation: "Encode output.",
		FactKeys: []string{factKey}, AssetIDs: []string{assetID},
		Evidence: []finding.EvidenceInput{{ID: "evidence:proof", ArtifactType: "http_response", Summary: "Reflected response", ArtifactRef: "traffic/snapshot/1", SHA256: strings.Repeat("a", 64), Snapshot: "HTTP/1.1 200 OK"}},
	}
	created, err := service.Create(context.Background(), found.ID, input, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatalf("create Finding: %v", err)
	}
	if created.ID == "" || len(created.FactAnchors) != 1 || len(created.Assets) != 1 || len(created.Evidence) != 1 {
		t.Fatalf("created Finding: %#v", created)
	}
	if created.FactAnchors[0].Summary != "Login reflects input" || created.FactAnchors[0].Version != 2 {
		t.Fatalf("Fact anchor snapshot: %#v", created.FactAnchors[0])
	}
	if created.Assets[0].AssetValue != "example.com" {
		t.Fatalf("Asset link snapshot: %#v", created.Assets[0])
	}

	status := finding.StatusFixed
	updated, err := service.Update(context.Background(), found.ID, created.ID, finding.Patch{Status: &status}, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatalf("update Finding: %v", err)
	}
	if updated.Status != finding.StatusFixed || len(updated.Evidence) != 1 {
		t.Fatalf("updated Finding: %#v", updated)
	}

	items, err := service.List(context.Background(), found.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("list Findings: %#v %v", items, err)
	}
	export := finding.BuildReport(projectsMustGet(t, projects, found.ID), items)
	first, err := finding.RenderReportJSON(export)
	if err != nil {
		t.Fatalf("render JSON: %v", err)
	}
	second, err := finding.RenderReportJSON(export)
	if err != nil {
		t.Fatalf("render JSON again: %v", err)
	}
	if string(first) != string(second) || !strings.Contains(string(first), `"schema": "project-findings-report/v1"`) {
		t.Fatalf("export JSON is not deterministic: %s", first)
	}
	markdown := report.RenderFindingsMarkdown(export)
	if !strings.Contains(markdown, "## Fixed Findings") || !strings.Contains(markdown, "FGS Fact Anchors") || !strings.Contains(markdown, "traffic/snapshot/1") {
		t.Fatalf("Markdown export missing report layers:\n%s", markdown)
	}
}

func projectsMustGet(t *testing.T, projects *project.Service, id string) project.Project {
	t.Helper()
	found, err := projects.Get(id)
	if err != nil {
		t.Fatalf("get Project: %v", err)
	}
	return found
}

func TestFindingValidationAndImmutableEvidence(t *testing.T) {
	service, assets, _, found, db := newFindingService(t)
	assetID, factKey := seedFindingRefs(t, assets, db, found.ID)
	_, err := service.Create(context.Background(), found.ID, finding.Input{
		Title: "Incomplete", Status: finding.StatusConfirmed, Severity: finding.SeverityMedium,
	}, finding.Origin{Kind: finding.OriginOperator})
	if !errors.Is(err, finding.ErrInvalidInput) {
		t.Fatalf("confirmed Finding without report detail error: %v", err)
	}
	created, err := service.Create(context.Background(), found.ID, finding.Input{
		Title: "Open issue", Status: finding.StatusOpen, Severity: finding.SeverityMedium,
		FactKeys: []string{factKey}, AssetIDs: []string{assetID},
		Evidence: []finding.EvidenceInput{{ID: "evidence:proof", ArtifactType: "note", Summary: "Proof note", Snapshot: "first"}},
	}, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatalf("create Finding: %v", err)
	}
	changed := append([]finding.EvidenceInput(nil), inputsForTest(created.Evidence)...)
	changed[0].Snapshot = "changed"
	_, err = service.Update(context.Background(), found.ID, created.ID, finding.Patch{Evidence: &changed}, finding.Origin{Kind: finding.OriginOperator})
	if !errors.Is(err, finding.ErrImmutableEvidence) {
		t.Fatalf("changed evidence error: %v", err)
	}
}

func inputsForTest(items []finding.Evidence) []finding.EvidenceInput {
	out := make([]finding.EvidenceInput, 0, len(items))
	for _, item := range items {
		out = append(out, finding.EvidenceInput{ID: item.ID, ArtifactType: item.ArtifactType, Summary: item.Summary, ArtifactRef: item.ArtifactRef, SHA256: item.SHA256, Size: item.Size, CapturedAt: item.CapturedAt, Snapshot: item.Snapshot, MediaType: item.MediaType})
	}
	return out
}

func TestFindingRejectsCTFProject(t *testing.T) {
	service, _, projects, found, _ := newFindingService(t)
	if err := func() error {
		converted, err := projects.ConvertKind(found.ID, project.KindCTFChallenge)
		_ = converted
		return err
	}(); err != nil {
		t.Fatalf("convert empty Project: %v", err)
	}
	_, err := service.Create(context.Background(), found.ID, finding.Input{Title: "Issue", Severity: finding.SeverityLow}, finding.Origin{Kind: finding.OriginOperator})
	if !errors.Is(err, finding.ErrInvalidProjectKind) {
		t.Fatalf("CTF create error: %v", err)
	}
}

func TestFindingStoresReproductionStepsAndReferences(t *testing.T) {
	service, _, _, found, _ := newFindingService(t)
	created, err := service.Create(context.Background(), found.ID, finding.Input{
		Title: "SQL injection", Severity: finding.SeverityHigh, ReproductionSteps: "1. Open login\n2. Submit marker",
		References: []string{"https://owasp.org/www-community/attacks/SQL_Injection"},
	}, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatalf("create Finding: %v", err)
	}
	if created.ReproductionSteps == "" || len(created.References) != 1 {
		t.Fatalf("created Finding = %#v", created)
	}
	loaded, err := service.Get(context.Background(), found.ID, created.ID)
	if err != nil {
		t.Fatalf("get Finding: %v", err)
	}
	if loaded.ReproductionSteps != created.ReproductionSteps || loaded.References[0] != created.References[0] {
		t.Fatalf("loaded Finding = %#v", loaded)
	}
	steps := "1. Updated step"
	references := []string{"https://example.com/remediation"}
	updated, err := service.Update(context.Background(), found.ID, created.ID, finding.Patch{ReproductionSteps: &steps, References: &references}, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatalf("update Finding: %v", err)
	}
	if updated.ReproductionSteps != steps || len(updated.References) != 1 || updated.References[0] != references[0] {
		t.Fatalf("updated Finding = %#v", updated)
	}
}
