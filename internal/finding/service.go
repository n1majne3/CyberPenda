package finding

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"pentest/internal/project"
	"pentest/internal/store"
)

type Service struct {
	db       *store.DB
	projects *project.Service
}

func NewService(db *store.DB, projects *project.Service) *Service {
	return &Service{db: db, projects: projects}
}

func (s *Service) validateOrigin(ctx context.Context, projectID string, origin Origin) error {
	switch origin.Kind {
	case OriginOperator:
		if origin.TaskID != "" || origin.ContinuationID != "" {
			return ErrTrustedOrigin
		}
		return nil
	case OriginRuntime:
		var foundProjectID, foundTaskID string
		err := s.db.QueryRowContext(ctx, `SELECT tasks.project_id,task_continuations.task_id FROM task_continuations
			JOIN tasks ON tasks.id=task_continuations.task_id WHERE task_continuations.id=?`, origin.ContinuationID).Scan(&foundProjectID, &foundTaskID)
		if err != nil || foundProjectID != projectID || foundTaskID != origin.TaskID {
			return ErrTrustedOrigin
		}
		return nil
	default:
		return ErrTrustedOrigin
	}
}

func (s *Service) pentestProject(projectID string) (project.Project, error) {
	found, err := s.projects.Get(projectID)
	if err != nil {
		return project.Project{}, err
	}
	if found.Kind != project.KindPentest {
		return project.Project{}, ErrInvalidProjectKind
	}
	return found, nil
}

func stamp(t time.Time) time.Time { return t.UTC() }

func originFields(origin Origin) (OriginKind, string, string, string) {
	actor := origin.ActorID
	if actor == "" {
		actor = "local-operator"
		if origin.Kind == OriginRuntime {
			actor = "runtime"
		}
	}
	return origin.Kind, actor, origin.TaskID, origin.ContinuationID
}

