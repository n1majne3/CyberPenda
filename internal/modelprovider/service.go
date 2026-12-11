package modelprovider

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"pentest/internal/store"
)

func NewCatalogHTTPClient() *http.Client {
	return &http.Client{Timeout: CatalogRefreshTimeout}
}

type Service struct {
	db *store.DB
}

func NewService(db *store.DB) *Service {
	return &Service{db: db}
}

func (s *Service) Create(req CreateRequest) (Provider, error) {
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
	if err := s.insert(created); err != nil {
		return Provider{}, err
	}
	return created, nil
}

func (s *Service) Get(id string) (Provider, error) {
	return scanProvider(s.db.QueryRow(
		`SELECT id, name, base_url, protocols_json, endpoints_json, catalog_json, created_at, updated_at FROM model_providers WHERE id = ?`,
		strings.TrimSpace(id),
	))
}

func (s *Service) List() ([]Provider, error) {
	rows, err := s.db.Query(`SELECT id, name, base_url, protocols_json, endpoints_json, catalog_json, created_at, updated_at FROM model_providers ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("list model providers: %w", err)
	}
	defer rows.Close()
	var out []Provider
	for rows.Next() {
		provider, err := scanProvider(rows)
		if err != nil {
			return nil, fmt.Errorf("scan model provider: %w", err)
		}
		out = append(out, provider)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list model providers: %w", err)
	}
	return out, nil
}

func (s *Service) Update(id string, req UpdateRequest) (Provider, error) {
	existing, err := s.Get(id)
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
	if err := s.update(existing); err != nil {
		return Provider{}, err
	}
	return existing, nil
}

func (s *Service) Delete(id string) error {
	id = strings.TrimSpace(id)
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM runtime_profiles WHERE json_extract(fields_json, '$.model_provider_id') = ?`, id).Scan(&count); err != nil {
		return fmt.Errorf("check model provider references: %w", err)
	}
	if count > 0 {
		return ErrInUse
	}
	result, err := s.db.Exec(`DELETE FROM model_providers WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete model provider: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete model provider: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) DeleteDetaching(id string) error {
	id = strings.TrimSpace(id)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.Exec(
		`UPDATE runtime_profiles
		 SET fields_json = json_remove(fields_json, '$.model_provider_id', '$.model_provider_protocol'), updated_at = ?
		 WHERE json_extract(fields_json, '$.model_provider_id') = ?`,
		now, id,
	); err != nil {
		return fmt.Errorf("detach model provider references: %w", err)
	}
	return s.Delete(id)
}

func (s *Service) ReferencingProfiles(id string) ([]string, error) {
	rows, err := s.db.Query(
		`SELECT name FROM runtime_profiles WHERE json_extract(fields_json, '$.model_provider_id') = ? ORDER BY created_at ASC`,
		strings.TrimSpace(id),
	)
	if err != nil {
		return nil, fmt.Errorf("list referencing profiles: %w", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan referencing profile: %w", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list referencing profiles: %w", err)
	}
	return names, nil
}

func (s *Service) RefreshModels(ctx context.Context, id string, client *http.Client) (Provider, error) {
	provider, err := s.Get(id)
	if err != nil {
		return Provider{}, err
	}
	key := strings.TrimSpace(os.Getenv(provider.APIKeyEnv))
	if key == "" {
		return Provider{}, fmt.Errorf("model provider API key env %s is not configured", provider.APIKeyEnv)
	}
	return s.RefreshModelsWithKey(ctx, id, client, key)
}

func (s *Service) RefreshModelsWithKey(ctx context.Context, id string, client *http.Client, key string) (Provider, error) {
	provider, err := s.Get(id)
	if err != nil {
		return Provider{}, err
	}
	if strings.TrimSpace(key) == "" {
		return Provider{}, fmt.Errorf("model provider API key env %s is not configured", provider.APIKeyEnv)
	}
	ids, err := FetchModelCatalog(ctx, provider, client, key)
	if err != nil {
		return Provider{}, err
	}
	provider.Catalog = mergeRefreshed(provider.Catalog, ids)
	provider.UpdatedAt = time.Now().UTC()
	if err := s.update(provider); err != nil {
		return Provider{}, err
	}
	return provider, nil
}

func FetchModelCatalog(ctx context.Context, provider Provider, client *http.Client, key string) ([]string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, errors.New("model provider API key is required")
	}
	if client == nil {
		client = NewCatalogHTTPClient()
	}
	refreshURL, err := CatalogRefreshURL(provider)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, refreshURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("refresh model catalog: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("refresh model catalog: upstream status %d", resp.StatusCode)
	}
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, int64(MaxCatalogResponseBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("read model catalog: %w", err)
	}
	if len(responseBody) > MaxCatalogResponseBytes {
		return nil, ErrCatalogResponseTooLarge
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(responseBody, &payload); err != nil {
		return nil, fmt.Errorf("parse model catalog: %w", err)
	}
	var ids []string
	for _, item := range payload.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s *Service) insert(provider Provider) error {
	protocolsJSON, endpointsJSON, catalogJSON, err := encode(provider)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`INSERT INTO model_providers (id, name, base_url, protocols_json, endpoints_json, catalog_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		provider.ID, provider.Name, provider.BaseURL, protocolsJSON, endpointsJSON, catalogJSON,
		provider.CreatedAt.Format(time.RFC3339Nano), provider.UpdatedAt.Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("store model provider: %w", err)
	}
	return nil
}

func (s *Service) update(provider Provider) error {
	protocolsJSON, endpointsJSON, catalogJSON, err := encode(provider)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`UPDATE model_providers SET name = ?, base_url = ?, protocols_json = ?, endpoints_json = ?, catalog_json = ?, updated_at = ? WHERE id = ?`,
		provider.Name, provider.BaseURL, protocolsJSON, endpointsJSON, catalogJSON, provider.UpdatedAt.Format(time.RFC3339Nano), provider.ID,
	)
	if err != nil {
		return fmt.Errorf("store model provider update: %w", err)
	}
	return nil
}

