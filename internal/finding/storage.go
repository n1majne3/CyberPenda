package finding

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"
)

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func newID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(bytes[:])
}

type rowScanner interface {
	Scan(...any) error
}

const findingColumns = `id,project_id,title,source_key,source_snapshot_json,status,severity,category,summary,description,proof,proof_basis,counterevidence,impact,recommendation,reproduction_steps,references_json,cvss_version,cvss_vector,created_by_kind,created_by_actor_id,created_task_id,created_continuation_id,updated_by_kind,updated_by_actor_id,updated_task_id,updated_continuation_id,created_at,updated_at`

func parseFindingTime(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}

func scanFinding(row rowScanner) (Finding, error) {
	var item Finding
	var status, severity, proofBasis, createdKind, updatedKind, created, updated, referencesJSON, sourceSnapshotJSON string
	err := row.Scan(&item.ID, &item.ProjectID, &item.Title, &item.SourceKey, &sourceSnapshotJSON, &status, &severity, &item.Category, &item.Summary, &item.Description,
		&item.Proof, &proofBasis, &item.Counterevidence, &item.Impact, &item.Recommendation, &item.ReproductionSteps, &referencesJSON, &item.CVSSVersion, &item.CVSSVector,
		&createdKind, &item.CreatedByActorID, &item.CreatedTaskID, &item.CreatedContinuationID,
		&updatedKind, &item.UpdatedByActorID, &item.UpdatedTaskID, &item.UpdatedContinuationID,
		&created, &updated)
	if err != nil {
		return Finding{}, err
	}
	item.Status = Status(status)
	item.Severity = Severity(severity)
	item.ProofBasis = ProofBasis(proofBasis)
	item.CreatedByKind = OriginKind(createdKind)
	item.UpdatedByKind = OriginKind(updatedKind)
	if referencesJSON == "" {
		referencesJSON = "[]"
	}
	if err := json.Unmarshal([]byte(referencesJSON), &item.References); err != nil {
		return Finding{}, err
	}
	if sourceSnapshotJSON == "" {
		sourceSnapshotJSON = "{}"
	}
	if err := json.Unmarshal([]byte(sourceSnapshotJSON), &item.SourceSnapshot); err != nil {
		return Finding{}, err
	}
	if item.References == nil {
		item.References = []string{}
	}
	if item.CreatedAt, err = parseFindingTime(created); err != nil {
		return Finding{}, err
	}
	if item.UpdatedAt, err = parseFindingTime(updated); err != nil {
		return Finding{}, err
	}
	return item, nil
}