func (s *Service) buildFactAnchors(ctx context.Context, tx *sql.Tx, projectID, findingID string, keys []string, now time.Time) ([]FactAnchor, error) {
	anchors := make([]FactAnchor, 0, len(keys))
	for _, key := range keys {
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT body_json FROM fgs_nodes WHERE board_kind='project' AND board_id=? AND node_key=?`, projectID, key).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrFactNotFound
		}
		if err != nil {
			return nil, err
		}
		var node struct {
			Type    string `json:"type"`
			Version int    `json:"version"`
			Summary string `json:"summary"`
			Body    string `json:"body"`
		}
		if err := json.Unmarshal([]byte(raw), &node); err != nil {
			return nil, err
		}
		if node.Type != "fact" {
			return nil, ErrFactNotFound
		}
		anchors = append(anchors, FactAnchor{
			ProjectID: projectID, FindingID: findingID, FactKey: key, Version: node.Version,
			Summary: node.Summary, Body: node.Body, CreatedAt: stamp(now),
		})
	}
	return anchors, nil
}

func (s *Service) buildAssetLinks(ctx context.Context, tx *sql.Tx, projectID, findingID string, ids []string, now time.Time) ([]AssetLink, error) {
	links := make([]AssetLink, 0, len(ids))
	for _, id := range ids {
		var kind, value string
		err := tx.QueryRowContext(ctx, `SELECT type,value FROM project_assets WHERE project_id=? AND id=?`, projectID, id).Scan(&kind, &value)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrAssetNotFound
		}
		if err != nil {
			return nil, err
		}
		links = append(links, AssetLink{
			ProjectID: projectID, FindingID: findingID, AssetID: id, AssetType: kind, AssetValue: value, CreatedAt: stamp(now),
		})
	}
	return links, nil
}

func evidenceRows(projectID, findingID string, inputs []EvidenceInput, now time.Time) []Evidence {
	items := make([]Evidence, 0, len(inputs))
	for _, input := range inputs {
		id := input.ID
		if id == "" {
			id = newID()
		}
		items = append(items, Evidence{
			ProjectID: projectID, FindingID: findingID, ID: id, ArtifactType: input.ArtifactType, Summary: input.Summary,
			MediaType: input.MediaType, ArtifactRef: input.ArtifactRef, SHA256: input.SHA256, Size: input.Size,
			CapturedAt: input.CapturedAt, Snapshot: input.Snapshot, CreatedAt: stamp(now),
		})
	}
	return items
}

func (s *Service) prepareWrite(ctx context.Context, projectID string, origin Origin) error {
	if _, err := s.pentestProject(projectID); err != nil {
		return err
	}
	return s.validateOrigin(ctx, projectID, origin)
}

func (s *Service) Create(ctx context.Context, projectID string, input Input, origin Origin) (Finding, error) {
	if err := s.prepareWrite(ctx, projectID, origin); err != nil {
		return Finding{}, err
	}
	input = normalizeInput(input)
	if err := validateKeys("fact", input.FactKeys); err != nil {
		return Finding{}, err
	}
	if err := validateKeys("asset", input.AssetIDs); err != nil {
		return Finding{}, err
	}
	if err := validateEvidenceInputs(input.Evidence); err != nil {
		return Finding{}, err
	}
	now := time.Now().UTC()
	kind, actor, taskID, continuationID := originFields(origin)
	item := Finding{
		ID: newID(), ProjectID: projectID, Title: input.Title, SourceKey: input.SourceKey, SourceSnapshot: input.SourceSnapshot, Status: input.Status, Severity: input.Severity,
		Category: input.Category, Summary: input.Summary, Description: input.Description, Proof: input.Proof,
		ProofBasis: input.ProofBasis, Counterevidence: input.Counterevidence,
		Impact: input.Impact, Recommendation: input.Recommendation, ReproductionSteps: input.ReproductionSteps, References: input.References,
		CVSSVersion: input.CVSSVersion, CVSSVector: input.CVSSVector,
		CreatedByKind: kind, CreatedByActorID: actor, CreatedTaskID: taskID, CreatedContinuationID: continuationID,
		UpdatedByKind: kind, UpdatedByActorID: actor, UpdatedTaskID: taskID, UpdatedContinuationID: continuationID,
		CreatedAt: stamp(now), UpdatedAt: stamp(now),
	}
	if err := validateFindingFields(item); err != nil {
		return Finding{}, err
	}
	if err := validateRuntimeProofBasis(item, origin); err != nil {
		return Finding{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Finding{}, err
	}
	defer tx.Rollback()
	anchors, err := s.buildFactAnchors(ctx, tx, projectID, item.ID, input.FactKeys, now)
	if err != nil {
		return Finding{}, err
	}
	links, err := s.buildAssetLinks(ctx, tx, projectID, item.ID, input.AssetIDs, now)
	if err != nil {
		return Finding{}, err
	}
	evidence := evidenceRows(projectID, item.ID, input.Evidence, now)
	if err := insertFindingTx(ctx, tx, item); err != nil {
		return Finding{}, fmt.Errorf("store Finding: %w", err)
	}
	if err := replaceFactAnchorsTx(ctx, tx, projectID, item.ID, anchors); err != nil {
		return Finding{}, err
	}
	if err := replaceAssetLinksTx(ctx, tx, projectID, item.ID, links); err != nil {
		return Finding{}, err
	}
	if err := replaceEvidenceTx(ctx, tx, projectID, item.ID, evidence); err != nil {
		return Finding{}, err
	}
	if err := tx.Commit(); err != nil {
		return Finding{}, err
	}
	return s.Get(ctx, projectID, item.ID)
}

func (s *Service) Get(ctx context.Context, projectID, findingID string) (Finding, error) {
	if _, err := s.projects.Get(projectID); err != nil {
		return Finding{}, err
	}
	item, err := readFinding(ctx, s.db, projectID, findingID)
	if errors.Is(err, sql.ErrNoRows) {
		return Finding{}, ErrNotFound
	}
	return item, err
}

func (s *Service) List(ctx context.Context, projectID string) ([]Finding, error) {
	if _, err := s.projects.Get(projectID); err != nil {
		return nil, err
	}
	items, err := readFindingRows(ctx, s.db, projectID)
	if err != nil {
		return nil, err
	}
	return attachFindingChildren(ctx, s.db, projectID, items)
}

func (s *Service) Count(ctx context.Context, projectID string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_findings WHERE project_id=?`, projectID).Scan(&count)
	return count, err
}

