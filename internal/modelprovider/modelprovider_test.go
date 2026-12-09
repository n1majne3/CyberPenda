package modelprovider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"pentest/internal/modelprovider"
	"pentest/internal/runtimeprofile"
	"pentest/internal/store"
)

func TestCreateGeneratesStableIDAndAPIKeyEnv(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))

	first, err := svc.Create(modelprovider.CreateRequest{
		Name:      "MiMo",
		BaseURL:   "https://token-plan-cn.xiaomimimo.com/v1/",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
	})
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	second, err := svc.Create(modelprovider.CreateRequest{Name: "MiMo", BaseURL: "https://example.test/v1"})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	if first.ID != "mimo" || first.APIKeyEnv != "MIMO_API_KEY" {
		t.Fatalf("first id/env = %q/%q", first.ID, first.APIKeyEnv)
	}
	if first.BaseURL != "https://token-plan-cn.xiaomimimo.com/v1" {
		t.Fatalf("base URL was not normalized: %q", first.BaseURL)
	}
	if second.ID != "mimo-2" || second.APIKeyEnv != "MIMO_2_API_KEY" {
		t.Fatalf("second id/env = %q/%q", second.ID, second.APIKeyEnv)
	}

	renamed, err := svc.Update(first.ID, modelprovider.UpdateRequest{Name: ptr("MiMo CN")})
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if renamed.ID != "mimo" || renamed.APIKeyEnv != "MIMO_API_KEY" {
		t.Fatalf("rename changed id/env: %q/%q", renamed.ID, renamed.APIKeyEnv)
	}
}

func TestCreateUpdateAndFetchEndpointBackedProvider(t *testing.T) {
	db := newStore(t)
	svc := modelprovider.NewService(db)

	created, err := svc.Create(modelprovider.CreateRequest{
		Name: "Endpoint Provider",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://api.example.test/v1/"},
			{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.example.test/anthropic/"},
		},
		Catalog: modelprovider.Catalog{Manual: []string{"gpt"}, DefaultModel: "gpt"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.BaseURL != "https://api.example.test/v1" {
		t.Fatalf("compat base URL = %q", created.BaseURL)
	}
	if !reflect.DeepEqual(created.Protocols, []modelprovider.Protocol{
		modelprovider.ProtocolOpenAIResponses,
		modelprovider.ProtocolAnthropicMessages,
	}) {
		t.Fatalf("protocols = %#v", created.Protocols)
	}
	if !reflect.DeepEqual(created.Endpoints, []modelprovider.Endpoint{
		{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://api.example.test/v1"},
		{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.example.test/anthropic"},
	}) {
		t.Fatalf("endpoints = %#v", created.Endpoints)
	}
	var storedProtocols string
	if err := db.QueryRow(`SELECT protocols_json FROM model_providers WHERE id = ?`, created.ID).Scan(&storedProtocols); err != nil {
		t.Fatalf("query stored protocols: %v", err)
	}
	if storedProtocols != "[]" {
		t.Fatalf("stored protocols_json = %q, want endpoint-backed storage without canonical protocols", storedProtocols)
	}

	fetched, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !reflect.DeepEqual(fetched.Endpoints, created.Endpoints) {
		t.Fatalf("fetched endpoints = %#v", fetched.Endpoints)
	}

	updated, err := svc.Update(created.ID, modelprovider.UpdateRequest{
		Endpoints: &[]modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolOpenAIChatCompletions, BaseURL: "https://chat.example.test/openai/v1/"},
		},
	})
	if err != nil {
		t.Fatalf("update endpoints: %v", err)
	}
	if !reflect.DeepEqual(updated.Protocols, []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions}) {
		t.Fatalf("updated protocols = %#v", updated.Protocols)
	}
	if updated.BaseURL != "https://chat.example.test/openai/v1" {
		t.Fatalf("updated base URL = %q", updated.BaseURL)
	}
}

func TestCreateAllowsDraftProviderWithoutEndpoints(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))

	created, err := svc.Create(modelprovider.CreateRequest{Name: "Draft Provider"})
	if err != nil {
		t.Fatalf("create draft provider: %v", err)
	}
	if created.BaseURL != "" {
		t.Fatalf("draft base URL = %q, want empty", created.BaseURL)
	}
	if len(created.Protocols) != 0 || len(created.Endpoints) != 0 {
		t.Fatalf("draft protocol state = protocols %#v endpoints %#v", created.Protocols, created.Endpoints)
	}
}

