package orchestration

import (
	"context"
	"database/sql"
	"strings"

	"pentest/internal/asset"
	"pentest/internal/project"
	"pentest/internal/store"
)

type Service struct {
	db       *store.DB
	projects *project.Service
	assets   *asset.Service
}

func NewService(db *store.DB, projects *project.Service, assets *asset.Service) *Service {
	return &Service{db: db, projects: projects, assets: assets}
}

type RunInput struct {
	Objective string `json:"objective"`
}
type TaskInput struct {
	Title      string   `json:"title"`
	Spec       string   `json:"spec"`
	DependsOn  []string `json:"depends_on"`
	AssetIDs   []string `json:"asset_ids"`
	GateAction string   `json:"gate_action"`
}
type DispatchInput struct {
	TargetTaskID string `json:"target_task_id"`
	Note         string `json:"note"`
}

func clean(s string) string { return strings.TrimSpace(s) }
func (s *Service) project(ctx context.Context, projectID string) error {
	_, err := s.projects.Get(projectID)
	return err
}

func (s *Service) CreateRun(ctx context.Context, projectID string, input RunInput, actor Actor) (Run, error) {
	if err := s.project(ctx, projectID); err != nil {
		return Run{}, err
	}
	input.Objective = clean(input.Objective)
	if input.Objective == "" {
		return Run{}, ErrInvalidInput
	}
	t := now()
	x := Run{ID: newID(), ProjectID: projectID, Objective: input.Objective, Status: "open", CreatedByKind: actor.Kind, CreatedByActorID: actor.ActorID, CreatedTaskID: actor.TaskID, CreatedContinuationID: actor.ContinuationID, CreatedAt: t, UpdatedAt: t}
	_, err := s.db.ExecContext(ctx, `INSERT INTO orchestration_runs (`+runCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, x.ID, x.ProjectID, x.Objective, x.Status, x.CreatedByKind, x.CreatedByActorID, x.CreatedTaskID, x.CreatedContinuationID, x.CreatedAt, x.UpdatedAt, x.CompletedAt)
	return x, err
}

func (s *Service) ListRuns(ctx context.Context, projectID string) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+runCols+` FROM orchestration_runs WHERE project_id=? ORDER BY created_at`, projectID)
	if err != nil {
		return nil, err
	}
	return queryRows(rows, scanRun)
}
func (s *Service) GetRun(ctx context.Context, projectID, id string) (Run, error) {
	x, err := oneRun(ctx, s.db, id)
	if err != nil {
		return x, err
	}
	if x.ProjectID != projectID {
		return Run{}, ErrNotFound
	}
	return x, nil
}

