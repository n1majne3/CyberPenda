package execution

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"pentest/internal/store"
)

type SupervisorProcess interface {
	Wait() error
}

type SupervisorLauncher interface {
	Launch(ctx context.Context, containerCLI, containerID, executionID string) (SupervisorProcess, error)
}

type DockerSupervisorLauncher struct{}

type dockerSupervisorProcess struct {
	cmd *exec.Cmd
}

func (p dockerSupervisorProcess) Wait() error { return p.cmd.Wait() }

type limitedBuffer struct {
	buf bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := 4096 - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = b.buf.Write(p[:remaining])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }

func (DockerSupervisorLauncher) Launch(ctx context.Context, containerCLI, containerID, executionID string) (SupervisorProcess, error) {
	containerCLI = selectExecutionContainerCLI(ctx, containerCLI, containerID, probeExecutionContainerCLI)
	args := []string{"exec", containerID, "pentestctl", "exec-supervise", "--id", executionID}
	cmd := exec.CommandContext(ctx, containerCLI, args...)
	var output limitedBuffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start sandbox execution supervisor: %w", err)
	}
	return dockerSupervisorProcess{cmd: cmd}, nil
}

func probeExecutionContainerCLI(ctx context.Context, containerCLI, containerID string) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, containerCLI, "inspect", "--format", "{{.Id}}", containerID)
	return cmd.Run() == nil
}

func selectExecutionContainerCLI(ctx context.Context, containerCLI, containerID string, probe func(context.Context, string, string) bool) string {
	containerCLI = strings.TrimSpace(containerCLI)
	if containerCLI == "" {
		containerCLI = "docker"
	}
	candidates := []string{containerCLI}
	for _, candidate := range []string{"docker", "podman"} {
		if candidate != containerCLI {
			candidates = append(candidates, candidate)
		}
	}
	for _, candidate := range candidates {
		if probe(ctx, candidate, containerID) {
			return candidate
		}
	}
	return containerCLI
}

type Service struct {
	lifecycleMu  sync.Mutex
	db           *store.DB
	containerCLI string
	launcher     SupervisorLauncher
	cleanupWait  time.Duration
	workerMu     sync.Mutex
	workers      map[string]struct{}
}

func NewService(db *store.DB, containerCLI string) *Service {
	return &Service{
		db:           db,
		containerCLI: containerCLI,
		launcher:     DockerSupervisorLauncher{},
		cleanupWait:  4 * time.Second,
		workers:      map[string]struct{}{},
	}
}

func (s *Service) SetLauncherForTest(launcher SupervisorLauncher) {
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	s.launcher = launcher
}

func (s *Service) SetCleanupWaitForTest(wait time.Duration) {
	s.cleanupWait = wait
}

