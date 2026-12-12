package modelprovider_test

import (
	"strings"
	"testing"

	"pentest/internal/credential"
	"pentest/internal/modelprovider"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
)

func TestResolveModelProviderUsesRuntimeProtocolPreference(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:      "Pi Shared",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses, modelprovider.ProtocolOpenAIChatCompletions},
		Catalog:   modelprovider.Catalog{Manual: []string{"mimo"}, DefaultModel: "mimo"},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	snapshot, err := modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderPi,
			Fields:   runtimeprofile.Fields{ModelProviderID: provider.ID},
		},
		Providers: svc,
		Plugins:   runtimeplugin.MustBuiltinRegistry(),
		CheckEnv:  true,
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if snapshot.Protocol != modelprovider.ProtocolOpenAIChatCompletions {
		t.Fatalf("protocol = %q", snapshot.Protocol)
	}
	if snapshot.Model != "mimo" || snapshot.APIKeyEnv != "PI_SHARED_API_KEY" {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}

func TestResolveModelProviderUsesSelectedEndpointBaseURL(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name: "Split Path",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://api.example.test/api/coding/paas/v4"},
			{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.example.test/api/anthropic"},
		},
		Catalog: modelprovider.Catalog{Manual: []string{"gpt"}, DefaultModel: "gpt"},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	snapshot, err := modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderClaudeCode,
			Fields: runtimeprofile.Fields{
				ModelProviderID:       provider.ID,
				ModelProviderProtocol: string(modelprovider.ProtocolAnthropicMessages),
			},
		},
		Providers: svc,
		Plugins:   runtimeplugin.MustBuiltinRegistry(),
		CheckEnv:  true,
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if snapshot.EndpointBaseURL != "https://api.example.test/api/anthropic" || snapshot.BaseURL != snapshot.EndpointBaseURL {
		t.Fatalf("snapshot endpoint base URL = %#v", snapshot)
	}
}

func TestResolveModelProviderStrictPinDoesNotFallback(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:      "Responses Only",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
		Catalog:   modelprovider.Catalog{Manual: []string{"gpt"}, DefaultModel: "gpt"},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	_, err = modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderPi,
			Fields: runtimeprofile.Fields{
				ModelProviderID:       provider.ID,
				ModelProviderProtocol: string(modelprovider.ProtocolAnthropicMessages),
			},
		},
		Providers: svc,
		Plugins:   runtimeplugin.MustBuiltinRegistry(),
		CheckEnv:  true,
	})
	if err == nil {
		t.Fatal("expected strict incompatible pin to fail")
	}
}

func TestResolveModelProviderRequiresCatalogAndEnv(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:      "Empty",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}

	_, err = modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderCodex,
			Fields:   runtimeprofile.Fields{ModelProviderID: provider.ID},
		},
		Providers: svc,
		Plugins:   runtimeplugin.MustBuiltinRegistry(),
		CheckEnv:  true,
	})
	if err == nil {
		t.Fatal("expected empty catalog/env to fail")
	}
}

func TestResolveModelProviderPrecedenceUsesLaunchThenProfileThenProviderDefault(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:      "Ordered",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
		Catalog: modelprovider.Catalog{
			Manual:       []string{"catalog-first", "profile-model", "provider-default", "launch-model"},
			DefaultModel: "provider-default",
		},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")
	base := runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderCodex,
		Fields:   runtimeprofile.Fields{ModelProviderID: provider.ID},
	}
	tests := []struct {
		name         string
		profileModel string
		launchModel  string
		want         string
	}{
		{name: "provider default is not first", want: "provider-default"},
		{name: "profile override beats provider default", profileModel: "profile-model", want: "profile-model"},
		{name: "launch override beats profile override", profileModel: "profile-model", launchModel: "launch-model", want: "launch-model"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			profile := base
			profile.Fields.ModelOverride = test.profileModel
			snapshot, err := modelprovider.Resolve(modelprovider.ResolveRequest{
				Profile: profile, Providers: svc, Plugins: runtimeplugin.MustBuiltinRegistry(),
				CheckEnv: true, LaunchModelOverride: test.launchModel,
			})
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if snapshot.Model != test.want {
				t.Fatalf("model = %q, want %q", snapshot.Model, test.want)
			}
		})
	}
}

