package blackboardv2

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type CTFSolvedState struct {
	Solved        bool     `json:"solved"`
	VerifiedFlags []string `json:"verified_flags"`
}

func (s *Service) CTFSolvedState(ctx context.Context, projectID string) (CTFSolvedState, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CTFSolvedState{}, fmt.Errorf("begin CTF solved-state read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := ensureCTFProject(ctx, tx, projectID, "project"); err != nil {
		return CTFSolvedState{}, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT key FROM blackboard_v2_records
		WHERE project_id = ? AND type = 'solution'
		  AND json_extract(record_json, '$.status') = 'verified'
		  AND json_extract(record_json, '$.kind') = 'flag'
		ORDER BY key ASC`, projectID)
	if err != nil {
		return CTFSolvedState{}, fmt.Errorf("read verified flag Solutions: %w", err)
	}
	defer rows.Close()
	flags := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return CTFSolvedState{}, fmt.Errorf("scan verified flag Solution: %w", err)
		}
		flags = append(flags, key)
	}
	if err := rows.Err(); err != nil {
		return CTFSolvedState{}, fmt.Errorf("iterate verified flag Solutions: %w", err)
	}
	return CTFSolvedState{Solved: len(flags) > 0, VerifiedFlags: flags}, nil
}

func validateSolutionRecord(record SolutionRecord, path string) error {
	if !isOneOf(record.Status, "candidate", "verified", "rejected", "superseded") {
		return semanticError("semantic_validation", "Solution status must be candidate or verified", path+".status", nil)
	}
	if !isOneOf(record.Kind, "answer", "flag", "procedure") {
		return semanticError("semantic_validation", "Solution kind must be answer, flag, or procedure", path+".kind", nil)
	}
	if err := validateSemanticText(record.Summary, path+".summary"); err != nil {
		return err
	}
	if record.Value != "" && (!utf8.ValidString(record.Value) || record.Value != strings.TrimSpace(record.Value)) {
		return semanticError("semantic_validation", "Solution value must be valid UTF-8 without surrounding whitespace", path+".value", nil)
	}
	if record.VerificationSummary != "" {
		if err := validateConciseText(record.VerificationSummary, path+".verification_summary"); err != nil {
			return err
		}
	}
	if record.Status == "verified" {
		if isOneOf(record.Kind, "answer", "flag") && record.Value == "" {
			return semanticError("semantic_validation", "verified answer or flag Solution requires value", path+".value", nil)
		}
		if record.VerificationSummary == "" {
			return semanticError("semantic_validation", "verified Solution requires verification_summary", path+".verification_summary", nil)
		}
	}
	return nil
}

func recordFromSolution(record SolutionRecord) Record {
	return Record{Status: record.Status, Kind: record.Kind, Summary: record.Summary, Value: record.Value, VerificationSummary: record.VerificationSummary}
}

func (record Record) solutionRecord() SolutionRecord {
	return SolutionRecord{Status: record.Status, Kind: record.Kind, Summary: record.Summary, Value: record.Value, VerificationSummary: record.VerificationSummary}
}

func validateAllVerifiedSolutions(ctx context.Context, tx *sql.Tx, projectID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT key,record_json FROM blackboard_v2_records WHERE project_id=? AND type='solution' ORDER BY key`, projectID)
	if err != nil {
		return fmt.Errorf("read current Solutions for report validation: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return fmt.Errorf("scan current Solution: %w", err)
		}
		var record SolutionRecord
		if err := decodeJSON([]byte(raw), &record); err != nil {
			return fmt.Errorf("decode current Solution: %w", err)
		}
		if !isOneOf(record.Status, "candidate", "verified") {
			return semanticError("semantic_validation", "terminal Solution remained in current Project Knowledge", key, nil)
		}
		if err := validateSolutionRecord(record, key); err != nil {
			return err
		}
	}
	return rows.Err()
}

func ensureCTFProject(ctx context.Context, tx *sql.Tx, projectID, path string) error {
	var kind string
	if err := tx.QueryRowContext(ctx, `SELECT kind FROM projects WHERE id = ?`, projectID).Scan(&kind); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return semanticError("not_found", "Project was not found", path, nil)
		}
		return fmt.Errorf("read Solution Project kind: %w", err)
	}
	if kind != "ctf_challenge" {
		return semanticError("project_kind_mismatch", "Solutions require a CTF Challenge Project", path, nil)
	}
	return nil
}
