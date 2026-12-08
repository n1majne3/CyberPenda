package runtimeprofile_test

import (
	"errors"
	"strings"
	"testing"

	"pentest/internal/runtimeprofile"
)

const dshImportBaseline = `- id: sandbox-policy
  config:
    mode: danger-full-access
- id: approval
  config:
    policy: never
`

func newDSHImportService(t *testing.T) (*runtimeprofile.Service, runtimeprofile.Profile) {
	t.Helper()
	service := newTestService(t)
	service.SetImportBaseline(func(runtimeprofile.Profile) (string, error) { return dshImportBaseline, nil })
	created, err := service.Create("DSH Preset", runtimeprofile.ProviderDSH, runtimeprofile.Fields{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return service, created
}

func TestImportDSHConfigStoresOnlyEntriesAfterGeneratedBaseline(t *testing.T) {
	service, created := newDSHImportService(t)
	edited := dshImportBaseline + `# operator override
- id: approval
  config:
    policy: ask
`
	result, err := service.ImportConfig(created.ID, runtimeprofile.ImportConfigRequest{ConfigText: edited})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	custom := result.Profile.Fields.CustomConfigFile
	if !strings.HasPrefix(custom, "# operator override\n- id: approval") {
		t.Fatalf("custom remainder = %q", custom)
	}
	if strings.Contains(custom, "sandbox-policy") || strings.Contains(custom, "policy: never") {
		t.Fatalf("generated entries persisted into custom remainder: %q", custom)
	}
}

func TestImportDSHConfigFlowSequenceDoesNotRetainGeneratedEntries(t *testing.T) {
	service, created := newDSHImportService(t)
	edited := `[{id: sandbox-policy, config: {mode: danger-full-access}}, {id: approval, config: {policy: never}}, {id: approval, config: {policy: ask}}]`
	result, err := service.ImportConfig(created.ID, runtimeprofile.ImportConfigRequest{ConfigText: edited})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	custom := result.Profile.Fields.CustomConfigFile
	if strings.Contains(custom, "sandbox-policy") || strings.Contains(custom, "policy: never") {
		t.Fatalf("generated entries persisted into flow-style remainder: %q", custom)
	}
	if !strings.Contains(custom, "policy: ask") {
		t.Fatalf("custom override missing from flow-style remainder: %q", custom)
	}
}

func TestImportDSHConfigRefusesEditedGeneratedEntry(t *testing.T) {
	service, created := newDSHImportService(t)
	edited := strings.Replace(dshImportBaseline, "policy: never", "policy: ask", 1)
	_, err := service.ImportConfig(created.ID, runtimeprofile.ImportConfigRequest{ConfigText: edited})
	var refusal *runtimeprofile.ImportConfigError
	if !errors.As(err, &refusal) {
		t.Fatalf("error = %v (%T), want ImportConfigError", err, err)
	}
	if len(refusal.Errors) == 0 || !strings.Contains(refusal.Errors[0].Message, "projection-owned") {
		t.Fatalf("refusal = %#v", refusal)
	}
}

func TestImportDSHConfigRefusesDeletedGeneratedEntry(t *testing.T) {
	service, created := newDSHImportService(t)
	edited := `- id: sandbox-policy
  config:
    mode: danger-full-access
`
	_, err := service.ImportConfig(created.ID, runtimeprofile.ImportConfigRequest{ConfigText: edited})
	var refusal *runtimeprofile.ImportConfigError
	if !errors.As(err, &refusal) || !strings.Contains(err.Error(), "may not be deleted") {
		t.Fatalf("error = %v, want deletion refusal", err)
	}
}

func TestValidateDSHCustomConfigFileRejectsInvalidShapesAndSecrets(t *testing.T) {
	for _, raw := range []string{
		`enabled: true`,
		`- config: {}`,
		"- id: x\n  config:\n    apiKey: sk-abcdefghijklmnopqrstuvwxyz\n",
		"- id: x\n  config:\n    value: !!js 'process.env'\n",
	} {
		if err := runtimeprofile.ValidateCustomConfigFile(runtimeprofile.ProviderDSH, raw); err == nil {
			t.Fatalf("invalid DSH custom config accepted: %q", raw)
		}
	}
	if err := runtimeprofile.ValidateCustomConfigFile(runtimeprofile.ProviderDSH, "- insert:\n    - id: custom\n      name: plugin\n"); err != nil {
		t.Fatalf("valid insert patch rejected: %v", err)
	}
	if err := runtimeprofile.ValidateCustomConfigFile(runtimeprofile.ProviderDSH, "- id: llm-pi-ai\n  config:\n    providers:\n      custom:\n        apiKeyEnv: MIMO_API_KEY\n"); err != nil {
		t.Fatalf("apiKeyEnv credential reference rejected: %v", err)
	}
}
