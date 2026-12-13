package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

func TestCodexAssemblerRedactsExactCredentialEnvValuesInTerminalError(t *testing.T) {
	secret := "opaque-custom-codex-credential"
	bridge := &recordingDSHSetupBridge{
		result: `{"thread":{"id":"thread-1"}}`,
		closed: make(chan struct{}), terminated: make(chan struct{}),
	}
	setup, err := (codexAssembler{plugins: runtimeplugin.MustBuiltinRegistry()}).Setup(context.Background(), bridge, providerSessionAssembly{request: ProviderSessionLaunchRequest{
		Provider: runtimeprofile.ProviderCodex, Runner: "sandbox",
		Facts: ProviderSessionLaunchFacts{
			Workdir: "/task/workdir", HostTaskRoot: "/host/task",
			Env: map[string]string{"MIMO": secret}, CredentialEnvNames: []string{"MIMO"},
		},
	}})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	codexSession, ok := setup.Session.(*runtime.CodexProviderSession)
	if !ok {
		t.Fatalf("session type = %T", setup.Session)
	}
	var got []map[string]any
	codexSession.SetEventSink(func(_ task.EventKind, payload task.EventPayload) { got = append(got, map[string]any(payload)) })
	codexSession.HandleEvent(runtime.SandboxBridgeEvent{
		Method: "turn/completed",
		Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-1","status":"failed","error":{"message":"upstream error for ` + secret + `"}}}`),
	}, nil)
	if len(got) != 1 {
		t.Fatalf("events = %#v", got)
	}
	encoded, err := json.Marshal(got[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Fatalf("event leaked exact custom credential env value: %s", encoded)
	}
	if got[0]["error"] != "upstream error for [REDACTED]" {
		t.Fatalf("error = %#v", got[0]["error"])
	}
}
