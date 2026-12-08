// Package auditor scans the current Blackboard v2 state of one Project and
// returns read-only hints about stalled, unclaimed, or repetitive work. The
// Auditor never writes Blackboard records and never dispatches work; callers
// decide whether to surface a hint or act on it.
package auditor

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"pentest/internal/store"
)

const (
	// RuleObjectiveStalled reports an open objective whose attempts all ended
	// without success and with no attempt still open.
	RuleObjectiveStalled = "objective_stalled"
	// RuleObjectiveUnclaimed reports an open objective that no attempt has
	// tested for a long time.
	RuleObjectiveUnclaimed = "objective_unclaimed"
	// RuleAttemptRepetition reports attempts on one objective that repeat the
	// same summary text.
	RuleAttemptRepetition = "attempt_repetition"
	// RuleFactRevalidationDue reports a confirmed Fact that another current
	// conclusion contradicts. The conclusion may not keep guiding new work
	// until it is revalidated or demoted to tentative.
	RuleFactRevalidationDue = "fact_revalidation_due"

	stalledAfterTerminal = 3
	unclaimedAfter       = 30 * time.Minute
	repetitionThreshold  = 2
)

// Hint is one read-only observation about current work.
type Hint struct {
	Rule      string `json:"rule"`
	SourceID  string `json:"source_id"`
	Objective string `json:"objective"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
}

// Metrics are the measurable signals recorded by ADR 0044. They come from
// stored records, not from Runtime self-report.
type Metrics struct {
	ObjectivesOpen           int     `json:"objectives_open"`
	ObjectivesWithoutAttempt int     `json:"objectives_without_attempt"`
	AttemptsOpen             int     `json:"attempts_open"`
	TerminalAttempts         int     `json:"terminal_attempts"`
	UnsuccessfulTerminal     int     `json:"unsuccessful_terminal"`
	UnsuccessfulShare        float64 `json:"unsuccessful_share"`
	StalledObjectives        int     `json:"stalled_objectives"`
	RepeatedAttempts         int     `json:"repeated_attempts"`
}

// Report is one audit pass: derived hints plus the metrics that feed the
// scaffolding gates in ADR 0044.
type Report struct {
	Hints   []Hint  `json:"hints"`
	Metrics Metrics `json:"metrics"`
}

// Service reads current Blackboard state and derives hints.
type Service struct {
	db  *store.DB
	now func() time.Time
}

func NewService(db *store.DB) *Service {
	return &Service{db: db, now: time.Now}
}

// WithNow overrides the clock for deterministic scans.
func (s *Service) WithNow(now func() time.Time) *Service {
	s.now = now
	return s
}

type objectiveRow struct {
	key, status, updatedAt string
}

type attemptRow struct {
	key, status, summary string
}

type objectiveRecord struct {
	Status    string `json:"status"`
	Objective string `json:"objective"`
}

type attemptRecord struct {
	Status  string `json:"status"`
	Summary string `json:"summary"`
}

type factRecord struct {
	Summary    string `json:"summary"`
	Confidence string `json:"confidence"`
}

// Scan returns every current hint for one Project.
func (s *Service) Scan(ctx context.Context, projectID string) ([]Hint, error) {
	report, err := s.Report(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return report.Hints, nil
}

// Report returns the hints and metrics of one audit pass.
func (s *Service) Report(ctx context.Context, projectID string) (Report, error) {
	objectives, err := s.loadObjectives(ctx, projectID)
	if err != nil {
		return Report{}, err
	}
	attempts, err := s.loadAttempts(ctx, projectID)
	if err != nil {
		return Report{}, err
	}
	tests, err := s.loadTestRelations(ctx, projectID)
	if err != nil {
		return Report{}, err
	}
	byObjective := make(map[string][]attemptRow)
	for _, relation := range tests {
		if attempt, ok := attempts[relation[0]]; ok {
			byObjective[relation[1]] = append(byObjective[relation[1]], attempt)
		}
	}
	metrics := Metrics{}
	for _, attempt := range attempts {
		if attempt.status == "open" {
			metrics.AttemptsOpen++
			continue
		}
		metrics.TerminalAttempts++
		if attempt.status != "succeeded" {
			metrics.UnsuccessfulTerminal++
		}
	}
	if metrics.TerminalAttempts > 0 {
		metrics.UnsuccessfulShare = float64(metrics.UnsuccessfulTerminal) / float64(metrics.TerminalAttempts)
	}
	hints := make([]Hint, 0)
	for _, objective := range objectives {
		if objective.status != "open" {
			continue
		}
		metrics.ObjectivesOpen++
		list := byObjective[objective.key]
		sort.Slice(list, func(i, j int) bool { return list[i].key < list[j].key })
		if len(list) == 0 {
			metrics.ObjectivesWithoutAttempt++
		}
		stalled := s.stalledHints(objective, list)
		metrics.StalledObjectives += len(stalled)
		hints = append(hints, stalled...)
		hints = append(hints, s.unclaimedHints(objective, list)...)
		hints = append(hints, repetitionHints(objective, list)...)
		for _, keys := range repetitionGroups(list) {
			if len(keys) >= repetitionThreshold {
				metrics.RepeatedAttempts += len(keys)
			}
		}
	}
	sort.Slice(hints, func(i, j int) bool {
		if hints[i].Rule != hints[j].Rule {
			return hints[i].Rule < hints[j].Rule
		}
		return hints[i].SourceID < hints[j].SourceID
	})
	revalidation, err := s.revalidationHints(ctx, projectID)
	if err != nil {
		return Report{}, err
	}
	hints = append(hints, revalidation...)
	sort.Slice(hints, func(i, j int) bool {
		if hints[i].Rule != hints[j].Rule {
			return hints[i].Rule < hints[j].Rule
		}
		return hints[i].SourceID < hints[j].SourceID
	})
	return Report{Hints: hints, Metrics: metrics}, nil
}

// revalidationHints reports confirmed Facts that a current contradiction
// disputes. Such a Fact must be revalidated or demoted before it can guide
// new work; the hint names the disputed Fact so a resumed Runtime can act.
func (s *Service) revalidationHints(ctx context.Context, projectID string) ([]Hint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT fact.key, fact.record_json
		FROM blackboard_v2_records AS fact
		WHERE fact.project_id = ? AND fact.type = 'fact'
		  AND json_extract(fact.record_json, '$.confidence') = 'confirmed'
		  AND EXISTS(
			SELECT 1 FROM blackboard_v2_relationships AS dispute
			WHERE dispute.project_id = fact.project_id AND dispute.relation = 'contradicts'
			  AND (dispute.from_key = fact.key OR dispute.to_key = fact.key)
		  )
		ORDER BY fact.key ASC`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read disputed confirmed Facts for audit: %w", err)
	}
	defer rows.Close()
	hints := make([]Hint, 0)
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, fmt.Errorf("scan disputed confirmed Fact: %w", err)
		}
		var record factRecord
		if err := json.Unmarshal([]byte(raw), &record); err != nil {
			return nil, fmt.Errorf("decode disputed confirmed Fact %s: %w", key, err)
		}
		hints = append(hints, Hint{
			Rule:     RuleFactRevalidationDue,
			SourceID: key,
			Title:    fmt.Sprintf("Confirmed Fact %q has a current contradiction", key),
			Summary: fmt.Sprintf("Fact %q is confirmed but another current conclusion contradicts it. Revalidate it or demote it to tentative before it guides new work: %s",
				key, truncate(record.Summary, 160)),
		})
	}
	return hints, rows.Err()
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}

