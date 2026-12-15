// Package modelprovider owns reusable non-secret model-service configuration.
package modelprovider

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"pentest/internal/runtimeprofile"
)

type Protocol string

const (
	ProtocolOpenAIChatCompletions Protocol = "openai_chat_completions"
	ProtocolOpenAIResponses       Protocol = "openai_responses"
	ProtocolAnthropicMessages     Protocol = "anthropic_messages"
)

const (
	MaxCatalogResponseBytes = 4 * 1024 * 1024
	// CatalogRefreshTimeout bounds a production upstream request even when its
	// caller does not provide an earlier context deadline.
	CatalogRefreshTimeout = 30 * time.Second
)

var validProtocols = map[Protocol]bool{
	ProtocolOpenAIChatCompletions: true,
	ProtocolOpenAIResponses:       true,
	ProtocolAnthropicMessages:     true,
}

type Catalog struct {
	Manual       []string                 `json:"manual,omitempty"`
	Refreshed    []string                 `json:"refreshed,omitempty"`
	DefaultModel string                   `json:"default_model,omitempty"`
	Limits       map[string]CatalogLimits `json:"limits,omitempty"`
	// An absent model uses runtime defaults. An empty list disables reasoning.
	ReasoningEfforts map[string][]string `json:"reasoning_efforts,omitempty"`
}

type Endpoint struct {
	Protocol Protocol `json:"protocol"`
	BaseURL  string   `json:"base_url"`
}