func encode(provider Provider) (string, string, string, error) {
	storedProtocols := provider.Protocols
	if len(provider.Endpoints) > 0 {
		storedProtocols = []Protocol{}
	}
	protocolsJSON, err := json.Marshal(storedProtocols)
	if err != nil {
		return "", "", "", fmt.Errorf("encode protocols: %w", err)
	}
	endpointsJSON, err := json.Marshal(provider.Endpoints)
	if err != nil {
		return "", "", "", fmt.Errorf("encode endpoints: %w", err)
	}
	catalogJSON, err := json.Marshal(provider.Catalog)
	if err != nil {
		return "", "", "", fmt.Errorf("encode catalog: %w", err)
	}
	return string(protocolsJSON), string(endpointsJSON), string(catalogJSON), nil
}

func scanProvider(row interface{ Scan(dest ...any) error }) (Provider, error) {
	var provider Provider
	var protocolsJSON, endpointsJSON, catalogJSON, createdAt, updatedAt string
	err := row.Scan(&provider.ID, &provider.Name, &provider.BaseURL, &protocolsJSON, &endpointsJSON, &catalogJSON, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Provider{}, ErrNotFound
	}
	if err != nil {
		return Provider{}, err
	}
	if err := json.Unmarshal([]byte(protocolsJSON), &provider.Protocols); err != nil {
		return Provider{}, fmt.Errorf("decode protocols: %w", err)
	}
	if err := json.Unmarshal([]byte(endpointsJSON), &provider.Endpoints); err != nil {
		return Provider{}, fmt.Errorf("decode endpoints: %w", err)
	}
	if err := json.Unmarshal([]byte(catalogJSON), &provider.Catalog); err != nil {
		return Provider{}, fmt.Errorf("decode catalog: %w", err)
	}
	var errParse error
	if provider.CreatedAt, errParse = time.Parse(time.RFC3339Nano, createdAt); errParse != nil {
		return Provider{}, fmt.Errorf("parse created_at: %w", errParse)
	}
	if provider.UpdatedAt, errParse = time.Parse(time.RFC3339Nano, updatedAt); errParse != nil {
		return Provider{}, fmt.Errorf("parse updated_at: %w", errParse)
	}
	provider.APIKeyEnv = APIKeyEnv(provider.ID)
	catalog, catalogErr := normalizeCatalog(provider.Catalog)
	if catalogErr != nil {
		return Provider{}, catalogErr
	}
	provider.Catalog = catalog
	provider, err = normalizeScannedProvider(provider)
	if err != nil {
		return Provider{}, err
	}
	return provider, nil
}

var slugPartPattern = regexp.MustCompile(`[^a-z0-9]+`)

func (s *Service) nextID(name string) string {
	base := strings.Trim(slugPartPattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-"), "-")
	if base == "" {
		base = "provider"
	}
	id := base
	for suffix := 2; s.idExists(id); suffix++ {
		id = fmt.Sprintf("%s-%d", base, suffix)
	}
	return id
}

func (s *Service) idExists(id string) bool {
	var found string
	err := s.db.QueryRow(`SELECT id FROM model_providers WHERE id = ?`, id).Scan(&found)
	return err == nil
}