func (s *Service) stalledHints(objective objectiveRow, list []attemptRow) []Hint {
	terminal := make([]string, 0, len(list))
	open := 0
	for _, attempt := range list {
		switch attempt.status {
		case "open":
			open++
		case "succeeded":
			return nil
		case "failed", "blocked", "inconclusive":
			terminal = append(terminal, attempt.key)
		}
	}
	if open > 0 || len(terminal) < stalledAfterTerminal {
		return nil
	}
	return []Hint{{
		Rule:      RuleObjectiveStalled,
		SourceID:  fmt.Sprintf("auditor:%s:%s:%d", RuleObjectiveStalled, objective.key, len(list)),
		Objective: objective.key,
		Title:     fmt.Sprintf("Objective %q stalled after %d unsuccessful attempts", objective.key, len(terminal)),
		Summary: fmt.Sprintf("Attempts %s ended without success and none is open. Try a different angle, record why the objective is unreachable, or abandon it with an invalidating fact.",
			strings.Join(terminal, ", ")),
	}}
}

func (s *Service) unclaimedHints(objective objectiveRow, list []attemptRow) []Hint {
	if len(list) != 0 {
		return nil
	}
	updated, err := time.Parse(time.RFC3339Nano, objective.updatedAt)
	if err != nil {
		return nil
	}
	idle := s.now().Sub(updated)
	if idle < unclaimedAfter {
		return nil
	}
	return []Hint{{
		Rule:      RuleObjectiveUnclaimed,
		SourceID:  fmt.Sprintf("auditor:%s:%s", RuleObjectiveUnclaimed, objective.key),
		Objective: objective.key,
		Title:     fmt.Sprintf("Objective %q has no attempt", objective.key),
		Summary: fmt.Sprintf("The objective has stayed open for %s with no attempt testing it. Dispatch a step or record why it waits.",
			idle.Round(time.Minute)),
	}}
}

