package modelprovider_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"pentest/internal/modelprovider"
)

func TestRefreshModelsPreservesManualCatalogAndUsesGeneratedEnv(t *testing.T) {
	var auth string
	var path string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		auth = r.Header.Get("Authorization")
		path = r.URL.Path
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewBufferString(`{"data":[{"id":"refreshed"},{"id":"manual"}]}`)),
			Header:     http.Header{},
		}, nil
	})}

	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:      "MiMo",
		BaseURL:   "https://upstream.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog: modelprovider.Catalog{
			Manual: []string{"manual", "local-only"}, Refreshed: []string{"removed"}, DefaultModel: "manual",
			ReasoningEfforts: map[string][]string{"manual": {"low"}, "local-only": {}, "removed": {"max"}},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	refreshed, err := svc.RefreshModels(context.Background(), provider.ID, client)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if auth != "Bearer sk-test" {
		t.Fatalf("authorization = %q", auth)
	}
	if path != "/v1/models" {
		t.Fatalf("refresh path = %q", path)
	}
	if !reflect.DeepEqual(refreshed.Catalog.Manual, []string{"local-only"}) {
		t.Fatalf("manual catalog = %#v", refreshed.Catalog.Manual)
	}
	if !reflect.DeepEqual(refreshed.Catalog.Refreshed, []string{"manual", "refreshed"}) {
		t.Fatalf("refreshed catalog = %#v", refreshed.Catalog.Refreshed)
	}
	expectedEfforts := map[string][]string{"manual": {"low"}, "local-only": {}}
	if !reflect.DeepEqual(refreshed.Catalog.ReasoningEfforts, expectedEfforts) {
		t.Fatalf("refreshed efforts = %#v", refreshed.Catalog.ReasoningEfforts)
	}
}

func TestRefreshModelsUsesOpenAIFamilyEndpointOrigin(t *testing.T) {
	var refreshURL string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		refreshURL = r.URL.String()
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewBufferString(`{"data":[{"id":"gpt-5"}]}`)),
			Header:     http.Header{},
		}, nil
	})}

	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name: "Path Prefix Provider",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.example.test/api/anthropic"},
			{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://api.example.test/api/coding/paas/v4"},
		},
		Catalog: modelprovider.Catalog{Manual: []string{"manual"}, DefaultModel: "manual"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	if _, err := svc.RefreshModels(context.Background(), provider.ID, client); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if refreshURL != "https://api.example.test/v1/models" {
		t.Fatalf("refresh URL = %q", refreshURL)
	}
}

func TestRefreshModelsPrefersChatCompletionsOrigin(t *testing.T) {
	var refreshURL string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		refreshURL = r.URL.String()
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewBufferString(`{"data":[{"id":"gpt-5"}]}`)),
			Header:     http.Header{},
		}, nil
	})}

	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name: "Preference Order Provider",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://responses.example.test/api/coding/paas/v4"},
			{Protocol: modelprovider.ProtocolOpenAIChatCompletions, BaseURL: "https://chat.example.test/openai/v1"},
			{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.example.test/anthropic"},
		},
		Catalog: modelprovider.Catalog{Manual: []string{"manual"}, DefaultModel: "manual"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	if _, err := svc.RefreshModels(context.Background(), provider.ID, client); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if refreshURL != "https://chat.example.test/v1/models" {
		t.Fatalf("refresh URL = %q, want chat-completions origin plus /v1/models", refreshURL)
	}
}

func TestRefreshModelsUnavailableForAnthropicOnlyProvider(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name: "Anthropic Only",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.anthropic.example.test"},
		},
		Catalog: modelprovider.Catalog{Manual: []string{"claude-sonnet"}, DefaultModel: "claude-sonnet"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	if _, err := svc.RefreshModels(context.Background(), provider.ID, http.DefaultClient); err == nil {
		t.Fatal("expected refresh to be unavailable for an Anthropic-only provider")
	}
	after, err := svc.Get(provider.ID)
	if err != nil {
		t.Fatalf("get after unavailable refresh: %v", err)
	}
	if !reflect.DeepEqual(after.Catalog, provider.Catalog) {
		t.Fatalf("manual catalog changed when refresh was unavailable: %#v", after.Catalog)
	}
}