func TestEndpointValidationRejectsDuplicatesAndOperationSuffixes(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))

	if _, err := svc.Create(modelprovider.CreateRequest{
		Name: "Duplicate",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://api.example.test/v1"},
			{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://other.example.test/v1"},
		},
	}); err == nil {
		t.Fatal("expected duplicate endpoint protocol to fail")
	}

	cases := []struct {
		name     string
		protocol modelprovider.Protocol
		baseURL  string
	}{
		{"versioned messages", modelprovider.ProtocolAnthropicMessages, "https://api.example.test/v1/messages/"},
		{"unversioned messages", modelprovider.ProtocolAnthropicMessages, "https://api.example.test/messages"},
		{"versioned responses", modelprovider.ProtocolOpenAIResponses, "https://api.example.test/v1/responses"},
		{"unversioned responses", modelprovider.ProtocolOpenAIResponses, "https://api.example.test/responses/"},
		{"versioned chat completions", modelprovider.ProtocolOpenAIChatCompletions, "https://api.example.test/v1/chat/completions"},
		{"unversioned chat completions", modelprovider.ProtocolOpenAIChatCompletions, "https://api.example.test/chat/completions/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Create(modelprovider.CreateRequest{
				Name: tc.name,
				Endpoints: []modelprovider.Endpoint{
					{Protocol: tc.protocol, BaseURL: tc.baseURL},
				},
			}); err == nil {
				t.Fatalf("expected operation URL %q to fail", tc.baseURL)
			}
		})
	}
}

func TestBackfillRejectsOperationSuffixesBeforeAnthropicAdaptation(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))

	if _, err := svc.Create(modelprovider.CreateRequest{
		Name:      "Bad Anthropic",
		BaseURL:   "https://api.example.test/v1/messages/",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolAnthropicMessages},
	}); err == nil {
		t.Fatal("expected Anthropic operation URL to fail before final-segment adaptation")
	}
}

func TestLegacyProviderFailsExplicitlyWithoutEndpoints(t *testing.T) {
	db := newStore(t)
	if err := seedLegacyProvider(db, "legacy", "https://hub.example.test/v1/",
		[]modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses, modelprovider.ProtocolAnthropicMessages},
		modelprovider.Catalog{}); err != nil {
		t.Fatalf("insert legacy provider: %v", err)
	}

	_, err := modelprovider.NewService(db).Get("legacy")
	if err == nil || !strings.Contains(err.Error(), "legacy") || !strings.Contains(err.Error(), "endpoints") {
		t.Fatalf("expected explicit legacy endpoints error, got %v", err)
	}
}

