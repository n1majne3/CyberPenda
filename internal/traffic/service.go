package traffic

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"pentest/internal/project"
	"pentest/internal/store"
)

const (
	MaxBodyBytes    = 16 << 10
	MaxHeaderValues = 100
	MaxHeaderBytes  = 16 << 10
	MaxURLBytes     = 4 << 10
	MaxErrorBytes   = 1 << 10
)

type Service struct {
	db       *store.DB
	projects *project.Service
	hook     Masker
}

type Option func(*Service)

func WithMaskingHook(hook Masker) Option {
	return func(service *Service) { service.hook = hook }
}

func NewService(db *store.DB, projects *project.Service, options ...Option) *Service {
	service := &Service{db: db, projects: projects}
	for _, option := range options {
		option(service)
	}
	return service
}

func newID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(bytes[:])
}

func actorID(origin Origin) string {
	if strings.TrimSpace(origin.ActorID) != "" {
		return strings.TrimSpace(origin.ActorID)
	}
	if origin.Kind == OriginRuntime {
		return "runtime"
	}
	return "local-operator"
}

func validMethod(method string) bool {
	if method == "" || len(method) > 32 {
		return false
	}
	for _, r := range method {
		if r < 33 || r > 126 || strings.ContainsRune("()<>@,;:\\\"/[]?={} \t", r) {
			return false
		}
	}
	return true
}

func normalizeHeaders(headers Headers) (Headers, error) {
	if len(headers) == 0 {
		return Headers{}, nil
	}
	if len(headers) > MaxHeaderValues {
		return nil, ErrInvalidInput
	}
	normalized := make(Headers, len(headers))
	total := 0
	for name, values := range headers {
		name = strings.TrimSpace(name)
		if name == "" || len(name) > 120 || strings.ContainsAny(name, "\r\n:") {
			return nil, ErrInvalidInput
		}
		if len(values) == 0 {
			values = []string{""}
		}
		if len(values) > 20 {
			return nil, ErrInvalidInput
		}
		copied := make([]string, 0, len(values))
		for _, value := range values {
			if !utf8.ValidString(value) || strings.ContainsAny(value, "\r\n") {
				return nil, ErrInvalidInput
			}
			value = strings.TrimSpace(value)
			total += len(name) + len(value)
			if total > MaxHeaderBytes {
				return nil, ErrInvalidInput
			}
			copied = append(copied, value)
		}
		normalized[name] = copied
	}
	return normalized, nil
}

func boundBody(value string) (string, int64, bool, error) {
	if !utf8.ValidString(value) {
		return "", 0, false, ErrInvalidInput
	}
	original := int64(len(value))
	if len(value) <= MaxBodyBytes {
		return value, original, false, nil
	}
	bounded := value[:MaxBodyBytes]
	for !utf8.ValidString(bounded) {
		bounded = bounded[:len(bounded)-1]
	}
	return bounded, original, true, nil
}

func parseStartedAt(raw string, now time.Time) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return now.UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, ErrInvalidInput
	}
	return parsed.UTC(), nil
}

func mergeMaskedFields(groups ...[]string) []string {
	seen := map[string]bool{}
	for _, group := range groups {
		for _, field := range group {
			if strings.TrimSpace(field) != "" {
				seen[field] = true
			}
		}
	}
	items := make([]string, 0, len(seen))
	for field := range seen {
		items = append(items, field)
	}
	sort.Strings(items)
	return items
}

func (s *Service) maskInput(input ExchangeInput) (ExchangeInput, []string) {
	masked, defaultFields := (defaultLocalMasker{}).MaskExchange(input)
	if s.hook == nil {
		return masked, defaultFields
	}
	hooked, hookFields := s.hook.MaskExchange(masked)
	return hooked, mergeMaskedFields(defaultFields, hookFields)
}