func repetitionGroups(list []attemptRow) map[string][]string {
	groups := make(map[string][]string)
	for _, attempt := range list {
		if attempt.status == "open" {
			continue
		}
		summary := normalize(attempt.summary)
		if summary == "" {
			continue
		}
		groups[summary] = append(groups[summary], attempt.key)
	}
	return groups
}

func repetitionHints(objective objectiveRow, list []attemptRow) []Hint {
	hints := make([]Hint, 0)
	for _, keys := range repetitionGroups(list) {
		if len(keys) < repetitionThreshold {
			continue
		}
		sort.Strings(keys)
		hints = append(hints, Hint{
			Rule:      RuleAttemptRepetition,
			SourceID:  fmt.Sprintf("auditor:%s:%s:%s", RuleAttemptRepetition, objective.key, strings.Join(keys, ",")),
			Objective: objective.key,
			Title:     fmt.Sprintf("Attempts %s report the same result", strings.Join(keys, ", ")),
			Summary:   "Repeated attempt summaries can hide a copied conclusion. Confirm the evidence or change the angle.",
		})
	}
	return hints
}

func normalize(summary string) string {
	return strings.ToLower(strings.Join(strings.Fields(summary), " "))
}

func (s *Service) loadObjectives(ctx context.Context, projectID string) ([]objectiveRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT key, record_json, updated_at
		FROM blackboard_v2_records
		WHERE project_id = ? AND type = 'objective'
		ORDER BY key ASC`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read objectives for audit: %w", err)
	}
	defer rows.Close()
	objectives := make([]objectiveRow, 0)
	for rows.Next() {
		var key, raw, updatedAt string
		if err := rows.Scan(&key, &raw, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan objective for audit: %w", err)
		}
		var record objectiveRecord
		if err := json.Unmarshal([]byte(raw), &record); err != nil {
			return nil, fmt.Errorf("decode objective %s for audit: %w", key, err)
		}
		objectives = append(objectives, objectiveRow{key: key, status: record.Status, updatedAt: updatedAt})
	}
	return objectives, rows.Err()
}

func (s *Service) loadAttempts(ctx context.Context, projectID string) (map[string]attemptRow, error) {
	attempts := make(map[string]attemptRow)
	rows, err := s.db.QueryContext(ctx, `
		SELECT key, record_json
		FROM blackboard_v2_records
		WHERE project_id = ? AND type = 'attempt'`, projectID)
	if err != nil {
		return nil, fmt.Errorf("read attempts for audit: %w", err)
	}
	if err := collectAttempts(rows, attempts); err != nil {
		return nil, err
	}
	// Terminal attempts leave Current Work for Semantic History, so their latest
	// recorded version is the only trace of the outcome.
	rows, err = s.db.QueryContext(ctx, `
		SELECT history.key, history.record_json
		FROM blackboard_v2_record_history AS history
		JOIN (
			SELECT key, MAX(version) AS version
			FROM blackboard_v2_record_history
			WHERE project_id = ? AND type = 'attempt'
			GROUP BY key
		) AS latest ON latest.key = history.key AND latest.version = history.version
		WHERE history.project_id = ? AND history.type = 'attempt'`, projectID, projectID)
	if err != nil {
		return nil, fmt.Errorf("read historical attempts for audit: %w", err)
	}
	if err := collectAttempts(rows, attempts); err != nil {
		return nil, err
	}
	return attempts, nil
}

func collectAttempts(rows *sql.Rows, attempts map[string]attemptRow) error {
	defer rows.Close()
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return fmt.Errorf("scan attempt for audit: %w", err)
		}
		if _, exists := attempts[key]; exists {
			continue
		}
		var record attemptRecord
		if err := json.Unmarshal([]byte(raw), &record); err != nil {
			return fmt.Errorf("decode attempt %s for audit: %w", key, err)
		}
		attempts[key] = attemptRow{key: key, status: record.Status, summary: record.Summary}
	}
	return rows.Err()
}

func (s *Service) loadTestRelations(ctx context.Context, projectID string) ([][2]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT from_key, to_key
		FROM blackboard_v2_relationships
		WHERE project_id = ? AND relation = 'tests'
		UNION
		SELECT from_key, to_key
		FROM blackboard_v2_relationship_history
		WHERE project_id = ? AND relation = 'tests'
		ORDER BY 1`, projectID, projectID)
	if err != nil {
		return nil, fmt.Errorf("read tested objectives for audit: %w", err)
	}
	defer rows.Close()
	relations := make([][2]string, 0)
	for rows.Next() {
		var from, to string
		if err := rows.Scan(&from, &to); err != nil {
			return nil, fmt.Errorf("scan tests relation for audit: %w", err)
		}
		relations = append(relations, [2]string{from, to})
	}
	return relations, rows.Err()
}
