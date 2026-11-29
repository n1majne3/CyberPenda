package traffic

import (
	"context"
	"database/sql"
	"time"
)

type providerEndpointExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func rememberProviderEndpoints(ctx context.Context, db providerEndpointExecer, rawURLs []string) error {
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
	return rememberProviderEndpoints(ctx, s.db, rawURLs)
}