func buildExchange(input ExchangeInput, projectID, ownerKind, taskID, sessionID, continuationID, actor string, maskedFields []string, now time.Time) (Exchange, error) {
	method := strings.ToUpper(strings.TrimSpace(input.Method))
	if !validMethod(method) {
		return Exchange{}, ErrInvalidInput
	}
	rawURL := strings.TrimSpace(input.URL)
	if rawURL == "" || len(rawURL) > MaxURLBytes || !utf8.ValidString(rawURL) {
		return Exchange{}, ErrInvalidInput
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return Exchange{}, ErrInvalidInput
	}
	parsed.User = nil
	parsed.Fragment = ""
	if input.ResponseStatus != 0 && (input.ResponseStatus < 100 || input.ResponseStatus > 599) {
		return Exchange{}, ErrInvalidInput
	}
	if input.DurationMS < 0 {
		return Exchange{}, ErrInvalidInput
	}
	if len(input.Error) > MaxErrorBytes || !utf8.ValidString(input.Error) {
		return Exchange{}, ErrInvalidInput
	}
	started, err := parseStartedAt(input.StartedAt, now)
	if err != nil {
		return Exchange{}, err
	}
	requestHeaders, err := normalizeHeaders(input.RequestHeaders)
	if err != nil {
		return Exchange{}, err
	}
	responseHeaders, err := normalizeHeaders(input.ResponseHeaders)
	if err != nil {
		return Exchange{}, err
	}
	requestBody, requestBytes, requestTruncated, err := boundBody(input.RequestBody)
	if err != nil {
		return Exchange{}, err
	}
	responseBody, responseBytes, responseTruncated, err := boundBody(input.ResponseBody)
	if err != nil {
		return Exchange{}, err
	}
	port := 0
	if rawPort := parsed.Port(); rawPort != "" {
		if _, err := fmt.Sscanf(rawPort, "%d", &port); err != nil || port < 1 || port > 65535 {
			return Exchange{}, ErrInvalidInput
		}
	}
	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	return Exchange{
		ID: newID(), ProjectID: projectID, OwnerKind: ownerKind, TaskID: taskID, SessionID: sessionID,
		ContinuationID: continuationID, ActorID: actor, Method: method, URL: parsed.String(), Scheme: parsed.Scheme,
		Host: strings.ToLower(strings.TrimSuffix(parsed.Hostname(), ".")), Port: port, Path: path, Query: parsed.RawQuery,
		RequestHeaders: requestHeaders, RequestBody: requestBody, RequestBodyTruncated: requestTruncated, RequestBodyBytes: requestBytes,
		ResponseStatus: input.ResponseStatus, ResponseHeaders: responseHeaders, ResponseBody: responseBody,
		ResponseBodyTruncated: responseTruncated, ResponseBodyBytes: responseBytes, StartedAt: started, DurationMS: input.DurationMS,
		AssetID: strings.TrimSpace(input.AssetID), Error: strings.TrimSpace(input.Error), MaskedFields: maskedFields,
		Masker: DefaultMasker, CreatedAt: now.UTC(),
	}, nil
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
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, raw := range configured {
		endpoint := normalizedProviderEndpoint(raw)
		if endpoint.host == "" {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO traffic_excluded_provider_endpoints (host,port,path_prefix,created_at) VALUES (?,?,?,?)`, endpoint.host, endpoint.port, endpoint.path, now); err != nil {
			return nil, err
		}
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

func (s *Service) validateProjectRuntimeOrigin(ctx context.Context, projectID string, origin Origin) error {
	if origin.SessionID != "" {
		return ErrTrustedOrigin
	}
	var foundProjectID, foundTaskID string
	err := s.db.QueryRowContext(ctx, `SELECT tasks.project_id,task_continuations.task_id FROM task_continuations
		JOIN tasks ON tasks.id=task_continuations.task_id WHERE task_continuations.id=?`, origin.ContinuationID).Scan(&foundProjectID, &foundTaskID)
	if err != nil || foundProjectID != projectID || foundTaskID != origin.TaskID {
		return ErrTrustedOrigin
	}
	return nil
}

func (s *Service) validateSessionRuntimeOrigin(ctx context.Context, sessionID string, origin Origin) error {
	if origin.TaskID != "" {
		return ErrTrustedOrigin
	}
	var foundSessionID string
	err := s.db.QueryRowContext(ctx, `SELECT session_id FROM session_continuations WHERE id=?`, origin.ContinuationID).Scan(&foundSessionID)
	if err != nil || foundSessionID != sessionID || origin.SessionID != sessionID {
		return ErrTrustedOrigin
	}
	return nil
}

func (s *Service) validateSession(ctx context.Context, sessionID string) error {
	var found string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM sessions WHERE id=?`, sessionID).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSessionNotFound
	}
	return err
}