func TestRefreshModelsFailurePreservesCatalogOnUpstreamError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusBadGateway,
			Body:       io.NopCloser(bytes.NewBufferString(`{"error":"upstream"}`)),
			Header:     http.Header{},
		}, nil
	})}

	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:    "MiMo",
		BaseURL: "https://api.example.test/v1",
		Catalog: modelprovider.Catalog{
			Manual:       []string{"manual"},
			Refreshed:    []string{"refreshed-model"},
			DefaultModel: "manual",
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	if _, err := svc.RefreshModels(context.Background(), provider.ID, client); err == nil {
		t.Fatal("expected refresh to fail on upstream error")
	}
	after, err := svc.Get(provider.ID)
	if err != nil {
		t.Fatalf("get after upstream failure: %v", err)
	}
	if !reflect.DeepEqual(after.Catalog, provider.Catalog) {
		t.Fatalf("catalog changed on upstream failure: %#v", after.Catalog)
	}
}

func TestRefreshModelsMergesManualAndRefreshedByIdentifier(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewBufferString(`{"data":[{"id":"shared"},{"id":"refreshed-only"}]}`)),
			Header:     http.Header{},
		}, nil
	})}

	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:      "MiMo",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog: modelprovider.Catalog{
			Manual:       []string{"shared", "manual-only"},
			DefaultModel: "shared",
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	refreshed, err := svc.RefreshModels(context.Background(), provider.ID, client)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if !reflect.DeepEqual(refreshed.Catalog.Refreshed, []string{"refreshed-only", "shared"}) {
		t.Fatalf("refreshed catalog = %#v", refreshed.Catalog.Refreshed)
	}
	if !reflect.DeepEqual(refreshed.Catalog.Manual, []string{"manual-only"}) {
		t.Fatalf("manual catalog = %#v, want shared merged into refreshed", refreshed.Catalog.Manual)
	}
	if !refreshed.Catalog.Contains("shared") {
		t.Fatalf("merged catalog missing shared identifier: %#v", refreshed.Catalog)
	}
}

func TestRefreshModelsFailurePreservesCatalog(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:    "OpenAI CN",
		BaseURL: "https://api.example.test/v1",
		Catalog: modelprovider.Catalog{Manual: []string{"manual"}, DefaultModel: "manual"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	os.Unsetenv(provider.APIKeyEnv)

	if _, err := svc.RefreshModels(context.Background(), provider.ID, http.DefaultClient); err == nil {
		t.Fatal("expected refresh to fail without generated env var")
	}
	after, err := svc.Get(provider.ID)
	if err != nil {
		t.Fatalf("get after refresh failure: %v", err)
	}
	if !reflect.DeepEqual(after.Catalog, provider.Catalog) {
		t.Fatalf("catalog changed on failure: %#v", after.Catalog)
	}
}

func TestRefreshModelsRejectsOversizedCatalogResponse(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := `{"data":[{"id":"` + strings.Repeat("x", modelprovider.MaxCatalogResponseBytes) + `"}]}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     http.Header{},
		}, nil
	})}
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name: "Bounded", BaseURL: "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog:   modelprovider.Catalog{Manual: []string{"manual"}, DefaultModel: "manual"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	_, err = svc.RefreshModelsWithKey(context.Background(), provider.ID, client, "sk-test")
	if !errors.Is(err, modelprovider.ErrCatalogResponseTooLarge) {
		t.Fatalf("oversized catalog error = %v", err)
	}
	after, getErr := svc.Get(provider.ID)
	if getErr != nil || !reflect.DeepEqual(after.Catalog, provider.Catalog) {
		t.Fatalf("catalog after oversized response = %#v, error=%v", after.Catalog, getErr)
	}
}