func (s *Service) SetRunStatus(ctx context.Context, projectID, id, status string) (Run, error) {
	if status != "open" && status != "paused" && status != "completed" && status != "canceled" {
		return Run{}, ErrInvalidInput
	}
	x, err := s.GetRun(ctx, projectID, id)
	if err != nil {
		return x, err
	}
	t := now()
	done := ""
	if status == "completed" || status == "canceled" {
		done = t
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE orchestration_runs SET status=?,updated_at=?,completed_at=? WHERE id=?`, status, t, done, id); err != nil {
		return x, err
	}
	return s.GetRun(ctx, projectID, id)
}

func (s *Service) CreateTask(ctx context.Context, projectID, runID string, input TaskInput, actor Actor) (Task, error) {
	run, err := s.GetRun(ctx, projectID, runID)
	if err != nil {
		return Task{}, err
	}
	if run.Status != "open" {
		return Task{}, ErrConflict
	}
	input.Title = clean(input.Title)
	input.Spec = clean(input.Spec)
	input.GateAction = clean(input.GateAction)
	if input.GateAction == "" {
		input.GateAction = "test"
	}
	if input.Title == "" || len(input.AssetIDs) > 100 || len(input.DependsOn) > 100 {
		return Task{}, ErrInvalidInput
	}
	seen := map[string]bool{}
	for _, id := range input.DependsOn {
		id = clean(id)
		if id == "" || seen[id] {
			return Task{}, ErrInvalidInput
		}
		seen[id] = true
		dep, err := oneTask(ctx, s.db, id)
		if err != nil {
			return Task{}, err
		}
		if dep.RunID != runID {
			return Task{}, ErrInvalidInput
		}
	}
	seen = map[string]bool{}
	for _, id := range input.AssetIDs {
		id = clean(id)
		if id == "" || seen[id] {
			return Task{}, ErrInvalidInput
		}
		seen[id] = true
		if _, _, err := s.assetScope(ctx, projectID, id); err != nil {
			return Task{}, err
		}
	}
	t := now()
	x := Task{ID: newID(), ProjectID: projectID, RunID: runID, Title: input.Title, Spec: input.Spec, Status: "ready", DependsOn: input.DependsOn, AssetIDs: input.AssetIDs, GateAction: input.GateAction, CreatedByKind: actor.Kind, CreatedByActorID: actor.ActorID, CreatedTaskID: actor.TaskID, CreatedContinuationID: actor.ContinuationID, CreatedAt: t, UpdatedAt: t}
	_, err = s.db.ExecContext(ctx, `INSERT INTO orchestration_tasks (`+taskCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, x.ID, x.ProjectID, x.RunID, x.Title, x.Spec, x.Status, stringsJSON(x.DependsOn), stringsJSON(x.AssetIDs), x.GateAction, x.ResultSummary, x.CreatedByKind, x.CreatedByActorID, x.CreatedTaskID, x.CreatedContinuationID, x.CreatedAt, x.UpdatedAt, x.CompletedAt)
	return x, err
}

func (s *Service) GetTask(ctx context.Context, projectID, id string) (Task, error) {
	x, err := oneTask(ctx, s.db, id)
	if err != nil {
		return x, err
	}
	if x.ProjectID != projectID {
		return Task{}, ErrNotFound
	}
	return x, nil
}
func (s *Service) ListTasks(ctx context.Context, projectID, runID string, readyOnly bool) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskCols+` FROM orchestration_tasks WHERE project_id=? AND run_id=? ORDER BY created_at`, projectID, runID)
	if err != nil {
		return nil, err
	}
	tasks, err := queryRows(rows, scanTask)
	if err != nil || !readyOnly {
		return tasks, err
	}
	byID := map[string]Task{}
	for _, x := range tasks {
		byID[x.ID] = x
	}
	out := []Task{}
	for _, x := range tasks {
		if x.Status != "ready" {
			continue
		}
		ready := true
		for _, dep := range x.DependsOn {
			if byID[dep].Status != "succeeded" {
				ready = false
				break
			}
		}
		if ready {
			out = append(out, x)
		}
	}
	return out, nil
}
func (s *Service) SetTaskStatus(ctx context.Context, projectID, id, status string) (Task, error) {
	if status != "ready" && status != "in_progress" && status != "succeeded" && status != "failed" && status != "canceled" {
		return Task{}, ErrInvalidInput
	}
	x, err := s.GetTask(ctx, projectID, id)
	if err != nil {
		return x, err
	}
	t := now()
	done := ""
	if status == "succeeded" || status == "failed" || status == "canceled" {
		done = t
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE orchestration_tasks SET status=?,updated_at=?,completed_at=? WHERE id=?`, status, t, done, id); err != nil {
		return x, err
	}
	if status == "succeeded" || status == "failed" || status == "canceled" {
		if _, err = tx.ExecContext(ctx, `UPDATE orchestration_dispatches SET status=?,settled_at=?,updated_at=? WHERE task_id=? AND status IN ('assigned','in_progress')`, status, t, t, id); err != nil {
			return x, err
		}
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return s.GetTask(ctx, projectID, id)
}

func (s *Service) CreateDispatch(ctx context.Context, projectID, taskID string, input DispatchInput, actor Actor) (Dispatch, error) {
	ot, err := s.GetTask(ctx, projectID, taskID)
	if err != nil {
		return Dispatch{}, err
	}
	if ot.Status != "ready" {
		return Dispatch{}, ErrConflict
	}
	input.TargetTaskID = clean(input.TargetTaskID)
	if input.TargetTaskID == "" {
		return Dispatch{}, ErrInvalidInput
	}
	var targetProject string
	err = s.db.QueryRowContext(ctx, `SELECT project_id FROM tasks WHERE id=? AND deleted_at=''`, input.TargetTaskID).Scan(&targetProject)
	if err == sql.ErrNoRows {
		return Dispatch{}, ErrNotFound
	}
	if err != nil {
		return Dispatch{}, err
	}
	if targetProject != projectID {
		return Dispatch{}, ErrInvalidInput
	}
	for _, dependencyID := range ot.DependsOn {
		dependency, err := oneTask(ctx, s.db, dependencyID)
		if err != nil {
			return Dispatch{}, err
		}
		if dependency.Status != "succeeded" {
			return Dispatch{}, ErrConflict
		}
	}
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orchestration_dispatches WHERE task_id=? AND status IN ('assigned','in_progress')`, ot.ID).Scan(&active); err != nil {
		return Dispatch{}, err
	}
	if active != 0 {
		return Dispatch{}, ErrConflict
	}
	if err := s.validateTaskGates(ctx, ot); err != nil {
		return Dispatch{}, err
	}
	t := now()
	x := Dispatch{ID: newID(), ProjectID: projectID, RunID: ot.RunID, TaskID: ot.ID, TargetTaskID: input.TargetTaskID, Status: "assigned", Note: clean(input.Note), CreatedByKind: actor.Kind, CreatedByActorID: actor.ActorID, CreatedTaskID: actor.TaskID, CreatedContinuationID: actor.ContinuationID, CreatedAt: t, UpdatedAt: t}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO orchestration_dispatches (`+dispatchCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, x.ID, x.ProjectID, x.RunID, x.TaskID, x.TargetTaskID, x.Status, x.Note, x.CreatedByKind, x.CreatedByActorID, x.CreatedTaskID, x.CreatedContinuationID, x.CreatedAt, x.UpdatedAt, x.StartedAt, x.SettledAt); err != nil {
		return x, err
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return x, nil
}
func (s *Service) GetDispatch(ctx context.Context, projectID, id string) (Dispatch, error) {
	x, err := oneDispatch(ctx, s.db, id)
	if err != nil {
		return x, err
	}
	if x.ProjectID != projectID {
		return Dispatch{}, ErrNotFound
	}
	return x, nil
}
func (s *Service) ListDispatches(ctx context.Context, projectID string) ([]Dispatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+dispatchCols+` FROM orchestration_dispatches WHERE project_id=? ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	return queryRows(rows, scanDispatch)
}

func (s *Service) StartDispatch(ctx context.Context, projectID, id string) (Dispatch, error) {
	x, err := s.GetDispatch(ctx, projectID, id)
	if err != nil {
		return x, err
	}
	if x.Status != "assigned" {
		return x, ErrConflict
	}
	task, err := s.GetTask(ctx, projectID, x.TaskID)
	if err != nil {
		return x, err
	}
	if task.Status == "canceled" || task.Status == "failed" || task.Status == "succeeded" {
		return x, ErrConflict
	}
	if err := s.validateTaskGates(ctx, task); err != nil {
		return x, err
	}
	t := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE orchestration_dispatches SET status='in_progress',started_at=?,updated_at=? WHERE id=? AND status='assigned'`, t, t, id)
	if err != nil {
		return x, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return x, err
	}
	if changed == 0 {
		return x, ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE orchestration_tasks SET status='in_progress',updated_at=? WHERE id=?`, t, x.TaskID); err != nil {
		return x, err
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return s.GetDispatch(ctx, projectID, id)
}
func (s *Service) SettleDispatch(ctx context.Context, projectID, id, outcome, summary string) (Dispatch, error) {
	if outcome != "succeeded" && outcome != "failed" && outcome != "canceled" {
		return Dispatch{}, ErrInvalidInput
	}
	x, err := s.GetDispatch(ctx, projectID, id)
	if err != nil {
		return x, err
	}
	if x.Status == "succeeded" || x.Status == "failed" || x.Status == "canceled" {
		return x, ErrConflict
	}
	task, err := s.GetTask(ctx, projectID, x.TaskID)
	if err != nil {
		return x, err
	}
	if task.Status == "canceled" || task.Status == "failed" || task.Status == "succeeded" {
		return x, ErrConflict
	}
	t := now()
	taskStatus := "ready"
	done := ""
	if outcome == "succeeded" {
		taskStatus = "succeeded"
		done = t
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE orchestration_dispatches SET status=?,note=?,settled_at=?,updated_at=? WHERE id=? AND status IN ('assigned','in_progress')`, outcome, clean(summary), t, t, id)
	if err != nil {
		return x, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return x, err
	}
	if changed == 0 {
		return x, ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE orchestration_tasks SET status=?,result_summary=?,updated_at=?,completed_at=? WHERE id=?`, taskStatus, clean(summary), t, done, x.TaskID); err != nil {
		return x, err
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return s.GetDispatch(ctx, projectID, id)
}
