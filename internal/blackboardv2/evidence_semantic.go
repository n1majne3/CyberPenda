package blackboardv2

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

func (s *Service) applyRetainedEvidence(ctx context.Context, projectID, continuationID string, request RetainEvidenceRequest, requestHash, managedPath string, metadata retainedEvidenceMetadata, durablyReserved bool) (EvidenceRetentionResult, error) {
	operator, operatorRequest := operatorAuthorityFromContext(ctx)
	if !operatorRequest {
		return EvidenceRetentionResult{}, semanticError("authority_denied", "authenticated operator authority is required", "authorization", nil)
	}
	receiptKey := "retain-evidence-v2:" + continuationID + ":" + request.IdempotencyKey
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return EvidenceRetentionResult{}, fmt.Errorf("begin retained Evidence change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureProjectState(ctx, tx, projectID); err != nil {
		return EvidenceRetentionResult{}, err
	}
	if replay, ok, err := evidenceIdempotencyReplay(ctx, tx, projectID, continuationID, receiptKey, requestHash); err != nil {
		return EvidenceRetentionResult{}, err
	} else if ok {
		if err := tx.Commit(); err != nil {
			return EvidenceRetentionResult{}, fmt.Errorf("commit retained Evidence replay: %w", err)
		}
		return replay, nil
	}
	request, err = resolveRetainedEvidenceRedirectsTx(ctx, tx, projectID, request)
	if err != nil {
		return EvidenceRetentionResult{}, err
	}
	if durablyReserved {
		internalPath, err := plannedEvidenceInternalPath(projectID, metadata.sha256, filepath.Base(managedPath))
		if err != nil {
			return EvidenceRetentionResult{}, err
		}
		var payloadDigest, payloadState string
		var payloadSize int64
		err = tx.QueryRowContext(ctx, `SELECT sha256,size_bytes,state FROM blackboard_v2_evidence_payloads WHERE project_id=? AND managed_internal_path=?`, projectID, internalPath).Scan(&payloadDigest, &payloadSize, &payloadState)
		if errors.Is(err, sql.ErrNoRows) || payloadState == "gc" {
			return EvidenceRetentionResult{}, &Error{Code: "evidence_payload_gc_in_progress", Message: "Evidence payload cleanup is in progress", Path: "source_path", Retryable: true}
		}
		if err != nil {
			return EvidenceRetentionResult{}, fmt.Errorf("validate retained Evidence payload claim: %w", err)
		}
		if payloadDigest != metadata.sha256 || payloadSize != metadata.size {
			return EvidenceRetentionResult{}, semanticError("evidence_integrity_failed", "retained Evidence payload claim failed integrity validation", "source_path", nil)
		}
		var reservationCount int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM blackboard_v2_evidence_requests WHERE project_id=? AND continuation_id=? AND idempotency_key=? AND request_hash=? AND managed_internal_path=?`, projectID, continuationID, request.IdempotencyKey, requestHash, internalPath).Scan(&reservationCount); err != nil {
			return EvidenceRetentionResult{}, fmt.Errorf("validate retained Evidence reservation: %w", err)
		}
		if reservationCount != 1 {
			return EvidenceRetentionResult{}, &Error{Code: "evidence_reservation_changed", Message: "Evidence reservation changed during retention", Path: "idempotency_key", Retryable: true}
		}
	}
	record := EvidenceRecord{Status: "available", ArtifactType: request.ArtifactType, Summary: request.Summary, MediaType: request.MediaType, SourcePath: request.SourcePath, ManagedPath: managedPath, SHA256: metadata.sha256, Size: metadata.size, CapturedAt: request.CapturedAt}
	if err := validateEvidenceRecord(record, "record"); err != nil {
		return EvidenceRetentionResult{}, err
	}
	revision, err := currentRevision(ctx, tx, projectID)
	if err != nil {
		return EvidenceRetentionResult{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	version := 0
	changed := false
	existing, err := loadCurrentRecord(ctx, tx, projectID, request.Key)
	if errors.Is(err, sql.ErrNoRows) {
		if request.Version != 0 {
			return EvidenceRetentionResult{}, semanticError("not_found", fmt.Sprintf("%s was not found", request.Key), "key", map[string]any{"key": request.Key})
		}
		if used, err := historicalKeyExists(ctx, tx, projectID, request.Key); err != nil {
			return EvidenceRetentionResult{}, err
		} else if used {
			return EvidenceRetentionResult{}, semanticError("key_conflict", fmt.Sprintf("%s already exists in Semantic History", request.Key), "key", map[string]any{"key": request.Key})
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return EvidenceRetentionResult{}, err
		}
		revision, err = incrementRevision(ctx, tx, projectID, revision)
		if err != nil {
			return EvidenceRetentionResult{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_records(project_id,key,type,version,record_json,created_at,updated_at) VALUES(?,?,'evidence',1,?,?,?)`, projectID, request.Key, string(raw), now, now); err != nil {
			return EvidenceRetentionResult{}, fmt.Errorf("store Blackboard v2 Evidence: %w", err)
		}
		version, changed = 1, true
	} else {
		if err != nil {
			return EvidenceRetentionResult{}, err
		}
		if existing.typ != "evidence" {
			return EvidenceRetentionResult{}, semanticError("key_conflict", fmt.Sprintf("%s already exists", request.Key), "key", map[string]any{"key": request.Key})
		}
		if request.Version == 0 {
			return EvidenceRetentionResult{}, semanticError("semantic_validation", "current Evidence version is required for replacement", "version", nil)
		}
		if request.Version != existing.version {
			return EvidenceRetentionResult{}, semanticError("version_conflict", fmt.Sprintf("%s changed", request.Key), "version", map[string]any{"key": request.Key, "expected_version": float64(request.Version), "current_version": float64(existing.version), "next_action": "read_current_record"})
		}
		version = existing.version
		if !evidenceEqual(existing.record.evidenceRecord(), record) {
			historyJSON, err := json.Marshal(existing.record)
			if err != nil {
				return EvidenceRetentionResult{}, fmt.Errorf("encode prior Evidence record: %w", err)
			}
			nextJSON, err := json.Marshal(record)
			if err != nil {
				return EvidenceRetentionResult{}, fmt.Errorf("encode retained Evidence record: %w", err)
			}
			revision, err = incrementRevision(ctx, tx, projectID, revision)
			if err != nil {
				return EvidenceRetentionResult{}, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_record_history(project_id,key,version,type,record_json,recorded_at) VALUES(?,?,?,'evidence',?,?)`, projectID, existing.key, existing.version, string(historyJSON), now); err != nil {
				return EvidenceRetentionResult{}, fmt.Errorf("store prior Evidence record: %w", err)
			}
			version = existing.version + 1
			if _, err := tx.ExecContext(ctx, `UPDATE blackboard_v2_records SET version=?,record_json=?,updated_at=? WHERE project_id=? AND key=?`, version, string(nextJSON), now, projectID, existing.key); err != nil {
				return EvidenceRetentionResult{}, fmt.Errorf("replace Evidence record: %w", err)
			}
			changed = true
		}
	}
	for index, link := range request.Links {
		target, err := loadCurrentRecord(ctx, tx, projectID, link[1])
		if errors.Is(err, sql.ErrNoRows) {
			return EvidenceRetentionResult{}, semanticError("not_found", fmt.Sprintf("%s was not found", link[1]), fmt.Sprintf("links[%d][1]", index), map[string]any{"key": link[1]})
		}
		if err != nil {
			return EvidenceRetentionResult{}, err
		}
		if err := validateRelationshipEndpoint(link[0], "evidence", target.typ, fmt.Sprintf("links[%d][0]", index)); err != nil {
			return EvidenceRetentionResult{}, err
		}
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM blackboard_v2_relationships WHERE project_id=? AND from_key=? AND relation=? AND to_key=?)`, projectID, request.Key, link[0], link[1]).Scan(&exists); err != nil {
			return EvidenceRetentionResult{}, fmt.Errorf("read Evidence relationship: %w", err)
		}
		if exists == 0 {
			revision, err = incrementRevision(ctx, tx, projectID, revision)
			if err != nil {
				return EvidenceRetentionResult{}, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_relationships(project_id,from_key,relation,to_key,version,reason,created_at,updated_at) VALUES(?,?,?,?,1,'',?,?)`, projectID, request.Key, link[0], link[1], now, now); err != nil {
				return EvidenceRetentionResult{}, fmt.Errorf("store Evidence relationship: %w", err)
			}
		}
	}
	if changed {
		if err := recordOperatorEvidenceOrigin(ctx, tx, projectID, request.Key, version, operator, request.SourcePath, now); err != nil {
			return EvidenceRetentionResult{}, err
		}
	}
	result := EvidenceRetentionResult{Schema: evidenceRetentionResultSchema, Revision: revision, Key: request.Key, Version: version}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return EvidenceRetentionResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_idempotency_receipts(project_id,idempotency_key,request_hash,result_json,created_at,continuation_id) VALUES(?,?,?,?,?,?)`, projectID, receiptKey, requestHash, string(resultJSON), now, continuationID); err != nil {
		return EvidenceRetentionResult{}, fmt.Errorf("store retained Evidence receipt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return EvidenceRetentionResult{}, fmt.Errorf("commit retained Evidence change: %w", err)
	}
	return result, nil
}

func evidenceIdempotencyReplay(ctx context.Context, tx *sql.Tx, projectID, continuationID, key, requestHash string) (EvidenceRetentionResult, bool, error) {
	var storedHash, raw, storedContinuationID string
	err := tx.QueryRowContext(ctx, `SELECT request_hash,result_json,continuation_id FROM blackboard_v2_idempotency_receipts WHERE project_id=? AND idempotency_key=?`, projectID, key).Scan(&storedHash, &raw, &storedContinuationID)
	if errors.Is(err, sql.ErrNoRows) {
		return EvidenceRetentionResult{}, false, nil
	}
	if err != nil {
		return EvidenceRetentionResult{}, false, fmt.Errorf("read Evidence idempotency receipt: %w", err)
	}
	if storedContinuationID != continuationID {
		return EvidenceRetentionResult{}, false, semanticError("authority_denied", "Evidence receipt belongs to another trusted origin", "idempotency_key", nil)
	}
	if storedHash != requestHash {
		return EvidenceRetentionResult{}, false, semanticError("idempotency_conflict", "idempotency key was already used with different semantics", "idempotency_key", map[string]any{"idempotency_key": key})
	}
	var result EvidenceRetentionResult
	if err := decodeJSON([]byte(raw), &result); err != nil {
		return EvidenceRetentionResult{}, false, fmt.Errorf("decode Evidence idempotency receipt: %w", err)
	}
	return result, true, nil
}

func historicalKeyExists(ctx context.Context, tx *sql.Tx, projectID, key string) (bool, error) {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM blackboard_v2_record_history WHERE project_id=? AND key=?)`, projectID, key).Scan(&exists); err != nil {
		return false, fmt.Errorf("read Semantic History key: %w", err)
	}
	return exists != 0, nil
}

func (s *Service) failEvidence(point EvidenceFailurePoint) error {
	if s.evidenceConfig.Failures == nil {
		return nil
	}
	return s.evidenceConfig.Failures.FailAfter(point)
}