func (s *Service) Update(ctx context.Context, projectID, findingID string, patch Patch, origin Origin) (Finding, error) {
	if err := s.prepareWrite(ctx, projectID, origin); err != nil {
		return Finding{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Finding{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE project_findings SET updated_at=updated_at WHERE project_id=? AND id=?`, projectID, findingID); err != nil {
		return Finding{}, fmt.Errorf("lock Finding update: %w", err)
	}
	existing, err := readFinding(ctx, tx, projectID, findingID)
	if errors.Is(err, sql.ErrNoRows) {
		return Finding{}, ErrNotFound
	}
	if err != nil {
		return Finding{}, err
	}
	next := applyPatch(existing, patch)
	factKeys := keysFromAnchors(existing.FactAnchors)
	if patch.FactKeys != nil {
		factKeys = *patch.FactKeys
	}
	assetIDs := idsFromAssetLinks(existing.Assets)
	if patch.AssetIDs != nil {
		assetIDs = *patch.AssetIDs
	}
	evidenceInputs := inputsFromEvidence(existing.Evidence)
	if patch.Evidence != nil {
		evidenceInputs = *patch.Evidence
	}
	if err := validateKeys("fact", factKeys); err != nil {
		return Finding{}, err
	}
	if err := validateKeys("asset", assetIDs); err != nil {
		return Finding{}, err
	}
	if err := validateEvidenceInputs(evidenceInputs); err != nil {
		return Finding{}, err
	}
	if err := validateFindingFields(next); err != nil {
		return Finding{}, err
	}
	if next.Status != existing.Status || next.Proof != existing.Proof || patch.ProofBasis != nil {
		if err := validateRuntimeProofBasis(next, origin); err != nil {
			return Finding{}, err
		}
	}
	now := time.Now().UTC()
	kind, actor, taskID, continuationID := originFields(origin)
	next.UpdatedByKind, next.UpdatedByActorID, next.UpdatedTaskID, next.UpdatedContinuationID = kind, actor, taskID, continuationID
	next.UpdatedAt = stamp(now)
	existingEvidence := map[string]Evidence{}
	for _, item := range existing.Evidence {
		existingEvidence[item.ID] = item
	}
	for _, input := range evidenceInputs {
		if prior, ok := existingEvidence[input.ID]; ok && !evidenceInputEqual(prior, input) {
			return Finding{}, ErrImmutableEvidence
		}
	}
	anchors, err := s.buildFactAnchors(ctx, tx, projectID, findingID, factKeys, now)
	if err != nil {
		return Finding{}, err
	}
	links, err := s.buildAssetLinks(ctx, tx, projectID, findingID, assetIDs, now)
	if err != nil {
		return Finding{}, err
	}
	evidence := evidenceRows(projectID, findingID, evidenceInputs, now)
	for index, item := range evidence {
		if prior, ok := existingEvidence[item.ID]; ok {
			evidence[index].CreatedAt = prior.CreatedAt
		}
	}
	if err := updateFindingTx(ctx, tx, next); err != nil {
		return Finding{}, fmt.Errorf("store Finding update: %w", err)
	}
	if err := replaceFactAnchorsTx(ctx, tx, projectID, findingID, anchors); err != nil {
		return Finding{}, err
	}
	if err := replaceAssetLinksTx(ctx, tx, projectID, findingID, links); err != nil {
		return Finding{}, err
	}
	if err := replaceEvidenceTx(ctx, tx, projectID, findingID, evidence); err != nil {
		return Finding{}, err
	}
	if err := tx.Commit(); err != nil {
		return Finding{}, err
	}
	return s.Get(ctx, projectID, findingID)
}

func keysFromAnchors(anchors []FactAnchor) []string {
	keys := make([]string, 0, len(anchors))
	for _, anchor := range anchors {
		keys = append(keys, anchor.FactKey)
	}
	return keys
}

func idsFromAssetLinks(links []AssetLink) []string {
	ids := make([]string, 0, len(links))
	for _, link := range links {
		ids = append(ids, link.AssetID)
	}
	return ids
}

func inputsFromEvidence(items []Evidence) []EvidenceInput {
	inputs := make([]EvidenceInput, 0, len(items))
	for _, item := range items {
		inputs = append(inputs, EvidenceInput{
			ID: item.ID, ArtifactType: item.ArtifactType, Summary: item.Summary, MediaType: item.MediaType,
			ArtifactRef: item.ArtifactRef, SHA256: item.SHA256, Size: item.Size, CapturedAt: item.CapturedAt, Snapshot: item.Snapshot,
		})
	}
	return inputs
}

func (s *Service) Delete(ctx context.Context, projectID, findingID string, origin Origin) error {
	if err := s.prepareWrite(ctx, projectID, origin); err != nil {
		return err
	}
	if _, err := s.Get(ctx, projectID, findingID); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := deleteFindingTx(ctx, tx, projectID, findingID); err != nil {
		return err
	}
	return tx.Commit()
}