func readFindingRows(ctx context.Context, q queryer, projectID string) ([]Finding, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+findingColumns+` FROM project_findings WHERE project_id=? ORDER BY title,id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Finding{}
	for rows.Next() {
		item, err := scanFinding(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanFactAnchor(row rowScanner) (FactAnchor, error) {
	var anchor FactAnchor
	var created string
	err := row.Scan(&anchor.ProjectID, &anchor.FindingID, &anchor.FactKey, &anchor.Version, &anchor.Summary, &anchor.Body, &created)
	if err != nil {
		return FactAnchor{}, err
	}
	if anchor.CreatedAt, err = parseFindingTime(created); err != nil {
		return FactAnchor{}, err
	}
	return anchor, nil
}

func scanAssetLink(row rowScanner) (AssetLink, error) {
	var link AssetLink
	var created string
	err := row.Scan(&link.ProjectID, &link.FindingID, &link.AssetID, &link.AssetType, &link.AssetValue, &created)
	if err != nil {
		return AssetLink{}, err
	}
	if link.CreatedAt, err = parseFindingTime(created); err != nil {
		return AssetLink{}, err
	}
	return link, nil
}

func scanEvidence(row rowScanner) (Evidence, error) {
	var item Evidence
	var created string
	err := row.Scan(&item.ProjectID, &item.FindingID, &item.ID, &item.ArtifactType, &item.Summary, &item.MediaType,
		&item.ArtifactRef, &item.SHA256, &item.Size, &item.CapturedAt, &item.Snapshot, &created)
	if err != nil {
		return Evidence{}, err
	}
	if item.CreatedAt, err = parseFindingTime(created); err != nil {
		return Evidence{}, err
	}
	return item, nil
}

func attachFindingChildren(ctx context.Context, q queryer, projectID string, items []Finding) ([]Finding, error) {
	facts := map[string][]FactAnchor{}
	rows, err := q.QueryContext(ctx, `SELECT project_id,finding_id,fact_key,fact_version,fact_summary,fact_body,created_at
		FROM project_finding_fact_anchors WHERE project_id=? ORDER BY fact_key`, projectID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		anchor, scanErr := scanFactAnchor(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		facts[anchor.FindingID] = append(facts[anchor.FindingID], anchor)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	assets := map[string][]AssetLink{}
	rows, err = q.QueryContext(ctx, `SELECT project_id,finding_id,asset_id,asset_type,asset_value,created_at
		FROM project_finding_assets WHERE project_id=? ORDER BY asset_value,asset_id`, projectID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		link, scanErr := scanAssetLink(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		assets[link.FindingID] = append(assets[link.FindingID], link)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	evidence := map[string][]Evidence{}
	rows, err = q.QueryContext(ctx, `SELECT project_id,finding_id,evidence_id,artifact_type,summary,media_type,artifact_ref,sha256,size,captured_at,snapshot,created_at
		FROM project_finding_evidence WHERE project_id=? ORDER BY evidence_id`, projectID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		item, scanErr := scanEvidence(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		evidence[item.FindingID] = append(evidence[item.FindingID], item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	for index := range items {
		items[index].FactAnchors = facts[items[index].ID]
		if items[index].FactAnchors == nil {
			items[index].FactAnchors = []FactAnchor{}
		}
		items[index].Assets = assets[items[index].ID]
		if items[index].Assets == nil {
			items[index].Assets = []AssetLink{}
		}
		items[index].Evidence = evidence[items[index].ID]
		if items[index].Evidence == nil {
			items[index].Evidence = []Evidence{}
		}
	}
	return items, nil
}

func readFinding(ctx context.Context, q queryer, projectID, findingID string) (Finding, error) {
	item, err := scanFinding(q.QueryRowContext(ctx, `SELECT `+findingColumns+` FROM project_findings WHERE project_id=? AND id=?`, projectID, findingID))
	if err != nil {
		return Finding{}, err
	}
	items, err := attachFindingChildren(ctx, q, projectID, []Finding{item})
	if err != nil {
		return Finding{}, err
	}
	return items[0], nil
}

func insertFindingTx(ctx context.Context, tx executor, item Finding) error {
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	referencesJSON, err := json.Marshal(item.References)
	if err != nil {
		return err
	}
	sourceSnapshotJSON, err := json.Marshal(item.SourceSnapshot)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO project_findings
		(id,project_id,title,source_key,source_snapshot_json,status,severity,category,summary,description,proof,proof_basis,counterevidence,impact,recommendation,reproduction_steps,references_json,cvss_version,cvss_vector,
		 created_by_kind,created_by_actor_id,created_task_id,created_continuation_id,
		 updated_by_kind,updated_by_actor_id,updated_task_id,updated_continuation_id,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		item.ID, item.ProjectID, item.Title, item.SourceKey, string(sourceSnapshotJSON), string(item.Status), string(item.Severity), item.Category, item.Summary, item.Description,
		item.Proof, string(item.ProofBasis), item.Counterevidence, item.Impact, item.Recommendation, item.ReproductionSteps, string(referencesJSON), item.CVSSVersion, item.CVSSVector,
		string(item.CreatedByKind), item.CreatedByActorID, item.CreatedTaskID, item.CreatedContinuationID,
		string(item.UpdatedByKind), item.UpdatedByActorID, item.UpdatedTaskID, item.UpdatedContinuationID,
		stamp(item.CreatedAt), stamp(item.UpdatedAt))
	return err
}

func updateFindingTx(ctx context.Context, tx executor, item Finding) error {
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	referencesJSON, err := json.Marshal(item.References)
	if err != nil {
		return err
	}
	sourceSnapshotJSON, err := json.Marshal(item.SourceSnapshot)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE project_findings SET title=?,source_key=?,source_snapshot_json=?,status=?,severity=?,category=?,summary=?,description=?,proof=?,proof_basis=?,counterevidence=?,impact=?,recommendation=?,reproduction_steps=?,references_json=?,cvss_version=?,cvss_vector=?,
		updated_by_kind=?,updated_by_actor_id=?,updated_task_id=?,updated_continuation_id=?,updated_at=? WHERE project_id=? AND id=?`,
		item.Title, item.SourceKey, string(sourceSnapshotJSON), string(item.Status), string(item.Severity), item.Category, item.Summary, item.Description,
		item.Proof, string(item.ProofBasis), item.Counterevidence, item.Impact, item.Recommendation, item.ReproductionSteps, string(referencesJSON), item.CVSSVersion, item.CVSSVector,
		string(item.UpdatedByKind), item.UpdatedByActorID, item.UpdatedTaskID, item.UpdatedContinuationID,
		stamp(item.UpdatedAt), item.ProjectID, item.ID)
	return err
}