func (s *Service) validateAsset(ctx context.Context, projectID, assetID string) error {
	if assetID == "" {
		return nil
	}
	if projectID == "" {
		return ErrInvalidInput
	}
	var found string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM project_assets WHERE project_id=? AND id=?`, projectID, assetID).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAssetNotFound
	}
	return err
}

func policyEnabledTx(ctx context.Context, tx *sql.Tx, ownerKind, ownerID string) (bool, error) {
	var enabled int
	err := tx.QueryRowContext(ctx, `SELECT enabled FROM traffic_recording_policies WHERE owner_kind=? AND owner_id=?`, ownerKind, ownerID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return enabled != 0, err
}

func (s *Service) RecordProject(ctx context.Context, projectID string, input ExchangeInput, origin Origin) (RecordResult, error) {
	if _, err := s.projects.Get(projectID); err != nil {
		return RecordResult{}, err
	}
	ownerKind := OwnerOperator
	taskID, continuationID := "", ""
	if origin.Kind == OriginOperator {
		if origin.TaskID != "" || origin.SessionID != "" || origin.ContinuationID != "" {
			return RecordResult{}, ErrTrustedOrigin
		}
	} else if origin.Kind == OriginRuntime {
		if err := s.validateProjectRuntimeOrigin(ctx, projectID, origin); err != nil {
			return RecordResult{}, err
		}
		ownerKind, taskID, continuationID = OwnerTask, origin.TaskID, origin.ContinuationID
	} else {
		return RecordResult{}, ErrTrustedOrigin
	}
	if err := s.validateAsset(ctx, projectID, strings.TrimSpace(input.AssetID)); err != nil {
		return RecordResult{}, err
	}
	providers, err := s.configuredProviderURLs(ctx)
	if err != nil {
		return RecordResult{}, err
	}
	if reason := exclusionReason(input.URL, providers); reason != "" {
		return RecordResult{Disposition: DispositionExcluded, Reason: reason}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecordResult{}, err
	}
	defer tx.Rollback()
	enabled, err := policyEnabledTx(ctx, tx, PolicyProject, projectID)
	if err != nil {
		return RecordResult{}, err
	}
	if !enabled {
		return RecordResult{Disposition: DispositionDisabled, Reason: ReasonPolicyDisabled}, nil
	}
	maskedInput, maskedFields := s.maskInput(input)
	now := time.Now().UTC()
	exchange, err := buildExchange(maskedInput, projectID, ownerKind, taskID, "", continuationID, actorID(origin), maskedFields, now)
	if err != nil {
		return RecordResult{}, err
	}
	if err := insertExchange(ctx, tx, exchange); err != nil {
		return RecordResult{}, fmt.Errorf("store HTTP traffic exchange: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return RecordResult{}, err
	}
	return RecordResult{Disposition: DispositionRecorded, Exchange: &exchange}, nil
}

func (s *Service) RecordSession(ctx context.Context, sessionID string, input ExchangeInput, origin Origin) (RecordResult, error) {
	if err := s.validateSession(ctx, sessionID); err != nil {
		return RecordResult{}, err
	}
	ownerKind := OwnerOperator
	continuationID := ""
	if origin.Kind == OriginOperator {
		if origin.TaskID != "" || origin.SessionID != "" || origin.ContinuationID != "" {
			return RecordResult{}, ErrTrustedOrigin
		}
	} else if origin.Kind == OriginRuntime {
		if err := s.validateSessionRuntimeOrigin(ctx, sessionID, origin); err != nil {
			return RecordResult{}, err
		}
		ownerKind, continuationID = OwnerSession, origin.ContinuationID
	} else {
		return RecordResult{}, ErrTrustedOrigin
	}
	if strings.TrimSpace(input.AssetID) != "" {
		return RecordResult{}, ErrInvalidInput
	}
	providers, err := s.configuredProviderURLs(ctx)
	if err != nil {
		return RecordResult{}, err
	}
	if reason := exclusionReason(input.URL, providers); reason != "" {
		return RecordResult{Disposition: DispositionExcluded, Reason: reason}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecordResult{}, err
	}
	defer tx.Rollback()
	enabled, err := policyEnabledTx(ctx, tx, PolicySession, sessionID)
	if err != nil {
		return RecordResult{}, err
	}
	if !enabled {
		return RecordResult{Disposition: DispositionDisabled, Reason: ReasonPolicyDisabled}, nil
	}
	maskedInput, maskedFields := s.maskInput(input)
	exchange, err := buildExchange(maskedInput, "", ownerKind, "", sessionID, continuationID, actorID(origin), maskedFields, time.Now().UTC())
	if err != nil {
		return RecordResult{}, err
	}
	if err := insertExchange(ctx, tx, exchange); err != nil {
		return RecordResult{}, fmt.Errorf("store HTTP traffic exchange: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return RecordResult{}, err
	}
	return RecordResult{Disposition: DispositionRecorded, Exchange: &exchange}, nil
}

func (s *Service) Policy(ctx context.Context, ownerKind, ownerID string) (Policy, error) {
	if ownerKind != PolicyProject && ownerKind != PolicySession {
		return Policy{}, ErrInvalidInput
	}
	if ownerKind == PolicyProject {
		if _, err := s.projects.Get(ownerID); err != nil {
			return Policy{}, err
		}
	} else if err := s.validateSession(ctx, ownerID); err != nil {
		return Policy{}, err
	}
	policy := Policy{OwnerKind: ownerKind, OwnerID: ownerID, Enabled: true, Defaulted: true}
	var enabled int
	var updated string
	err := s.db.QueryRowContext(ctx, `SELECT enabled,updated_by_kind,updated_by_actor_id,updated_at FROM traffic_recording_policies WHERE owner_kind=? AND owner_id=?`, ownerKind, ownerID).
		Scan(&enabled, &policy.UpdatedByKind, &policy.UpdatedByActor, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return policy, nil
	}
	if err != nil {
		return Policy{}, err
	}
	parsed, err := time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return Policy{}, err
	}
	policy.Enabled = enabled != 0
	policy.Defaulted = false
	policy.UpdatedAt = &parsed
	return policy, nil
}

func (s *Service) SetPolicy(ctx context.Context, ownerKind, ownerID string, enabled bool, origin Origin) (Policy, error) {
	if origin.Kind != OriginOperator {
		return Policy{}, ErrTrustedOrigin
	}
	if _, err := s.Policy(ctx, ownerKind, ownerID); err != nil {
		return Policy{}, err
	}
	now := time.Now().UTC()
	value := 0
	if enabled {
		value = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO traffic_recording_policies (owner_kind,owner_id,enabled,updated_by_kind,updated_by_actor_id,updated_at)
		VALUES(?,?,?,?,?,?)
		ON CONFLICT(owner_kind,owner_id) DO UPDATE SET enabled=excluded.enabled,updated_by_kind=excluded.updated_by_kind,updated_by_actor_id=excluded.updated_by_actor_id,updated_at=excluded.updated_at`,
		ownerKind, ownerID, value, string(origin.Kind), actorID(origin), stampTime(now))
	if err != nil {
		return Policy{}, err
	}
	return s.Policy(ctx, ownerKind, ownerID)
}