func TestCreateCanonicalizesEndpointMatrix(t *testing.T) {
	cases := []struct {
		name     string
		baseURL  string
		protocol modelprovider.Protocol
		want     string
	}{
		{"openai responses v1", "https://hub.example.test/v1/", modelprovider.ProtocolOpenAIResponses, "https://hub.example.test/v1"},
		{"anthropic messages v1", "https://hub.example.test/v1/", modelprovider.ProtocolAnthropicMessages, "https://hub.example.test"},
		{"openai responses v2", "https://provider.example.test/v2", modelprovider.ProtocolOpenAIResponses, "https://provider.example.test/v2"},
		{"anthropic messages v2", "https://provider.example.test/v2", modelprovider.ProtocolAnthropicMessages, "https://provider.example.test"},
		{"openai responses host only", "https://host-only.example.test", modelprovider.ProtocolOpenAIResponses, "https://host-only.example.test"},
		{"anthropic messages host only unchanged", "https://host-only.example.test", modelprovider.ProtocolAnthropicMessages, "https://host-only.example.test"},
		{"openai chat completions deeper path", "https://open.example.test/api/coding/paas/v4", modelprovider.ProtocolOpenAIChatCompletions, "https://open.example.test/api/coding/paas/v4"},
		{"anthropic messages deeper path drops only final segment", "https://open.example.test/api/coding/paas/v4", modelprovider.ProtocolAnthropicMessages, "https://open.example.test/api/coding/paas"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := modelprovider.NewService(newStore(t)).Create(modelprovider.CreateRequest{
				Name:      "Endpoint Matrix",
				BaseURL:   tc.baseURL,
				Protocols: []modelprovider.Protocol{tc.protocol},
			})
			if err != nil {
				t.Fatalf("create provider: %v", err)
			}
			endpoint, ok := provider.EndpointFor(tc.protocol)
			if !ok {
				t.Fatalf("expected canonical endpoint for %s, got %#v", tc.protocol, provider.Endpoints)
			}
			if endpoint.BaseURL != tc.want {
				t.Fatalf("endpoint base URL = %q, want %q", endpoint.BaseURL, tc.want)
			}
		})
	}
}

