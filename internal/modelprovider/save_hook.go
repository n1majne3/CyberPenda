package modelprovider

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type SaveHook func(context.Context, *sql.Tx, Provider) error

func insertProviderTx(ctx context.Context, tx *sql.Tx, provider Provider) error {
	protocolsJSON, endpointsJSON, catalogJSON, err := encode(provider)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO model_providers (id, name, base_url, protocols_json, endpoints_json, catalog_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		provider.ID, provider.Name, provider.BaseURL, protocolsJSON, endpointsJSON, catalogJSON,
		provider.CreatedAt.Format(time.RFC3339Nano), provider.UpdatedAt.Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("store model provider: %w", err)
	}
	return nil
}

func updateProviderTx(ctx context.Context, tx *sql.Tx, provider Provider) error {
	protocolsJSON, endpointsJSON, catalogJSON, err := encode(provider)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE model_providers SET name = ?, base_url = ?, protocols_json = ?, endpoints_json = ?, catalog_json = ?, updated_at = ? WHERE id = ?`,
		provider.Name, provider.BaseURL, protocolsJSON, endpointsJSON, catalogJSON, provider.UpdatedAt.Format(time.RFC3339Nano), provider.ID,
	)
	if err != nil {
		return fmt.Errorf("store model provider update: %w", err)
	}
	return nil
}

func (s *Service) CreateWithSaveHook(ctx context.Context, req CreateRequest, hook SaveHook) (Provider, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Provider{}, ErrMissingName
	}
	baseURL, endpoints, err := normalizeRequestedEndpoints(req.BaseURL, req.Protocols, req.Endpoints)
	if err != nil {
		return Provider{}, err
	}
	now := time.Now().UTC()
	created := Provider{
		ID:        s.nextID(name),
		Name:      name,
		BaseURL:   baseURL,
		Protocols: protocolsForEndpoints(endpoints),
		Endpoints: endpoints,
		CreatedAt: now,
		UpdatedAt: now,
	}
	catalog, err := normalizeCatalog(req.Catalog)
	if err != nil {
		return Provider{}, err
	}
	created.Catalog = catalog
	created.APIKeyEnv = APIKeyEnv(created.ID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Provider{}, err
	}
	defer tx.Rollback()
	if err := insertProviderTx(ctx, tx, created); err != nil {
		return Provider{}, err
	}
	if hook != nil {
		if err := hook(ctx, tx, created); err != nil {
			return Provider{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Provider{}, err
	}
	return created, nil
}

func (s *Service) UpdateWithSaveHook(ctx context.Context, id string, req UpdateRequest, hook SaveHook) (Provider, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Provider{}, err
	}
	defer tx.Rollback()
	existing, err := scanProvider(tx.QueryRowContext(ctx,
		`SELECT id, name, base_url, protocols_json, endpoints_json, catalog_json, created_at, updated_at FROM model_providers WHERE id = ?`,
		strings.TrimSpace(id),
	))
	if err != nil {
		return Provider{}, err
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return Provider{}, ErrMissingName
		}
		existing.Name = name
	}
	if req.BaseURL != nil {
		if strings.TrimSpace(*req.BaseURL) == "" {
			existing.BaseURL = ""
		} else {
			baseURL, err := NormalizeBaseURL(*req.BaseURL)
			if err != nil {
				return Provider{}, err
			}
			existing.BaseURL = baseURL
		}
	}
	if req.Protocols != nil {
		protocols, err := NormalizeProtocols(*req.Protocols)
		if err != nil {
			return Provider{}, err
		}
		existing.Protocols = protocols
	}
	if req.Endpoints != nil {
		endpoints, err := NormalizeEndpoints(*req.Endpoints)
		if err != nil {
			return Provider{}, err
		}
		existing.Endpoints = endpoints
	} else if req.BaseURL != nil || req.Protocols != nil {
		endpoints, err := BackfillEndpoints(existing.BaseURL, existing.Protocols)
		if err != nil {
			return Provider{}, err
		}
		existing.Endpoints = endpoints
	}
	if req.Catalog != nil {
		merged, err := mergeCatalog(existing.Catalog, *req.Catalog)
		if err != nil {
			return Provider{}, err
		}
		existing.Catalog = merged
	}
	existing = withEndpointCompatibility(existing)
	existing.UpdatedAt = time.Now().UTC()
	if err := updateProviderTx(ctx, tx, existing); err != nil {
		return Provider{}, err
	}
	if hook != nil {
		if err := hook(ctx, tx, existing); err != nil {
			return Provider{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Provider{}, err
	}
	return existing, nil
}
