package blackboardv2

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

type ChangeBatch struct {
	Schema         string
	IdempotencyKey string
	Changes        []Change
}

type Change struct {
	Op                  string
	Key                 string
	Version             int
	Type                string
	Record              any
	Clear               []string
	From                string
	Relation            string
	To                  string
	Reason              string
	Status              string
	Summary             string
	ResolutionSummary   string
	VerificationSummary string
	Replacement         string
	ReplacementVersion  int
	Replaced            string
	ReplacedVersion     int
	Source              string
	SourceVersion       int
	Canonical           string
	CanonicalVersion    int
	CanonicalRecord     any
}

type ChangeResult struct {
	Schema          string                 `json:"schema"`
	Revision        int                    `json:"revision"`
	Records         []RecordVersionTuple   `json:"records"`
	Relations       []RelationVersionTuple `json:"relations"`
	WorkingSnapshot WorkingSnapshot        `json:"working_snapshot"`
}

type RecordVersionTuple [2]any
type RelationVersionTuple [4]any

func (s *Service) Apply(ctx context.Context, projectID string, batch ChangeBatch) (ChangeResult, error) {
	return s.seedProjectBatch(ctx, projectID, batch)
}

func (s *Service) ApplyForContinuation(ctx context.Context, projectID, continuationID string, batch ChangeBatch) (ChangeResult, error) {
	return s.seedProjectBatch(ctx, projectID, batch)
}

func (s *Service) ApplyForOperator(ctx context.Context, projectID, actorID string, batch ChangeBatch) (ChangeResult, error) {
	return s.seedProjectBatch(ctx, projectID, batch)
}