func TestUpdatePreservesRefreshedCatalogAndDefaultModel(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:    "MiMo",
		BaseURL: "https://api.example.test/v1",
		Catalog: modelprovider.Catalog{
			Manual:       []string{"manual-only"},
			Refreshed:    []string{"refreshed-model"},
			DefaultModel: "refreshed-model",
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	updated, err := svc.Update(provider.ID, modelprovider.UpdateRequest{
		Catalog: &modelprovider.Catalog{
			Manual:       []string{"manual-only"},
			DefaultModel: "refreshed-model",
		},
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Catalog.DefaultModel != "refreshed-model" {
		t.Fatalf("default model = %q, want refreshed-model", updated.Catalog.DefaultModel)
	}
	if !reflect.DeepEqual(updated.Catalog.Refreshed, []string{"refreshed-model"}) {
		t.Fatalf("refreshed catalog = %#v", updated.Catalog.Refreshed)
	}
}

func TestDeleteProviderBlockedWhenRuntimeProfileReferencesIt(t *testing.T) {
	db := newStore(t)
	providers := modelprovider.NewService(db)
	profiles := runtimeprofile.NewService(db)
	provider, err := providers.Create(modelprovider.CreateRequest{Name: "MiMo", BaseURL: "https://api.example.test/v1"})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if _, err := profiles.Create("Pi", runtimeprofile.ProviderPi, runtimeprofile.Fields{ModelProviderID: provider.ID}); err != nil {
		t.Fatalf("create profile: %v", err)
	}

	if err := providers.Delete(provider.ID); err == nil {
		t.Fatal("expected delete to be blocked")
	}
}

func TestReferencingProfilesListsProfileNames(t *testing.T) {
	db := newStore(t)
	providers := modelprovider.NewService(db)
	profiles := runtimeprofile.NewService(db)
	provider, err := providers.Create(modelprovider.CreateRequest{Name: "MiMo", BaseURL: "https://api.example.test/v1"})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if _, err := profiles.Create("Pi", runtimeprofile.ProviderPi, runtimeprofile.Fields{ModelProviderID: provider.ID}); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	if _, err := profiles.Create("Codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{}); err != nil {
		t.Fatalf("create unreferencing profile: %v", err)
	}

	names, err := providers.ReferencingProfiles(provider.ID)
	if err != nil {
		t.Fatalf("referencing profiles: %v", err)
	}
	if !reflect.DeepEqual(names, []string{"Pi"}) {
		t.Fatalf("referencing profiles = %#v, want [Pi]", names)
	}
}

func TestDeleteDetachingClearsRuntimeProfileReferences(t *testing.T) {
	db := newStore(t)
	providers := modelprovider.NewService(db)
	profiles := runtimeprofile.NewService(db)
	provider, err := providers.Create(modelprovider.CreateRequest{Name: "MiMo", BaseURL: "https://api.example.test/v1"})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	created, err := profiles.Create("Pi", runtimeprofile.ProviderPi, runtimeprofile.Fields{
		ModelProviderID:       provider.ID,
		ModelProviderProtocol: string(modelprovider.ProtocolOpenAIChatCompletions),
		ModelOverride:         "mimo-2",
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}

	if err := providers.DeleteDetaching(provider.ID); err != nil {
		t.Fatalf("delete detaching: %v", err)
	}
	if _, err := providers.Get(provider.ID); !errors.Is(err, modelprovider.ErrNotFound) {
		t.Fatalf("expected provider to be gone, got %v", err)
	}

	detached, err := profiles.Get(created.ID)
	if err != nil {
		t.Fatalf("load profile after detach: %v", err)
	}
	if detached.Fields.ModelProviderID != "" {
		t.Fatalf("model_provider_id = %q, want cleared", detached.Fields.ModelProviderID)
	}
	// The pinned protocol is part of the provider reference; leaving it behind
	// would fail preflight validation instead of falling back.
	if detached.Fields.ModelProviderProtocol != "" {
		t.Fatalf("model_provider_protocol = %q, want cleared", detached.Fields.ModelProviderProtocol)
	}
	if detached.Fields.ModelOverride != "mimo-2" {
		t.Fatalf("model_override = %q, want preserved", detached.Fields.ModelOverride)
	}
}

func TestDeleteDetachingUnknownProviderReturnsNotFound(t *testing.T) {
	providers := modelprovider.NewService(newStore(t))
	if err := providers.DeleteDetaching("missing"); !errors.Is(err, modelprovider.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func newStore(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open("")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func seedLegacyProvider(db *store.DB, id, baseURL string, protocols []modelprovider.Protocol, catalog modelprovider.Catalog) error {
	protocolsJSON, err := json.Marshal(protocols)
	if err != nil {
		return fmt.Errorf("encode protocols: %w", err)
	}
	catalogJSON, err := json.Marshal(catalog)
	if err != nil {
		return fmt.Errorf("encode catalog: %w", err)
	}
	now := "2026-07-08T00:00:00Z"
	_, err = db.Exec(
		`INSERT INTO model_providers (id, name, base_url, protocols_json, catalog_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, "Legacy", baseURL, string(protocolsJSON), string(catalogJSON), now, now,
	)
	return err
}

func TestCatalogLimitOverridesPersistAndSurviveNameRefresh(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	created, err := svc.Create(modelprovider.CreateRequest{
		Name:      "Gateway",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog: modelprovider.Catalog{
			Manual:       []string{"gpt-reasoning", "local-only"},
			DefaultModel: "gpt-reasoning",
			Limits: map[string]modelprovider.CatalogLimits{
				"gpt-reasoning": {ContextWindow: 1048576, MaxOutputTokens: 128000},
			},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Catalog.Limits["gpt-reasoning"].ContextWindow != 1048576 {
		t.Fatalf("stored limits = %#v", created.Catalog.Limits)
	}

	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewBufferString(`{"data":[{"id":"gpt-reasoning"},{"id":"new-model"}]}`)),
			Header:     http.Header{},
		}, nil
	})}
	t.Setenv(created.APIKeyEnv, "sk-test")
	refreshed, err := svc.RefreshModels(context.Background(), created.ID, client)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if refreshed.Catalog.Limits["gpt-reasoning"].MaxOutputTokens != 128000 {
		t.Fatalf("refresh dropped override: %#v", refreshed.Catalog.Limits)
	}
	if _, ok := refreshed.Catalog.Limits["local-only"]; ok {
		t.Fatalf("removed model kept limits: %#v", refreshed.Catalog.Limits)
	}

	if _, err := svc.Create(modelprovider.CreateRequest{
		Name: "Bad Limits",
		Catalog: modelprovider.Catalog{
			Manual: []string{"m1"},
			Limits: map[string]modelprovider.CatalogLimits{"missing": {ContextWindow: 1000}},
		},
	}); !errors.Is(err, modelprovider.ErrInvalidCatalogLimits) {
		t.Fatalf("unknown id error = %v", err)
	}
}

func ptr(s string) *string { return &s }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
