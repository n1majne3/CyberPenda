package credential_test

import (
	"maps"
	"strings"
	"testing"

	"pentest/internal/credential"
)

func TestEffectiveCredentialEnvUsesProjectScope(t *testing.T) {
	creds := newTestService(t)
	set := func(ref string, scope credential.Scope, project, dest, value string, disabled bool) {
		t.Helper()
		source := credential.Source{}
		if !disabled {
			source = credential.Source{Kind: credential.SourceLiteral, DestinationEnv: dest, Value: value}
		}
		if _, err := creds.Upsert(ref, scope, project, source, disabled); err != nil {
			t.Fatal(err)
		}
	}
	set("override", credential.ScopeGlobal, "", "ORIGINAL", "global", false)
	set("disable", credential.ScopeGlobal, "", "MASKED", "global", false)
	set("override", credential.ScopeProject, "p1", "REPLACEMENT", "project", false)
	set("disable", credential.ScopeProject, "p1", "", "", true)
	set("only", credential.ScopeProject, "p1", "PROJECT_ONLY", "project", false)
	set("provider", credential.ScopeGlobal, "", "PROVIDER_KEY", "global", false)
	set("provider", credential.ScopeProject, "p1", "PROVIDER_KEY", "project", false)
	set("alias", credential.ScopeProject, "p1", "PROVIDER_KEY", "project alias", false)
	global := map[string]string{"ORIGINAL": "global", "MASKED": "global", "PROVIDER_KEY": "global"}
	for _, project := range []string{"p1", "p2", ""} {
		want := global
		if project == "p1" {
			want = map[string]string{"REPLACEMENT": "project", "PROJECT_ONLY": "project", "PROVIDER_KEY": "global"}
		}
		got, err := creds.ResolveEffectiveEnv(project, "PROVIDER_KEY")
		if err != nil || !maps.Equal(got, want) {
			t.Fatalf("project %q: unexpected projected environment or error: %v", project, err)
		}
	}
}

func TestEffectiveCredentialEnvRejectsNewDestinationCollisions(t *testing.T) {
	creds := newTestService(t)
	source := credential.Source{Kind: credential.SourceLiteral, DestinationEnv: "SHARED", Value: "fake-value"}
	for _, ref := range []string{"first", "second"} {
		if _, err := creds.Upsert(ref, credential.ScopeGlobal, "", source, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := creds.ResolveEffectiveEnv("p1"); err != nil {
		t.Fatalf("legacy global collision: %v", err)
	}
	if _, err := creds.Upsert("third", credential.ScopeProject, "p1", source, false); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.ResolveEffectiveEnv("p1"); err == nil || !strings.Contains(err.Error(), "destination_env") ||
		!strings.Contains(err.Error(), "SHARED") || !strings.Contains(err.Error(), "third") {
		t.Fatalf("expected destination collision error, got %v", err)
	}
}
