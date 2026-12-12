package blackboardv2

import (
	"context"
	"database/sql"
	"fmt"
)

func (s *Service) SessionRuntimeSnapshot(ctx context.Context, sessionID string) (RuntimeSnapshot, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return RuntimeSnapshot{}, fmt.Errorf("begin Session Blackboard snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	return s.sessionRuntimeSnapshotTx(ctx, tx, sessionID)
}

func (s *Service) SessionRuntimeSnapshotProjection(ctx context.Context, sessionID string) (RuntimeSnapshotProjection, error) {
	snapshot, err := s.SessionRuntimeSnapshot(ctx, sessionID)
	if err != nil {
		return RuntimeSnapshotProjection{}, err
	}
	return projectRuntimeSnapshot(snapshot)
}

func (s *Service) sessionRuntimeSnapshotTx(ctx context.Context, tx *sql.Tx, sessionID string) (RuntimeSnapshot, error) {
	if err := ensureSessionExists(ctx, tx, sessionID); err != nil {
		return RuntimeSnapshot{}, err
	}
	revision, err := sessionCurrentRevisionOrZero(ctx, tx, sessionID)
	if err != nil {
		return RuntimeSnapshot{}, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT key, type, version, record_json
		FROM blackboard_v2_session_records WHERE session_id=? ORDER BY key ASC`, sessionID)
	if err != nil {
		return RuntimeSnapshot{}, fmt.Errorf("read Session Blackboard snapshot records: %w", err)
	}
	defer rows.Close()
	entities := make(map[string]SnapshotEntity)
	objectives := make(map[string]SnapshotObjective)
	attempts := make(map[string]SnapshotAttempt)
	facts := make(map[string]SnapshotFact)
	for rows.Next() {
		var key, typ, raw string
		var version int
		if err := rows.Scan(&key, &typ, &version, &raw); err != nil {
			return RuntimeSnapshot{}, fmt.Errorf("scan Session Blackboard snapshot record: %w", err)
		}
		record, err := decodeStoredRecord(typ, raw)
		if err != nil {
			return RuntimeSnapshot{}, fmt.Errorf("decode Session Blackboard snapshot record: %w", err)
		}
		switch typ {
		case "entity":
			entity := record.entityRecord()
			entities[key] = SnapshotEntity{Version: version, Status: entity.Status, Kind: entity.Kind, Name: entity.Name, Locator: entity.Locator, Description: entity.Description, CredentialRef: entity.CredentialRef}
		case "objective":
			objective := record.objectiveRecord()
			objectives[key] = SnapshotObjective{Version: version, Status: objective.Status, Objective: objective.Objective}
		case "attempt":
			attempt := record.attemptRecord()
			attempts[key] = SnapshotAttempt{Version: version, Status: attempt.Status, Summary: attempt.Summary}
		case "fact":
			fact := record.factRecord()
			facts[key] = SnapshotFact{Version: version, Category: fact.Category, Summary: fact.Summary, Confidence: fact.Confidence}
		}
	}
	if err := rows.Err(); err != nil {
		return RuntimeSnapshot{}, fmt.Errorf("iterate Session Blackboard snapshot records: %w", err)
	}
	work := SnapshotWork{}
	if len(objectives) > 0 {
		work.Objectives = objectives
	}
	if len(attempts) > 0 {
		work.Attempts = attempts
	}
	knowledge := SnapshotKnowledge{}
	if len(entities) > 0 {
		knowledge.Entities = entities
	}
	if len(facts) > 0 {
		knowledge.Facts = facts
	}
	relations, err := loadSessionCurrentRelationships(ctx, tx, sessionID)
	if err != nil {
		return RuntimeSnapshot{}, err
	}
	return RuntimeSnapshot{Schema: snapshotSchema, Semantics: snapshotSemantics, Revision: revision, Work: work, Knowledge: knowledge, Relations: relations}, nil
}