func TestResolveModelProviderUsesLaunchModelOverrideOverProfileField(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:      "MiMo",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
		Catalog: modelprovider.Catalog{
			Manual:       []string{"mimo-v2-flash", "mimo-v2-pro"},
			DefaultModel: "mimo-v2-flash",
		},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	snapshot, err := modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderCodex,
			Fields: runtimeprofile.Fields{
				ModelProviderID: provider.ID,
				ModelOverride:   "mimo-v2-flash",
			},
		},
		Providers:           svc,
		Plugins:             runtimeplugin.MustBuiltinRegistry(),
		CheckEnv:            true,
		LaunchModelOverride: "mimo-v2-pro",
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if snapshot.Model != "mimo-v2-pro" {
		t.Fatalf("model = %q", snapshot.Model)
	}
}

func TestResolveModelProviderAcceptsGeneratedCredentialBinding(t *testing.T) {
	db := newStore(t)
	svc := modelprovider.NewService(db)
	creds := credential.NewService(db)
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name:      "MiMo",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
		Catalog:   modelprovider.Catalog{Manual: []string{"gpt"}, DefaultModel: "gpt"},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if _, err := creds.Upsert(provider.APIKeyEnv, credential.ScopeGlobal, "", credential.Source{Kind: credential.SourceLiteral, Value: "sk-literal-secret", DestinationEnv: provider.APIKeyEnv}, false); err != nil {
		t.Fatalf("upsert credential binding: %v", err)
	}

	snapshot, err := modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderCodex,
			Fields:   runtimeprofile.Fields{ModelProviderID: provider.ID},
		},
		Providers:   svc,
		Plugins:     runtimeplugin.MustBuiltinRegistry(),
		Credentials: creds,
		CheckEnv:    true,
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if snapshot.APIKeyEnv != provider.APIKeyEnv {
		t.Fatalf("snapshot APIKeyEnv = %q", snapshot.APIKeyEnv)
	}
}

func TestResolveModelProviderFailsLegacyProviderRowExplicitly(t *testing.T) {
	db := newStore(t)
	if err := seedLegacyProvider(db, "legacy", "https://hub.example.test/v1/",
		[]modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses, modelprovider.ProtocolAnthropicMessages},
		modelprovider.Catalog{Manual: []string{"gpt-5"}, DefaultModel: "gpt-5"}); err != nil {
		t.Fatalf("insert legacy provider: %v", err)
	}
	t.Setenv("LEGACY_API_KEY", "sk-test")

	_, err := modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderCodex,
			Fields:   runtimeprofile.Fields{ModelProviderID: "legacy"},
		},
		Providers: modelprovider.NewService(db),
		Plugins:   runtimeplugin.MustBuiltinRegistry(),
		CheckEnv:  true,
	})
	if err == nil || !strings.Contains(err.Error(), "legacy") || !strings.Contains(err.Error(), "endpoints") {
		t.Fatalf("expected explicit legacy endpoints error, got %v", err)
	}
}

