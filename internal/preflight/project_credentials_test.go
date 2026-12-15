package preflight_test

import (
	"context"
	"strings"
	"testing"

	"pentest/internal/credential"
	"pentest/internal/preflight"
	"pentest/internal/runtimeprofile"
)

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