func (s *Service) ListProject(ctx context.Context, projectID string, filter ListFilter) ([]Exchange, error) {
	if _, err := s.projects.Get(projectID); err != nil {
		return nil, err
	}
	return listExchanges(ctx, s.db, "project_id", projectID, filter)
}

func (s *Service) GetProject(ctx context.Context, projectID, exchangeID string) (Exchange, error) {
	if _, err := s.projects.Get(projectID); err != nil {
		return Exchange{}, err
	}
	return readExchange(ctx, s.db, "project_id", projectID, exchangeID)
}

func (s *Service) DeleteProject(ctx context.Context, projectID, exchangeID string) error {
	if _, err := s.projects.Get(projectID); err != nil {
		return err
	}
	return deleteExchange(ctx, s.db, "project_id", projectID, exchangeID)
}

func (s *Service) ListSession(ctx context.Context, sessionID string, filter ListFilter) ([]Exchange, error) {
	if err := s.validateSession(ctx, sessionID); err != nil {
		return nil, err
	}
	return listExchanges(ctx, s.db, "session_id", sessionID, filter)
}

func (s *Service) GetSession(ctx context.Context, sessionID, exchangeID string) (Exchange, error) {
	if err := s.validateSession(ctx, sessionID); err != nil {
		return Exchange{}, err
	}
	return readExchange(ctx, s.db, "session_id", sessionID, exchangeID)
}

func (s *Service) DeleteSession(ctx context.Context, sessionID, exchangeID string) error {
	if err := s.validateSession(ctx, sessionID); err != nil {
		return err
	}
	return deleteExchange(ctx, s.db, "session_id", sessionID, exchangeID)
}

func EvidenceSnapshotFor(exchange Exchange) EvidenceSnapshot {
	return EvidenceSnapshot{
		Schema: EvidenceSnapshotSchema, ExchangeID: exchange.ID, ProjectID: exchange.ProjectID, OwnerKind: exchange.OwnerKind,
		TaskID: exchange.TaskID, SessionID: exchange.SessionID, ContinuationID: exchange.ContinuationID, ActorID: exchange.ActorID,
		Method: exchange.Method, URL: exchange.URL, RequestHeaders: exchange.RequestHeaders, RequestBody: exchange.RequestBody,
		RequestBodyTruncated: exchange.RequestBodyTruncated, ResponseStatus: exchange.ResponseStatus, ResponseHeaders: exchange.ResponseHeaders,
		ResponseBody: exchange.ResponseBody, ResponseBodyTruncated: exchange.ResponseBodyTruncated, StartedAt: stampTime(exchange.StartedAt),
		DurationMS: exchange.DurationMS, AssetID: exchange.AssetID, Error: exchange.Error, MaskedFields: exchange.MaskedFields,
		Masker: exchange.Masker, RecordedAt: stampTime(exchange.CreatedAt),
	}
}

func RenderEvidenceSnapshot(exchange Exchange) (snapshot string, digest string, size int64, err error) {
	raw, err := json.Marshal(EvidenceSnapshotFor(exchange))
	if err != nil {
		return "", "", 0, err
	}
	sum := sha256.Sum256(raw)
	return string(raw), hex.EncodeToString(sum[:]), int64(len(raw)), nil
}
