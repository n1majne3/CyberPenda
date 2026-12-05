package traffic

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"strings"
	"time"
)

type SQLExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func RememberProviderEndpoints(ctx context.Context, db SQLExecer, rawURLs []string) error {
	for _, raw := range rawURLs {
		endpoint := normalizedProviderEndpoint(raw)
		if endpoint.host == "" {
			continue
		}
		if _, err := db.ExecContext(ctx,
			`INSERT OR IGNORE INTO traffic_excluded_provider_endpoints (host,port,path_prefix,created_at) VALUES(?,?,?,?)`,
			endpoint.host, endpoint.port, endpoint.path, time.Now().UTC().Format(time.RFC3339Nano),
		); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) RememberProviderEndpoints(ctx context.Context, rawURLs []string) error {
	return RememberProviderEndpoints(ctx, s.db, rawURLs)
}

func (s *Service) configuredProviderURLs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT base_url,endpoints_json FROM model_providers`)
	if err != nil {
		return nil, err
	}
	configured := []string{}
	for rows.Next() {
		var baseURL, endpointsJSON string
		if err := rows.Scan(&baseURL, &endpointsJSON); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if strings.TrimSpace(baseURL) != "" {
			configured = append(configured, baseURL)
		}
		var endpoints []struct {
			BaseURL string `json:"base_url"`
		}
		if err := json.Unmarshal([]byte(endpointsJSON), &endpoints); err == nil {
			for _, endpoint := range endpoints {
				if strings.TrimSpace(endpoint.BaseURL) != "" {
					configured = append(configured, endpoint.BaseURL)
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := RememberProviderEndpoints(ctx, s.db, configured); err != nil {
		return nil, err
	}
	remembered, err := s.db.QueryContext(ctx, `SELECT host,port,path_prefix FROM traffic_excluded_provider_endpoints`)
	if err != nil {
		return nil, err
	}
	defer remembered.Close()
	result := append([]string{}, configured...)
	seen := map[string]bool{}
	for _, raw := range configured {
		seen[raw] = true
	}
	for remembered.Next() {
		var host, port, path string
		if err := remembered.Scan(&host, &port, &path); err != nil {
			return nil, err
		}
		scheme := "https"
		if port == "80" {
			scheme = "http"
		}
		raw := scheme + "://" + net.JoinHostPort(host, port) + path
		if !seen[raw] {
			seen[raw] = true
			result = append(result, raw)
		}
	}
	return result, remembered.Err()
}
