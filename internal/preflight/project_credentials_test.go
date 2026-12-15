package preflight_test

import (
	"context"
	"strings"
	"testing"

	"pentest/internal/credential"
	"pentest/internal/modelprovider"
	"pentest/internal/preflight"
	"pentest/internal/runtimeprofile"
)

func TestPreflightProviderKeyIgnoresDisabledProjectBinding(t *testing.T) {
	svc := newTestServices(t)
	provider, err := svc.modelProviders.Create(modelprovider.CreateRequest{
		Name: "Legacy Check", BaseURL: "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
		Catalog:   modelprovider.Catalog{Manual: []string{"example-model"}, DefaultModel: "example-model"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(provider.APIKeyEnv, "")
	if _, err := svc.creds.Upsert(provider.APIKeyEnv, credential.ScopeProject, "p1", credential.Source{}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.creds.Upsert(provider.APIKeyEnv, credential.ScopeGlobal, "", credential.Source{
		Kind: credential.SourceLiteral, Value: "fake-global-key", DestinationEnv: provider.APIKeyEnv,
	}, false); err != nil {
		t.Fatal(err)
	}
	profile := runtimeprofile.Profile{
		ID: "example-codex", Name: "Example Codex", Provider: runtimeprofile.ProviderCodex,
		Fields: runtimeprofile.Fields{BinaryPath: "/bin/true", ModelProviderID: provider.ID},
	}
	snapshot := modelprovider.Snapshot{ModelProviderID: provider.ID, APIKeyEnv: provider.APIKeyEnv}
	checkProviderKeyPreflight(t, svc, profile, snapshot)

	if _, err := svc.creds.Upsert(provider.APIKeyEnv, credential.ScopeGlobal, "", credential.Source{}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.creds.Upsert(provider.APIKeyEnv, credential.ScopeProject, "p1", credential.Source{
		Kind: credential.SourceLiteral, Value: "fake-project-key", DestinationEnv: provider.APIKeyEnv,
	}, false); err != nil {
		t.Fatal(err)
	}
	t.Run("disabled global falls back to project", func(t *testing.T) {
		checkProviderKeyPreflight(t, svc, profile, snapshot)
	})
}

func checkProviderKeyPreflight(t *testing.T, svc services, profile runtimeprofile.Profile, snapshot modelprovider.Snapshot) {
	t.Helper()
	for _, scenario := range []struct {
		name     string
		snapshot *modelprovider.Snapshot
	}{{"selected provider", nil}, {"captured provider", &snapshot}} {
		t.Run(scenario.name, func(t *testing.T) {
			result := svc.preflight.Run(context.Background(), preflight.Request{
				Profile: &profile, ProjectID: "p1", Runner: "host", HostActivated: true, ModelProviderSnapshot: scenario.snapshot,
			})
			if !checkPassed(result, "model_provider") || !checkPassed(result, "credentials") {
				t.Fatalf("expected enabled key to pass preflight, got %#v", result.Checks)
			}
		})
	}
}

func TestPreflightProjectCredentialCollisionIsScoped(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "fake", runtimeprofile.ProviderFake, runtimeprofile.Fields{})
	if err != nil {
		t.Fatal(err)
	}
	source := credential.Source{Kind: credential.SourceLiteral, DestinationEnv: "SHARED_ENV", Value: "fake-value"}
	for _, row := range []struct {
		ref   string
		scope credential.Scope
		id    string
	}{
		{"inherited", credential.ScopeGlobal, ""},
		{"local", credential.ScopeProject, "p1"},
	} {
		if _, err := svc.creds.Upsert(row.ref, row.scope, row.id, source, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, project := range []string{"p1", "p2", ""} {
		result := svc.preflight.Run(context.Background(), preflight.Request{
			RuntimeProfileID: profile.ID, ProjectID: project, Runner: "host", HostActivated: true,
		})
		if project == "p1" {
			detail := checkDetail(result, "credentials")
			if !checkFailed(result, "credentials") || !strings.Contains(detail, "SHARED_ENV") ||
				!strings.Contains(detail, "inherited") || !strings.Contains(detail, "local") {
				t.Errorf("collision was not clearly reported: %#v", result.Checks)
			}
		} else if checkFailed(result, "credentials") {
			t.Errorf("credential check for %q: %#v", project, result.Checks)
		}
	}
}
