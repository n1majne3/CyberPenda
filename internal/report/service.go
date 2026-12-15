package report

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"pentest/internal/finding"
	"pentest/internal/project"
	"pentest/internal/store"
)

const (
	SnapshotHTMLRendered   = "html_rendered"
	SnapshotPDFRendered    = "pdf_rendered"
	SnapshotPDFUnavailable = "pdf_unavailable"
	SnapshotPDFFailed      = "pdf_failed"
)

var ErrSnapshotNotFound = errors.New("Report snapshot not found")

type RenderOptions struct {
	PDF bool `json:"pdf"`
}

type Snapshot struct {
	ID                    string    `json:"id"`
	ProjectID             string    `json:"project_id"`
	Revision              int       `json:"revision"`
	DocumentSHA256        string    `json:"document_sha256"`
	Status                string    `json:"status"`
	Renderer              string    `json:"renderer,omitempty"`
	Error                 string    `json:"error,omitempty"`
	ArtifactDir           string    `json:"-"`
	CreatedByKind         string    `json:"created_by_kind"`
	CreatedByActorID      string    `json:"created_by_actor_id,omitempty"`
	CreatedTaskID         string    `json:"created_task_id,omitempty"`
	CreatedContinuationID string    `json:"created_continuation_id,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
}

type Service struct {
	db           *store.DB
	projects     *project.Service
	findings     *finding.Service
	artifactRoot string
	renderer     PDFRenderer
	renderMu     sync.Mutex
	now          func() time.Time
}

func NewService(db *store.DB, projects *project.Service, findings *finding.Service, artifactRoot string, renderer PDFRenderer) *Service {
	return &Service{db: db, projects: projects, findings: findings, artifactRoot: artifactRoot, renderer: renderer, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) validateOrigin(ctx context.Context, projectID string, origin finding.Origin) error {
	switch origin.Kind {
	case finding.OriginOperator:
		if origin.TaskID != "" || origin.ContinuationID != "" {
			return finding.ErrTrustedOrigin
		}
		return nil
	case finding.OriginRuntime:
		var foundProjectID, foundTaskID string
		err := s.db.QueryRowContext(ctx, `SELECT tasks.project_id,task_continuations.task_id FROM task_continuations
			JOIN tasks ON tasks.id=task_continuations.task_id WHERE task_continuations.id=?`, origin.ContinuationID).Scan(&foundProjectID, &foundTaskID)
		if err != nil || foundProjectID != projectID || foundTaskID != origin.TaskID {
			return finding.ErrTrustedOrigin
		}
		return nil
	default:
		return finding.ErrTrustedOrigin
	}
}

func (s *Service) GetInput(ctx context.Context, projectID string) (Input, error) {
	found, err := s.projects.Get(projectID)
	if err != nil {
		return Input{}, err
	}
	if found.Kind != project.KindPentest {
		return Input{}, finding.ErrInvalidProjectKind
	}
	input := DefaultInput(found)
	var sectionsJSON, updated string
	err = s.db.QueryRowContext(ctx, `SELECT title,sections_json,updated_at FROM project_report_documents WHERE project_id=?`, projectID).Scan(&input.Title, &sectionsJSON, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return input, nil
	}
	if err != nil {
		return Input{}, err
	}
	if err := json.Unmarshal([]byte(sectionsJSON), &input.Sections); err != nil {
		return Input{}, fmt.Errorf("decode Report Document sections: %w", err)
	}
	input = NormalizeInput(input)
	if err := ValidateInput(input); err != nil {
		return Input{}, err
	}
	return input, nil
}

func (s *Service) PutInput(ctx context.Context, projectID string, input Input, origin finding.Origin) error {
	found, err := s.projects.Get(projectID)
	if err != nil {
		return err
	}
	if found.Kind != project.KindPentest {
		return finding.ErrInvalidProjectKind
	}
	if err := s.validateOrigin(ctx, projectID, origin); err != nil {
		return err
	}
	input = NormalizeInput(input)
	if err := ValidateInput(input); err != nil {
		return err
	}
	sectionsJSON, err := json.Marshal(input.Sections)
	if err != nil {
		return err
	}
	now := s.now().UTC().Format(time.RFC3339Nano)
	_, err = s.db.ExecContext(ctx, `INSERT INTO project_report_documents
		(project_id,title,sections_json,updated_by_kind,updated_by_actor_id,updated_task_id,updated_continuation_id,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(project_id) DO UPDATE SET title=excluded.title,sections_json=excluded.sections_json,
		updated_by_kind=excluded.updated_by_kind,updated_by_actor_id=excluded.updated_by_actor_id,
		updated_task_id=excluded.updated_task_id,updated_continuation_id=excluded.updated_continuation_id,updated_at=excluded.updated_at`,
		projectID, input.Title, string(sectionsJSON), string(origin.Kind), origin.ActorID, origin.TaskID, origin.ContinuationID, now, now)
	return err
}

func (s *Service) Preview(ctx context.Context, projectID string) (string, error) {
	found, err := s.projects.Get(projectID)
	if err != nil {
		return "", err
	}
	if found.Kind != project.KindPentest {
		return "", finding.ErrInvalidProjectKind
	}
	input, err := s.GetInput(ctx, projectID)
	if err != nil {
		return "", err
	}
	items, err := s.findings.List(ctx, projectID)
	if err != nil {
		return "", err
	}
	return RenderDocumentHTMLWithArtifactRoot(BuildDocument(found, items, input), s.now().UTC(), s.artifactRoot)
}

func (s *Service) Render(ctx context.Context, projectID string, origin finding.Origin, options RenderOptions) (Snapshot, error) {
	found, err := s.projects.Get(projectID)
	if err != nil {
		return Snapshot{}, err
	}
	if found.Kind != project.KindPentest {
		return Snapshot{}, finding.ErrInvalidProjectKind
	}
	if err := s.validateOrigin(ctx, projectID, origin); err != nil {
		return Snapshot{}, err
	}
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	input, err := s.GetInput(ctx, projectID)
	if err != nil {
		return Snapshot{}, err
	}
	items, err := s.findings.List(ctx, projectID)
	if err != nil {
		return Snapshot{}, err
	}
	document := BuildDocument(found, items, input)
	documentJSON, err := CanonicalDocumentJSON(document)
	if err != nil {
		return Snapshot{}, err
	}
	hash := DocumentHash(documentJSON)
	if existing, err := s.snapshotByHash(ctx, projectID, hash); err == nil {
		if !options.PDF || existing.Status == SnapshotPDFRendered || s.renderer == nil {
			return existing, nil
		}
	} else if !errors.Is(err, ErrSnapshotNotFound) {
		return Snapshot{}, err
	}
	return s.renderNewSnapshot(ctx, found, origin, options, document, documentJSON, hash)
}
