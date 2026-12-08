package daemon

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/modelprovider"
	"pentest/internal/project"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

func TestNativeSteerRequestTracksReasoningEffortPresence(t *testing.T) {
	for _, test := range []struct {
		name    string
		body    string
		present bool
	}{
		{name: "empty value present", body: `{"message":"x","reasoning_effort":""}`, present: true},
		{name: "key absent", body: `{"message":"x"}`, present: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(test.body))
			var input nativeSteerRequest
			if err := decodeOptionalJSON(req, &input); err != nil {
				t.Fatal(err)
			}
			if input.ReasoningEffortPresent != test.present {
				t.Fatalf("presence = %v, want %v", input.ReasoningEffortPresent, test.present)
			}
		})
	}
}

func TestDSHNativeSteerKeepsUnspecifiedEffortWithoutRuntimeControls(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	projectRecord, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	provider, err := server.modelProviders.Create(modelprovider.CreateRequest{
		Name: "Local", BaseURL: "http://127.0.0.1:18080/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog:   modelprovider.Catalog{Manual: []string{"qwen-test"}, DefaultModel: "qwen-test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("DSH", runtimeprofile.ProviderDSH, runtimeprofile.Fields{
		ModelProviderID: provider.ID, ModelOverride: "qwen-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{
		ProjectID: projectRecord.ID, Type: task.TypePentest, Goal: "inspect", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox,
		RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.AppendEvent(created.ID, task.EventKindConversation, task.EventPayload{
		"model_provider_id": provider.ID, "model": "qwen-test", "requested_reasoning_effort": "",
	}); err != nil {
		t.Fatal(err)
	}

	selection, err := server.currentTurnSelection(created)
	if err != nil {
		t.Fatal(err)
	}
	if selection.RequestedReasoningEffort != "" {
		t.Fatalf("current effort = %q, want unspecified", selection.RequestedReasoningEffort)
	}
	resolved, ok := server.resolveNativeTurnSelection(httptest.NewRecorder(), created, taskContinuationSelectionInput{ReasoningEffortPresent: true})
	if !ok {
		t.Fatal("native selection rejected")
	}
	if resolved.RequestedReasoningEffort != "" {
		t.Fatalf("resolved effort = %q, want unspecified", resolved.RequestedReasoningEffort)
	}
}

func TestDSHNativeSteerEmptyEffortResetsExplicitEffort(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	projectRecord, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	provider, err := server.modelProviders.Create(modelprovider.CreateRequest{
		Name: "Local", BaseURL: "http://127.0.0.1:18080/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog:   modelprovider.Catalog{Manual: []string{"qwen-test"}, DefaultModel: "qwen-test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("DSH", runtimeprofile.ProviderDSH, runtimeprofile.Fields{
		ModelProviderID: provider.ID, ModelOverride: "qwen-test", ReasoningEffort: "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{
		ProjectID: projectRecord.ID, Type: task.TypePentest, Goal: "inspect", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox,
		RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox),
	})
	if err != nil {
		t.Fatal(err)
	}

	resolved, ok := server.resolveNativeTurnSelection(httptest.NewRecorder(), created, taskContinuationSelectionInput{ReasoningEffortPresent: true})
	if !ok {
		t.Fatal("native selection rejected")
	}
	if resolved.RequestedReasoningEffort != "" {
		t.Fatalf("resolved effort = %q, want reset to unspecified", resolved.RequestedReasoningEffort)
	}
	inherited, ok := server.resolveNativeTurnSelection(httptest.NewRecorder(), created, taskContinuationSelectionInput{})
	if !ok {
		t.Fatal("native selection without effort key rejected")
	}
	if inherited.RequestedReasoningEffort != "high" {
		t.Fatalf("omitted effort = %q, want inherited high", inherited.RequestedReasoningEffort)
	}
}

func TestDSHQueuedEmptyEffortSelectionWritesProviderDefault(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	projectRecord, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	provider, err := server.modelProviders.Create(modelprovider.CreateRequest{
		Name: "Local", BaseURL: "http://127.0.0.1:18080/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog:   modelprovider.Catalog{Manual: []string{"qwen-test"}, DefaultModel: "qwen-test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("DSH", runtimeprofile.ProviderDSH, runtimeprofile.Fields{
		ModelProviderID: provider.ID, ModelOverride: "qwen-test", ReasoningEffort: "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{
		ProjectID: projectRecord.ID, Type: task.TypePentest, Goal: "inspect", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox,
		RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox),
	})
	if err != nil {
		t.Fatal(err)
	}

	input := taskContinuationSelectionInput{ReasoningEffortPresent: true}
	if !server.continuationSelectionInputHasSelection(created, input) {
		t.Fatal("present empty effort must count as a selection")
	}
	prepared, ok := server.prepareSelectedRuntimeConfig(httptest.NewRecorder(), created, input)
	if !ok {
		t.Fatal("selection config rejected")
	}
	snapshot, err := decodeRuntimeSnapshot(prepared.Config)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.TurnSelection.ReasoningEffort != "" {
		t.Fatalf("snapshot effort = %q, want provider-default unspecified", snapshot.TurnSelection.ReasoningEffort)
	}
}
