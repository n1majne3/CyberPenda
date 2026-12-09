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

func TestPiAssemblerRedactsExactCredentialEnvValuesWithoutSecretShapedNames(t *testing.T) {
	secret := "opaque-custom-credential-value"
	bridge := &recordingDSHSetupBridge{
		result: `{"session_id":"native-1","session_path":"/task/runtime-home/pi/agent/sessions/native-1.jsonl"}`,
		closed: make(chan struct{}), terminated: make(chan struct{}),
	}
	setup, err := (piAssembler{plugins: runtimeplugin.MustBuiltinRegistry()}).Setup(context.Background(), bridge, providerSessionAssembly{request: ProviderSessionLaunchRequest{
		Provider: runtimeprofile.ProviderPi, Runner: "sandbox",
		Facts: ProviderSessionLaunchFacts{
			Workdir: "/task/workdir", HostTaskRoot: "/host/task",
			Env: map[string]string{"MIMO": secret}, CredentialEnvNames: []string{"MIMO"},
		},
	}})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	piSession, ok := setup.Session.(*runtime.PiProviderSession)
	if !ok {
		t.Fatalf("session type = %T", setup.Session)
	}
	var got []map[string]any
	piSession.SetEventSink(func(_ task.EventKind, payload task.EventPayload) { got = append(got, map[string]any(payload)) })
	params, err := json.Marshal(map[string]any{"session_id": "native-1", "line": `{"agentId":"child-1","type":"assistant","message":{"role":"assistant","content":"` + secret + `"}}`})
	if err != nil {
		t.Fatal(err)
	}
	piSession.HandleEvent(runtime.SandboxBridgeEvent{Method: "pi/subagent_output", Params: params}, nil)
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
}