func (s *Service) seedProjectBatch(ctx context.Context, projectID string, batch ChangeBatch) (ChangeResult, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ChangeResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureProjectState(ctx, tx, projectID); err != nil {
		return ChangeResult{}, err
	}
	revision, err := currentRevision(ctx, tx, projectID)
	if err != nil {
		return ChangeResult{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	records := map[string]int{}
	relations := map[string]RelationVersionTuple{}
	for _, change := range batch.Changes {
		var err error
		switch change.Op {
		case "create":
			revision, err = seedCreateRecord(ctx, tx, projectID, revision, change, now)
			if err == nil {
				records[change.Key] = 1
			}
		case "update":
			var version int
			revision, version, err = seedUpdateRecord(ctx, tx, projectID, revision, change, now)
			if err == nil {
				records[change.Key] = version
			}
		case "relate":
			var tuple RelationVersionTuple
			revision, tuple, err = seedRelate(ctx, tx, projectID, revision, change, now)
			if err == nil {
				relations[fmt.Sprintf("%s\x00%s\x00%s", change.From, change.Relation, change.To)] = tuple
			}
		case "transition":
			var version int
			revision, version, err = seedTransitionRecord(ctx, tx, projectID, revision, change, now)
			if err == nil && version != 0 {
				records[change.Key] = version
			}
		case "supersede":
			revision, err = seedSupersede(ctx, tx, projectID, revision, change, now)
		case "merge":
			revision, err = seedMerge(ctx, tx, projectID, revision, change, now)
		default:
			err = fmt.Errorf("legacy seed does not support op %q", change.Op)
		}
		if err != nil {
			return ChangeResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ChangeResult{}, err
	}
	return seedResult(revision, records, relations), nil
}

func seedCreateRecord(ctx context.Context, tx *sql.Tx, projectID string, revision int, change Change, now string) (int, error) {
	if _, err := loadCurrentRecordDirect(ctx, tx, projectID, change.Key); err == nil {
		return revision, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return revision, err
	}
	raw, err := seedRecordJSON(change.Type, change.Record)
	if err != nil {
		return revision, err
	}
	revision, err = incrementRevision(ctx, tx, projectID, revision)
	if err != nil {
		return revision, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO blackboard_v2_records(project_id,key,type,version,record_json,created_at,updated_at) VALUES(?,?,?,1,?,?,?)`, projectID, change.Key, change.Type, string(raw), now, now)
	return revision, err
}

func seedUpdateRecord(ctx context.Context, tx *sql.Tx, projectID string, revision int, change Change, now string) (int, int, error) {
	existing, err := loadCurrentRecordDirect(ctx, tx, projectID, change.Key)
	if err != nil {
		return revision, 0, err
	}
	currentRaw, err := json.Marshal(existing.record)
	if err != nil {
		return revision, 0, err
	}
	patchRaw, err := json.Marshal(change.Record)
	if err != nil {
		return revision, 0, err
	}
	var current, patch map[string]any
	if err := json.Unmarshal(currentRaw, &current); err != nil {
		return revision, 0, err
	}
	if err := json.Unmarshal(patchRaw, &patch); err != nil {
		return revision, 0, err
	}
	for key, value := range patch {
		current[key] = value
	}
	for _, key := range change.Clear {
		delete(current, key)
	}
	if change.Type == "finding" {
		severity, pending, scoreErr := scoreFindingCVSS(stringValue(current["cvss_version"]), stringValue(current["cvss_vector"]))
		if scoreErr == nil {
			current["severity"] = severity
			current["cvss_pending"] = pending
		}
	}
	nextRaw, err := json.Marshal(current)
	if err != nil {
		return revision, 0, err
	}
	revision, err = incrementRevision(ctx, tx, projectID, revision)
	if err != nil {
		return revision, 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_record_history(project_id,key,version,type,record_json,recorded_at) VALUES(?,?,?,?,?,?)`, projectID, change.Key, existing.version, existing.typ, string(currentRaw), now); err != nil {
		return revision, 0, err
	}
	version := existing.version + 1
	if _, err := tx.ExecContext(ctx, `UPDATE blackboard_v2_records SET version=?,record_json=?,updated_at=? WHERE project_id=? AND key=?`, version, string(nextRaw), now, projectID, change.Key); err != nil {
		return revision, 0, err
	}
	return revision, version, nil
}

func seedRelate(ctx context.Context, tx *sql.Tx, projectID string, revision int, change Change, now string) (int, RelationVersionTuple, error) {
	version := change.Version
	if version == 0 {
		version = 1
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM blackboard_v2_relationships WHERE project_id=? AND from_key=? AND relation=? AND to_key=?)`, projectID, change.From, change.Relation, change.To).Scan(&exists); err != nil {
		return revision, RelationVersionTuple{}, err
	}
	if exists == 0 {
		var err error
		revision, err = incrementRevision(ctx, tx, projectID, revision)
		if err != nil {
			return revision, RelationVersionTuple{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_relationships(project_id,from_key,relation,to_key,version,reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, projectID, change.From, change.Relation, change.To, version, change.Reason, now, now); err != nil {
			return revision, RelationVersionTuple{}, err
		}
	}
	return revision, RelationVersionTuple{change.From, change.Relation, change.To, version}, nil
}

func seedTransitionRecord(ctx context.Context, tx *sql.Tx, projectID string, revision int, change Change, now string) (int, int, error) {
	existing, err := loadCurrentRecordDirect(ctx, tx, projectID, change.Key)
	if err != nil {
		return revision, 0, err
	}
	record := existing.record
	record.Status = change.Status
	if change.Summary != "" {
		record.Summary = change.Summary
	}
	if change.ResolutionSummary != "" {
		record.ResolutionSummary = change.ResolutionSummary
	}
	if change.VerificationSummary != "" {
		record.VerificationSummary = change.VerificationSummary
	}
	if existing.typ == "finding" {
		severity, pending, scoreErr := scoreFindingCVSS(record.CVSSVersion, record.CVSSVector)
		if scoreErr == nil {
			record.Severity = severity
			record.CVSSPending = pending
		}
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return revision, 0, err
	}
	revision, err = incrementRevision(ctx, tx, projectID, revision)
	if err != nil {
		return revision, 0, err
	}
	terminal := isOneOf(change.Status, "resolved", "abandoned", "retired", "false_positive", "succeeded", "failed", "blocked", "inconclusive", "interrupted", "deprecated", "missing", "rejected")
	if existing.typ == "evidence" && change.Status == "missing" {
		terminal = false
	}
	if terminal {
		if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_record_history(project_id,key,version,type,record_json,recorded_at) VALUES(?,?,?,?,?,?)`, projectID, change.Key, existing.version+1, existing.typ, string(raw), now); err != nil {
			return revision, 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM blackboard_v2_records WHERE project_id=? AND key=?`, projectID, change.Key); err != nil {
			return revision, 0, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_relationship_history(project_id,from_key,relation,to_key,version,reason,recorded_at) SELECT project_id,from_key,relation,to_key,version,reason,? FROM blackboard_v2_relationships WHERE project_id=? AND (from_key=? OR to_key=?)`, now, projectID, change.Key, change.Key); err != nil {
			return revision, 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM blackboard_v2_relationships WHERE project_id=? AND (from_key=? OR to_key=?)`, projectID, change.Key, change.Key); err != nil {
			return revision, 0, err
		}
		return revision, 0, nil
	}
	version := existing.version + 1
	if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_record_history(project_id,key,version,type,record_json,recorded_at) VALUES(?,?,?,?,?,?)`, projectID, change.Key, existing.version, existing.typ, mustJSON(existing.record), now); err != nil {
		return revision, 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE blackboard_v2_records SET version=?,record_json=?,updated_at=? WHERE project_id=? AND key=?`, version, string(raw), now, projectID, change.Key); err != nil {
		return revision, 0, err
	}
	return revision, version, nil
}

func seedSupersede(ctx context.Context, tx *sql.Tx, projectID string, revision int, change Change, now string) (int, error) {
	replaced, err := loadCurrentRecordDirect(ctx, tx, projectID, change.Replaced)
	if err != nil {
		return revision, err
	}
	record := replaced.record
	if record.Status == "" {
		record.Status = "deprecated"
	} else {
		record.Status = "superseded"
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return revision, err
	}
	revision, err = incrementRevision(ctx, tx, projectID, revision)
	if err != nil {
		return revision, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_record_history(project_id,key,version,type,record_json,recorded_at) VALUES(?,?,?,?,?,?)`, projectID, change.Replaced, replaced.version+1, replaced.typ, string(raw), now); err != nil {
		return revision, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM blackboard_v2_records WHERE project_id=? AND key=?`, projectID, change.Replaced); err != nil {
		return revision, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO blackboard_v2_key_redirects(project_id,source_key,canonical_key,created_at) VALUES(?,?,?,?)`, projectID, change.Replaced, change.Replacement, now); err != nil {
		return revision, err
	}
	return revision, nil
}

func seedRecordJSON(recordType string, value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if recordType != "finding" {
		return raw, nil
	}
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil {
		return nil, err
	}
	severity, pending, err := scoreFindingCVSS(stringValue(record["cvss_version"]), stringValue(record["cvss_vector"]))
	if err != nil {
		return nil, err
	}
	record["severity"] = severity
	record["cvss_pending"] = pending
	return json.Marshal(record)
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func seedMerge(ctx context.Context, tx *sql.Tx, projectID string, revision int, change Change, now string) (int, error) {
	source, err := loadCurrentRecordDirect(ctx, tx, projectID, change.Source)
	if err != nil {
		return revision, err
	}
	if _, err := loadCurrentRecordDirect(ctx, tx, projectID, change.Canonical); err != nil {
		return revision, err
	}
	revision, err = incrementRevision(ctx, tx, projectID, revision)
	if err != nil {
		return revision, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO blackboard_v2_record_history(project_id,key,version,type,record_json,recorded_at) VALUES(?,?,?,?,?,?)`, projectID, change.Source, source.version, source.typ, mustJSON(source.record), now); err != nil {
		return revision, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM blackboard_v2_records WHERE project_id=? AND key=?`, projectID, change.Source); err != nil {
		return revision, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO blackboard_v2_key_redirects(project_id,source_key,canonical_key,created_at) VALUES(?,?,?,?)`, projectID, change.Source, change.Canonical, now); err != nil {
		return revision, err
	}
	return revision, nil
}

func mustJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func seedResult(revision int, records map[string]int, relations map[string]RelationVersionTuple) ChangeResult {
	keys := make([]string, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	recordTuples := make([]RecordVersionTuple, 0, len(keys))
	for _, key := range keys {
		recordTuples = append(recordTuples, RecordVersionTuple{key, records[key]})
	}
	relationKeys := make([]string, 0, len(relations))
	for key := range relations {
		relationKeys = append(relationKeys, key)
	}
	sort.Strings(relationKeys)
	relationTuples := make([]RelationVersionTuple, 0, len(relationKeys))
	for _, key := range relationKeys {
		relationTuples = append(relationTuples, relations[key])
	}
	return ChangeResult{Schema: "semantic-change-result/v2", Revision: revision, Records: recordTuples, Relations: relationTuples, WorkingSnapshot: WorkingSnapshot{Path: workingPath, Revision: revision}}
}