func (s *Service) Create(ctx context.Context, ownerKind, ownerID, continuationID string, input CreateInput) (Record, error) {
	input.Command = strings.TrimSpace(input.Command)
	input.Cwd = strings.TrimSpace(input.Cwd)
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	if err := validateCreate(input); err != nil {
		return Record{}, err
	}
	if ownerKind != OwnerKindTask && ownerKind != OwnerKindSession {
		return Record{}, errInvalid("owner kind is invalid")
	}
	if strings.TrimSpace(continuationID) == "" {
		return Record{}, errInvalid("continuation_id is required")
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if existing, found, err := findByIdempotencyKey(ctx, s.db, ownerKind, ownerID, continuationID, input.IdempotencyKey); err != nil {
		return Record{}, err
	} else if found {
		return existing, nil
	}
	sealed, err := continuationSealed(ctx, s.db, ownerKind, ownerID, continuationID)
	if err != nil {
		return Record{}, err
	}
	if sealed {
		return Record{}, ErrConflict
	}
	runtime, err := s.continuationRuntime(ctx, ownerKind, ownerID, continuationID)
	if err != nil {
		return Record{}, err
	}
	if runtime.Runner != "sandbox" {
		return Record{}, errInvalid("execution handles require a Sandbox runner")
	}
	if runtime.ContainerID == "" {
		return Record{}, errInvalid("sandbox container is not ready")
	}
	now := nowUTC()
	record := Record{
		ID: newID(), OwnerKind: ownerKind, OwnerID: ownerID, ContinuationID: continuationID,
		Command: input.Command, Cwd: input.Cwd, Status: StatusQueued, CreatedAt: now, UpdatedAt: now,
		ArtifactPath:   "/task/artifacts/executions/" + "pending" + "/output.log",
		TimeoutSeconds: input.TimeoutSeconds, IdempotencyKey: input.IdempotencyKey,
	}
	record.ArtifactPath = "/task/artifacts/executions/" + record.ID + "/output.log"
	if err := insertRecord(ctx, s.db, record); err != nil {
		return Record{}, err
	}
	s.launchWorker(record.ID, runtime.ContainerID)
	return record, nil
}

type continuationRuntime struct {
	Runner      string
	Status      string
	ContainerID string
}

func (s *Service) continuationRuntime(ctx context.Context, ownerKind, ownerID, continuationID string) (continuationRuntime, error) {
	var runtime continuationRuntime
	var err error
	if ownerKind == OwnerKindTask {
		err = s.db.QueryRowContext(ctx, `SELECT runner,status,container_id FROM task_continuations WHERE id=? AND task_id=?`, continuationID, ownerID).Scan(&runtime.Runner, &runtime.Status, &runtime.ContainerID)
	} else {
		err = s.db.QueryRowContext(ctx, `SELECT runner,status,container_id FROM session_continuations WHERE id=? AND session_id=?`, continuationID, ownerID).Scan(&runtime.Runner, &runtime.Status, &runtime.ContainerID)
	}
	if err != nil {
		return continuationRuntime{}, errInvalid("continuation is not available")
	}
	if runtime.Status != "pending" && runtime.Status != "running" {
		return continuationRuntime{}, errInvalid("continuation is not accepting executions")
	}
	return runtime, nil
}

func (s *Service) launchWorker(id, containerID string) {
	s.workerMu.Lock()
	launcher := s.launcher
	containerCLI := s.containerCLI
	if containerCLI == "" {
		containerCLI = "docker"
	}
	s.workers[id] = struct{}{}
	s.workerMu.Unlock()
	go func() {
		process, err := launcher.Launch(context.Background(), containerCLI, containerID, id)
		if err == nil {
			err = process.Wait()
		}
		record, readErr := getRecord(context.Background(), s.db, id)
		if readErr == nil && !Terminal(record.Status) {
			detail := "execution supervisor exited before a terminal state was confirmed"
			if err != nil {
				detail = detail + ": " + err.Error()
			}
			_ = markOrphanedRecord(context.Background(), s.db, id, detail)
		}
		s.workerMu.Lock()
		delete(s.workers, id)
		s.workerMu.Unlock()
	}()
}

func (s *Service) Get(ctx context.Context, id string) (Record, error) {
	return getRecord(ctx, s.db, id)
}

func (s *Service) RequestCancel(ctx context.Context, id, note string) (Record, error) {
	record, requested, err := requestCancelRecord(ctx, s.db, id, note)
	if err != nil {
		return Record{}, err
	}
	if requested && !s.hasWorker(id) {
		_ = markOrphanedRecord(ctx, s.db, id, "no daemon execution supervisor is active, so cancellation cannot be confirmed")
		return getRecord(ctx, s.db, id)
	}
	return record, nil
}

func (s *Service) ApplyEvent(ctx context.Context, id string, input EventInput) (Record, error) {
	switch strings.TrimSpace(input.Type) {
	case "start":
		return markStarted(ctx, s.db, id, input)
	case "finish":
		if strings.TrimSpace(input.ArtifactPath) == "" {
			return Record{}, errInvalid("artifact_path is required")
		}
		return finishRecord(ctx, s.db, id, input)
	default:
		return Record{}, errInvalid("execution event type is invalid")
	}
}

func (s *Service) hasWorker(id string) bool {
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	_, ok := s.workers[id]
	return ok
}

func (s *Service) ReconcileInterrupted(ctx context.Context) (int, error) {
	return reconcileInterruptedRecords(ctx, s.db)
}

func (s *Service) CountUnfinishedForTask(ctx context.Context, taskID string) (int, error) {
	return countUnfinishedForTask(ctx, s.db, taskID)
}

func (s *Service) StopOwner(ctx context.Context, ownerKind, ownerID string) ([]CleanupReport, error) {
	continuationIDs, err := s.activeContinuationIDs(ctx, ownerKind, ownerID)
	if err != nil {
		return nil, err
	}
	active, err := activeRecordsForOwner(ctx, s.db, ownerKind, ownerID)
	if err != nil {
		return nil, err
	}
	for _, record := range active {
		if !containsString(continuationIDs, record.ContinuationID) {
			continuationIDs = append(continuationIDs, record.ContinuationID)
		}
	}
	if len(continuationIDs) == 0 {
		return []CleanupReport{}, nil
	}
	s.lifecycleMu.Lock()
	for _, continuationID := range continuationIDs {
		if err := sealContinuation(ctx, s.db, ownerKind, ownerID, continuationID); err != nil {
			s.lifecycleMu.Unlock()
			return nil, err
		}
	}
	active, err = activeRecordsForOwner(ctx, s.db, ownerKind, ownerID)
	s.lifecycleMu.Unlock()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(active))
	for _, record := range active {
		ids = append(ids, record.ID)
		if _, err := s.RequestCancel(ctx, record.ID, "runtime owner stopped"); err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	deadline := time.NewTimer(s.cleanupWait)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer deadline.Stop()
	defer ticker.Stop()
	for len(ids) > 0 {
		remaining := ids[:0]
		for _, id := range ids {
			record, err := getRecord(ctx, s.db, id)
			if err == nil && (record.Status == StatusQueued || record.Status == StatusRunning) {
				remaining = append(remaining, id)
			}
		}
		ids = remaining
		if len(ids) == 0 {
			break
		}
		select {
		case <-deadline.C:
			for _, id := range ids {
				_ = markOrphanedRecord(ctx, s.db, id, "cleanup wait ended before cancellation was confirmed")
			}
			ids = nil
		case <-ticker.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	reports := make([]CleanupReport, 0, len(continuationIDs))
	for _, continuationID := range continuationIDs {
		report := CleanupReport{OwnerKind: ownerKind, OwnerID: ownerID, ContinuationID: continuationID, Sealed: true, Status: "reaped"}
		for _, record := range active {
			if record.ContinuationID != continuationID {
				continue
			}
			final, err := getRecord(ctx, s.db, record.ID)
			if err != nil {
				report.Orphaned++
				continue
			}
			if final.Status == StatusOrphaned {
				report.Orphaned++
			} else {
				report.Reaped++
			}
		}
		report.Active = report.Reaped + report.Orphaned
		if report.Orphaned > 0 {
			report.Status = "orphaned"
			report.Detail = fmt.Sprintf("%d execution handles did not confirm cleanup", report.Orphaned)
		} else if report.Active == 0 {
			report.Detail = "no execution handles were active"
		} else {
			report.Detail = fmt.Sprintf("%d execution handles reaped", report.Reaped)
		}
		if err := writeCleanupReport(ctx, s.db, report); err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, nil
}

func (s *Service) activeContinuationIDs(ctx context.Context, ownerKind, ownerID string) ([]string, error) {
	query := `SELECT id FROM task_continuations WHERE task_id=? AND status IN ('pending','running','paused')`
	if ownerKind == OwnerKindSession {
		query = `SELECT id FROM session_continuations WHERE session_id=? AND status IN ('pending','running','paused')`
	}
	rows, err := s.db.QueryContext(ctx, query, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}
