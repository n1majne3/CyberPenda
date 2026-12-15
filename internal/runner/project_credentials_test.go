package runner_test

import (
	"testing"

	"pentest/internal/credential"
	"pentest/internal/modelprovider"
	"pentest/internal/modeskill"
	"pentest/internal/owner"
	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
)

func TestProjectCredentialsDoNotMaskSelectedModelProviderKey(t *testing.T) {
	creds := newGlobalEnvTestService(t)
	const modelKey = "LEGACY_CHECK_API_KEY"
	t.Setenv(modelKey, "")
	if _, err := creds.Upsert(modelKey, credential.ScopeProject, "first", credential.Source{}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.Upsert(modelKey, credential.ScopeGlobal, "", credential.Source{
		Kind: credential.SourceLiteral, Value: "fake-global-key", DestinationEnv: modelKey,
	}, false); err != nil {
		t.Fatal(err)
	}
	profile := runtimeprofile.Profile{Provider: runtimeprofile.ProviderClaudeCode}
	req := runner.ProjectionRequest{
		Owner: owner.NewTaskContract("first-task", "first", ""), Credentials: creds,
		ModelSnapshot: &modelprovider.Snapshot{APIKeyEnv: modelKey}, BlackboardMode: modeskill.ModeWorkingGraph,
	}
	materialized, err := runner.MaterializeLaunchCredentials(profile, req)
	if err != nil {
		t.Fatal(err)
	}
	if materialized[modelKey] != "fake-global-key" {
		t.Fatal("expected the inherited Model Provider key")
	}
	if _, err := creds.Upsert(modelKey, credential.ScopeGlobal, "", credential.Source{}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.Upsert(modelKey, credential.ScopeProject, "first", credential.Source{
		Kind: credential.SourceLiteral, Value: "fake-project-key", DestinationEnv: modelKey,
	}, false); err != nil {
		t.Fatal(err)
	}
	materialized, err = runner.MaterializeLaunchCredentials(profile, req)
	if err != nil {
		t.Fatal(err)
	}
	if materialized[modelKey] != "fake-project-key" {
		t.Fatal("expected the enabled project Model Provider key")
	}
}

func TestProjectCredentialsDoNotReplaceClaudeNativeAuth(t *testing.T) {
	creds := newGlobalEnvTestService(t)
	const modelKey = "EXAMPLE_PROVIDER_API_KEY"
	t.Setenv(modelKey, "fake-model-key")
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if _, err := creds.Upsert("project-"+name, credential.ScopeProject, "first", credential.Source{
			Kind: credential.SourceLiteral, Value: "fake-project-key", DestinationEnv: name,
		}, false); err != nil {
			t.Fatal(err)
		}
	}
	profile := runtimeprofile.Profile{Provider: runtimeprofile.ProviderClaudeCode}
	req := runner.ProjectionRequest{
		Owner: owner.NewTaskContract("first-task", "first", ""), Credentials: creds,
		ModelSnapshot: &modelprovider.Snapshot{APIKeyEnv: modelKey}, BlackboardMode: modeskill.ModeWorkingGraph,
	}
	materialized, err := runner.MaterializeLaunchCredentials(profile, req)
	if err != nil {
		t.Fatal(err)
	}
	req.MaterializedCredentials = materialized
	env, err := runner.ClaudeProcessEnv(profile, req)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		if env[name] != "fake-model-key" {
			t.Errorf("%s does not contain the selected Model Provider key", name)
		}
	}
}

func TestPreparedProjectCredentialsUseOnlyTheTaskOwner(t *testing.T) {
	creds := newGlobalEnvTestService(t)
	for _, row := range []struct {
		scope           credential.Scope
		id, dest, value string
	}{
		{credential.ScopeGlobal, "", "GLOBAL_ENV", "global-value"},
		{credential.ScopeProject, "first", "PROJECT_ENV", "first-value"},
		{credential.ScopeProject, "second", "PROJECT_ENV", "second-value"},
	} {
		if _, err := creds.Upsert("example", row.scope, row.id, credential.Source{
			Kind: credential.SourceLiteral, Value: row.value, DestinationEnv: row.dest,
		}, false); err != nil {
			t.Fatal(err)
		}
	}

	for _, test := range []struct {
		owner           owner.Contract
		global, project string
	}{
		{owner.NewTaskContract("first-task", "first", ""), "", "first-value"},
		{owner.NewTaskContract("second-task", "second", ""), "", "second-value"},
		{owner.NewSessionContract("session", ""), "global-value", ""},
	} {
		profile := runtimeprofile.Profile{Provider: runtimeprofile.ProviderCodex}
		prepared, err := runner.PrepareConfigProjection(profile, runner.ConfigProjectionInput{
			ProjectionRequest: runner.ProjectionRequest{Owner: test.owner, Credentials: creds, BlackboardMode: modeskill.ModeWorkingGraph},
		})
		if err != nil {
			t.Fatal(err)
		}
		got := prepared.Credentials()
		if got["GLOBAL_ENV"] != test.global || got["PROJECT_ENV"] != test.project {
			t.Errorf("unexpected credential snapshot for %s", test.owner.ID)
		}
	}
}
