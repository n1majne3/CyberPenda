package orchestration

import (
	"context"
	"strings"
	"sync"

	"pentest/internal/asset"
	"pentest/internal/project"
	"pentest/internal/store"
)

type Service struct {
	writeMu  sync.Mutex
	db       *store.DB
	projects *project.Service
	assets   *asset.Service
}

func NewService(db *store.DB, projects *project.Service, assets *asset.Service) *Service {
	return &Service{db: db, projects: projects, assets: assets}
}

func clean(s string) string { return strings.TrimSpace(s) }
func (s *Service) project(ctx context.Context, projectID string) error {
	_, err := s.projects.Get(projectID)
	return err
}

func (s *Service) validateOwner(ctx context.Context, projectID, taskID, sessionID string) error {
	if taskID != "" {
		var count int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE id=? AND project_id=? AND deleted_at=''`, taskID, projectID).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return ErrNotFound
		}
	}
	if sessionID != "" {
		var count int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE id=?`, sessionID).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return ErrNotFound
		}
	}
	return nil
}