type Provider struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	BaseURL   string     `json:"base_url"`
	Protocols []Protocol `json:"protocols"`
	Endpoints []Endpoint `json:"endpoints"`
	APIKeyEnv string     `json:"api_key_env"`
	Catalog   Catalog    `json:"catalog"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type CreateRequest struct {
	Name      string
	BaseURL   string
	Protocols []Protocol
	Endpoints []Endpoint
	Catalog   Catalog
}

type UpdateRequest struct {
	Name      *string
	BaseURL   *string
	Protocols *[]Protocol
	Endpoints *[]Endpoint
	Catalog   *Catalog
}

var (
	ErrNotFound                  = errors.New("model provider not found")
	ErrMissingName               = errors.New("model provider name is required")
	ErrMissingBaseURL            = errors.New("model provider base URL is required")
	ErrInvalidProtocol           = errors.New("model provider protocol is not supported")
	ErrDuplicateEndpointProtocol = errors.New("model provider endpoint protocol is duplicated")
	ErrInvalidEndpointBaseURL    = errors.New("model provider endpoint base URL is invalid")
	ErrInUse                     = errors.New("model provider is referenced by a runtime profile")
	ErrCatalogResponseTooLarge   = errors.New("model catalog response exceeds size limit")
	ErrInvalidCatalogLimits      = errors.New("model catalog limits are invalid")
	ErrInvalidReasoningEfforts   = errors.New("model reasoning efforts are invalid")
)

func NormalizeBaseURL(input string) (string, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(input), "/")
	if baseURL == "" {
		return "", ErrMissingBaseURL
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("%w: %q", ErrMissingBaseURL, input)
	}
	return baseURL, nil
}

func NormalizeProtocols(protocols []Protocol) ([]Protocol, error) {
	seen := map[Protocol]bool{}
	var out []Protocol
	for _, protocol := range protocols {
		protocol = Protocol(strings.TrimSpace(string(protocol)))
		if protocol == "" || seen[protocol] {
			continue
		}
		if !validProtocols[protocol] {
			return nil, fmt.Errorf("%w: %s", ErrInvalidProtocol, protocol)
		}
		seen[protocol] = true
		out = append(out, protocol)
	}
	return out, nil
}

func NormalizeEndpoints(endpoints []Endpoint) ([]Endpoint, error) {
	seen := map[Protocol]bool{}
	var out []Endpoint
	for _, endpoint := range endpoints {
		protocol := Protocol(strings.TrimSpace(string(endpoint.Protocol)))
		if protocol == "" {
			continue
		}
		if !validProtocols[protocol] {
			return nil, fmt.Errorf("%w: %s", ErrInvalidProtocol, protocol)
		}
		if seen[protocol] {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateEndpointProtocol, protocol)
		}
		baseURL, err := NormalizeEndpointBaseURL(protocol, endpoint.BaseURL)
		if err != nil {
			return nil, err
		}
		seen[protocol] = true
		out = append(out, Endpoint{Protocol: protocol, BaseURL: baseURL})
	}
	return out, nil
}

func NormalizeEndpointBaseURL(protocol Protocol, input string) (string, error) {
	baseURL, err := NormalizeBaseURL(input)
	if err != nil {
		return "", err
	}
	if hasOperationSuffix(baseURL) {
		return "", fmt.Errorf("%w for %s: %q includes an operation suffix; provide the model protocol base URL before messages, responses, or chat/completions", ErrInvalidEndpointBaseURL, protocol, input)
	}
	return baseURL, nil
}

func BackfillEndpoints(baseURL string, protocols []Protocol) ([]Endpoint, error) {
	normalizedBaseURL, err := NormalizeBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	if hasOperationSuffix(normalizedBaseURL) {
		return nil, fmt.Errorf("%w: %q includes an operation suffix; provide the model protocol base URL before messages, responses, or chat/completions", ErrInvalidEndpointBaseURL, baseURL)
	}
	protocols, err = NormalizeProtocols(protocols)
	if err != nil {
		return nil, err
	}
	endpoints := make([]Endpoint, 0, len(protocols))
	for _, protocol := range protocols {
		endpointBaseURL := normalizedBaseURL
		if protocol == ProtocolAnthropicMessages {
			endpointBaseURL = DropFinalPathSegment(normalizedBaseURL)
		}
		endpoints = append(endpoints, Endpoint{Protocol: protocol, BaseURL: endpointBaseURL})
	}
	return NormalizeEndpoints(endpoints)
}

func DropFinalPathSegment(input string) string {
	baseURL := strings.TrimRight(strings.TrimSpace(input), "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return baseURL
	}
	segments := nonEmptyPathSegments(parsed.Path)
	if len(segments) == 0 {
		return baseURL
	}
	segments = segments[:len(segments)-1]
	if len(segments) == 0 {
		parsed.Path = ""
	} else {
		parsed.Path = "/" + strings.Join(segments, "/")
	}
	parsed.RawPath = ""
	return strings.TrimRight(parsed.String(), "/")
}

func CatalogRefreshURL(provider Provider) (string, error) {
	for _, protocol := range []Protocol{ProtocolOpenAIChatCompletions, ProtocolOpenAIResponses} {
		endpoint, ok := provider.EndpointFor(protocol)
		if !ok {
			continue
		}
		parsed, err := url.Parse(endpoint.BaseURL)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return "", fmt.Errorf("%w: %q", ErrMissingBaseURL, endpoint.BaseURL)
		}
		parsed.Path = "/v1/models"
		parsed.RawPath = ""
		parsed.RawQuery = ""
		parsed.Fragment = ""
		return parsed.String(), nil
	}
	return "", fmt.Errorf("model catalog refresh requires an OpenAI-family endpoint")
}

func normalizeRequestedEndpoints(baseURL string, protocols []Protocol, endpoints []Endpoint) (string, []Endpoint, error) {
	if len(endpoints) > 0 {
		normalized, err := NormalizeEndpoints(endpoints)
		if err != nil {
			return "", nil, err
		}
		return compatibilityBaseURL("", normalized), normalized, nil
	}
	protocols, err := NormalizeProtocols(protocols)
	if err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(baseURL) == "" {
		if len(protocols) == 0 {
			return "", nil, nil
		}
		return "", nil, ErrMissingBaseURL
	}
	normalizedBaseURL, err := NormalizeBaseURL(baseURL)
	if err != nil {
		return "", nil, err
	}
	if len(protocols) == 0 {
		return normalizedBaseURL, nil, nil
	}
	normalized, err := BackfillEndpoints(normalizedBaseURL, protocols)
	if err != nil {
		return "", nil, err
	}
	return compatibilityBaseURL(normalizedBaseURL, normalized), normalized, nil
}

func normalizeScannedProvider(provider Provider) (Provider, error) {
	if len(provider.Endpoints) > 0 {
		endpoints, err := NormalizeEndpoints(provider.Endpoints)
		if err != nil {
			return Provider{}, err
		}
		provider.Endpoints = endpoints
		return withEndpointCompatibility(provider), nil
	}
	if strings.TrimSpace(provider.BaseURL) != "" && len(provider.Protocols) > 0 {
		return Provider{}, fmt.Errorf("model provider %q uses legacy base_url/protocols storage without endpoints", provider.ID)
	}
	protocols, err := NormalizeProtocols(provider.Protocols)
	if err != nil {
		return Provider{}, err
	}
	provider.Protocols = protocols
	return provider, nil
}

func withEndpointCompatibility(provider Provider) Provider {
	provider.Protocols = protocolsForEndpoints(provider.Endpoints)
	provider.BaseURL = compatibilityBaseURL(provider.BaseURL, provider.Endpoints)
	return provider
}

func compatibilityBaseURL(existing string, endpoints []Endpoint) string {
	if len(endpoints) > 0 {
		return endpoints[0].BaseURL
	}
	return strings.TrimRight(strings.TrimSpace(existing), "/")
}

func protocolsForEndpoints(endpoints []Endpoint) []Protocol {
	out := make([]Protocol, 0, len(endpoints))
	for _, endpoint := range endpoints {
		out = append(out, endpoint.Protocol)
	}
	return out
}

func hasOperationSuffix(baseURL string) bool {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	segments := nonEmptyPathSegments(parsed.Path)
	if len(segments) == 0 {
		return false
	}
	last := strings.ToLower(segments[len(segments)-1])
	if last == "messages" || last == "responses" {
		return true
	}
	return len(segments) >= 2 &&
		strings.ToLower(segments[len(segments)-2]) == "chat" &&
		last == "completions"
}

func nonEmptyPathSegments(path string) []string {
	var segments []string
	for _, segment := range strings.Split(strings.Trim(path, "/"), "/") {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	return segments
}

func APIKeyEnv(providerID string) string {
	upperPartPattern := regexp.MustCompile(`[^A-Z0-9]+`)
	parts := upperPartPattern.Split(strings.ToUpper(strings.TrimSpace(providerID)), -1)
	var nonEmpty []string
	for _, part := range parts {
		if part != "" {
			nonEmpty = append(nonEmpty, part)
		}
	}
	if len(nonEmpty) == 0 {
		return "MODEL_PROVIDER_API_KEY"
	}
	name := strings.Join(nonEmpty, "_")
	if name[0] >= '0' && name[0] <= '9' {
		name = "_" + name
	}
	return name + "_API_KEY"
}

func mergeCatalog(existing, incoming Catalog) (Catalog, error) {
	replaceRefreshed := incoming.Refreshed != nil
	incoming = incomingCatalogForMerge(incoming)
	next := Catalog{
		Manual:       incoming.Manual,
		Refreshed:    existing.Refreshed,
		DefaultModel: incoming.DefaultModel,
		Limits:       existing.Limits,
	}
	if replaceRefreshed {
		next.Refreshed = incoming.Refreshed
	}
	if incoming.Limits != nil {
		next.Limits = incoming.Limits
	}
	next.ReasoningEfforts = incoming.ReasoningEfforts
	if next.ReasoningEfforts == nil {
		next.keepReasoningEfforts(existing)
	}
	return normalizeCatalog(next)
}

func (c *Catalog) keepReasoningEfforts(previous Catalog) {
	if len(previous.ReasoningEfforts) == 0 {
		return
	}
	c.ReasoningEfforts = make(map[string][]string)
	for _, model := range c.Models() {
		if levels, ok := previous.ReasoningEfforts[model]; ok {
			c.ReasoningEfforts[model] = levels
		}
	}
}

func incomingCatalogForMerge(incoming Catalog) Catalog {
	incoming.Manual = uniqueSortedStrings(incoming.Manual)
	if incoming.Refreshed != nil {
		incoming.Refreshed = uniqueSortedStrings(incoming.Refreshed)
	}
	incoming.DefaultModel = strings.TrimSpace(incoming.DefaultModel)
	return incoming
}

func normalizeCatalog(catalog Catalog) (Catalog, error) {
	catalog.Manual = uniqueSortedStrings(catalog.Manual)
	catalog.Refreshed = uniqueSortedStrings(catalog.Refreshed)
	refreshed := set(catalog.Refreshed)
	var manual []string
	for _, id := range catalog.Manual {
		if !refreshed[id] {
			manual = append(manual, id)
		}
	}
	catalog.Manual = manual
	catalog.DefaultModel = strings.TrimSpace(catalog.DefaultModel)
	known := set(catalog.Models())
	for model, levels := range catalog.ReasoningEfforts {
		if !known[model] || levels == nil {
			return Catalog{}, fmt.Errorf("%w: model %q", ErrInvalidReasoningEfforts, model)
		}
		seen := make(map[string]bool, len(levels))
		for _, level := range levels {
			normalized, err := runtimeprofile.NormalizeReasoningEffort(level)
			if err != nil || string(normalized) != level || seen[level] {
				return Catalog{}, fmt.Errorf("%w: model %q, level %q", ErrInvalidReasoningEfforts, model, level)
			}
			seen[level] = true
		}
	}
	if len(catalog.Limits) == 0 {
		catalog.Limits = nil
		return catalog, nil
	}
	next := make(map[string]CatalogLimits, len(catalog.Limits))
	for id, limits := range catalog.Limits {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !known[id] {
			return Catalog{}, fmt.Errorf("%w: unknown model %q", ErrInvalidCatalogLimits, id)
		}
		if limits.ContextWindow < 0 || limits.MaxOutputTokens < 0 {
			return Catalog{}, fmt.Errorf("%w: model %q", ErrInvalidCatalogLimits, id)
		}
		cleaned := CatalogLimits{}
		if limits.ContextWindow >= 1 {
			cleaned.ContextWindow = limits.ContextWindow
		}
		if limits.MaxOutputTokens >= 1 {
			cleaned.MaxOutputTokens = limits.MaxOutputTokens
		}
		if cleaned.hasAny() {
			next[id] = cleaned
		}
	}
	if len(next) == 0 {
		next = nil
	}
	catalog.Limits = next
	return catalog, nil
}

func mergeRefreshed(catalog Catalog, refreshed []string) Catalog {
	next := Catalog{
		Manual:       catalog.Manual,
		Refreshed:    uniqueSortedStrings(refreshed),
		DefaultModel: catalog.DefaultModel,
		Limits:       catalog.Limits,
	}
	next.keepReasoningEfforts(catalog)
	normalized, err := normalizeCatalog(next)
	if err != nil {
		next.Limits = nil
		normalized, _ = normalizeCatalog(next)
	}
	return normalized
}

func uniqueSortedStrings(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func set(values []string) map[string]bool {
	out := map[string]bool{}
	for _, value := range values {
		out[value] = true
	}
	return out
}

func (p Provider) Supports(protocol Protocol) bool {
	if _, ok := p.EndpointFor(protocol); ok {
		return true
	}
	for _, supported := range p.Protocols {
		if supported == protocol {
			return true
		}
	}
	return false
}

func (p Provider) EndpointFor(protocol Protocol) (Endpoint, bool) {
	for _, endpoint := range p.Endpoints {
		if endpoint.Protocol == protocol {
			return endpoint, true
		}
	}
	return Endpoint{}, false
}

func (c Catalog) Contains(model string) bool {
	model = strings.TrimSpace(model)
	for _, candidate := range c.Models() {
		if candidate == model {
			return true
		}
	}
	return false
}

// Models returns the configured catalog models in Manual-then-Refreshed order
// with duplicates removed. Used by Pi multi-provider projection.
func (c Catalog) Models() []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(c.Manual)+len(c.Refreshed))
	for _, candidate := range append(append([]string{}, c.Manual...), c.Refreshed...) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		out = append(out, candidate)
	}
	return out
}