func replaceFactAnchorsTx(ctx context.Context, tx executor, projectID, findingID string, anchors []FactAnchor) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_finding_fact_anchors WHERE project_id=? AND finding_id=?`, projectID, findingID); err != nil {
		return err
	}
	for _, anchor := range anchors {
		_, err := tx.ExecContext(ctx, `INSERT INTO project_finding_fact_anchors
			(project_id,finding_id,fact_key,fact_version,fact_summary,fact_body,created_at) VALUES(?,?,?,?,?,?,?)`,
			projectID, findingID, anchor.FactKey, anchor.Version, anchor.Summary, anchor.Body, anchor.CreatedAt.UTC().Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
	}
	return nil
}

func replaceAssetLinksTx(ctx context.Context, tx executor, projectID, findingID string, links []AssetLink) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_finding_assets WHERE project_id=? AND finding_id=?`, projectID, findingID); err != nil {
		return err
	}
	for _, link := range links {
		_, err := tx.ExecContext(ctx, `INSERT INTO project_finding_assets
			(project_id,finding_id,asset_id,asset_type,asset_value,created_at) VALUES(?,?,?,?,?,?)`,
			projectID, findingID, link.AssetID, link.AssetType, link.AssetValue, link.CreatedAt.UTC().Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
	}
	return nil
}

func replaceEvidenceTx(ctx context.Context, tx executor, projectID, findingID string, items []Evidence) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_finding_evidence WHERE project_id=? AND finding_id=?`, projectID, findingID); err != nil {
		return err
	}
	for _, item := range items {
		_, err := tx.ExecContext(ctx, `INSERT INTO project_finding_evidence
			(project_id,finding_id,evidence_id,artifact_type,summary,media_type,artifact_ref,sha256,size,captured_at,snapshot,created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			projectID, findingID, item.ID, item.ArtifactType, item.Summary, item.MediaType, item.ArtifactRef, item.SHA256,
			item.Size, item.CapturedAt, item.Snapshot, item.CreatedAt.UTC().Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
	}
	return nil
}

func deleteFindingTx(ctx context.Context, tx executor, projectID, findingID string) error {
	for _, statement := range []string{
		`DELETE FROM project_finding_fact_anchors WHERE project_id=? AND finding_id=?`,
		`DELETE FROM project_finding_assets WHERE project_id=? AND finding_id=?`,
		`DELETE FROM project_finding_evidence WHERE project_id=? AND finding_id=?`,
		`DELETE FROM project_findings WHERE project_id=? AND id=?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, projectID, findingID); err != nil {
			return err
		}
	}
	return nil
}