// TestResolveModelProviderSelectsEndpointByRuntimePluginPreferenceForAuto
// locks the contract that a Runtime Profile protocol pin of Auto (empty)
// resolves a compatible endpoint from runtime plugin preference. Each runtime
// receives the endpoint base URL for its preferred protocol, exactly as a
// runtime-consumed base URL with no daemon-added operation suffix.
func TestResolveModelProviderSelectsEndpointByRuntimePluginPreferenceForAuto(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name: "Split Origin",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://api.example.test/api/coding/paas/v4"},
			{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.example.test/api/anthropic"},
			{Protocol: modelprovider.ProtocolOpenAIChatCompletions, BaseURL: "https://api.example.test/api/coding/paas/v4"},
		},
		Catalog: modelprovider.Catalog{Manual: []string{"glm"}, DefaultModel: "glm"},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	cases := []struct {
		name             string
		provider         runtimeprofile.Provider
		wantProtocol     modelprovider.Protocol
		wantEndpoint     string
		wantProjectionOn string
	}{
		{
			name:             "codex openai responses",
			provider:         runtimeprofile.ProviderCodex,
			wantProtocol:     modelprovider.ProtocolOpenAIResponses,
			wantEndpoint:     "https://api.example.test/api/coding/paas/v4",
			wantProjectionOn: "codex_home",
		},
		{
			name:             "claude code anthropic messages",
			provider:         runtimeprofile.ProviderClaudeCode,
			wantProtocol:     modelprovider.ProtocolAnthropicMessages,
			wantEndpoint:     "https://api.example.test/api/anthropic",
			wantProjectionOn: "claude_settings",
		},
		{
			name:             "pi prefers openai chat completions",
			provider:         runtimeprofile.ProviderPi,
			wantProtocol:     modelprovider.ProtocolOpenAIChatCompletions,
			wantEndpoint:     "https://api.example.test/api/coding/paas/v4",
			wantProjectionOn: "pi_agent",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snapshot, err := modelprovider.Resolve(modelprovider.ResolveRequest{
				Profile: runtimeprofile.Profile{
					Provider: tc.provider,
					Fields:   runtimeprofile.Fields{ModelProviderID: provider.ID},
				},
				Providers: svc,
				Plugins:   runtimeplugin.MustBuiltinRegistry(),
				CheckEnv:  true,
			})
			if err != nil {
				t.Fatalf("resolve %s: %v", tc.provider, err)
			}
			if snapshot.Protocol != tc.wantProtocol {
				t.Fatalf("protocol = %q, want %q", snapshot.Protocol, tc.wantProtocol)
			}
			if snapshot.EndpointBaseURL != tc.wantEndpoint {
				t.Fatalf("endpoint_base_url = %q, want %q (no operation suffix)", snapshot.EndpointBaseURL, tc.wantEndpoint)
			}
			if snapshot.BaseURL != snapshot.EndpointBaseURL {
				t.Fatalf("base_url alias = %q, want endpoint_base_url %q", snapshot.BaseURL, snapshot.EndpointBaseURL)
			}
			if snapshot.ProjectionTarget != tc.wantProjectionOn {
				t.Fatalf("projection_target = %q, want %q", snapshot.ProjectionTarget, tc.wantProjectionOn)
			}
		})
	}
}

func TestResolveModelProviderStrictProtocolPinFailsWhenEndpointRemoved(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	provider, err := svc.Create(modelprovider.CreateRequest{
		Name: "Anthropic Only",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.example.test/api/anthropic"},
		},
		Catalog: modelprovider.Catalog{Manual: []string{"glm"}, DefaultModel: "glm"},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")

	_, err = modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderPi,
			Fields: runtimeprofile.Fields{
				ModelProviderID:       provider.ID,
				ModelProviderProtocol: string(modelprovider.ProtocolOpenAIResponses),
			},
		},
		Providers: svc,
		Plugins:   runtimeplugin.MustBuiltinRegistry(),
		CheckEnv:  true,
	})
	if err == nil {
		t.Fatal("expected strict pin to fail when the pinned endpoint is unavailable")
	}
}

func TestResolveModelProviderAllowsOptionalProviderToBeAbsent(t *testing.T) {
	plugin, ok := runtimeplugin.MustBuiltinRegistry().Get("codex")
	if !ok {
		t.Fatal("missing codex plugin")
	}
	plugin.ID = "optional_runtime"
	plugin.ModelProvider.Requirement = "optional"
	registry, err := runtimeplugin.NewRegistry([]runtimeplugin.Plugin{plugin})
	if err != nil {
		t.Fatalf("create registry: %v", err)
	}

	snapshot, err := modelprovider.Resolve(modelprovider.ResolveRequest{
		Profile:  runtimeprofile.Profile{Provider: "optional_runtime"},
		Plugins:  registry,
		CheckEnv: true,
	})
	if err != nil {
		t.Fatalf("optional provider resolution: %v", err)
	}
	if snapshot.ModelProviderID != "" || snapshot.Model != "" {
		t.Fatalf("optional provider invented a model snapshot: %#v", snapshot)
	}
}
