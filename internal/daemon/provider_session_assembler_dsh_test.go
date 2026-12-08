package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

type recordingDSHSetupBridge struct {
	mu         sync.Mutex
	requests   []runtime.SandboxBridgeRequest
	result     string
	closed     chan struct{}
	terminated chan struct{}
}

func (b *recordingDSHSetupBridge) Send(_ context.Context, request runtime.SandboxBridgeRequest) (runtime.SandboxBridgeResponse, error) {
	b.mu.Lock()
	b.requests = append(b.requests, request)
	b.mu.Unlock()
	return runtime.SandboxBridgeResponse{ID: request.ID, Result: json.RawMessage(b.result)}, nil
}
func (b *recordingDSHSetupBridge) Close(context.Context) error { return nil }
func (b *recordingDSHSetupBridge) Closed() <-chan struct{}     { return b.closed }
func (b *recordingDSHSetupBridge) Terminated() <-chan struct{} { return b.terminated }
func (b *recordingDSHSetupBridge) lastParams(t *testing.T) map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.requests) == 0 {
		t.Fatal("no setup requests")
	}
	params := map[string]any{}
	if err := json.Unmarshal(b.requests[len(b.requests)-1].Params, &params); err != nil {
		t.Fatal(err)
	}
	return params
}

func TestDSHAssemblerSetupResumesDurableNativeIdentity(t *testing.T) {
	bridge := &recordingDSHSetupBridge{
		result: `{"session_id":"native-1","session_path":"/task/runtime-home/dsh/--task-workdir--/native-1/session.v4.jsonl.zstd"}`,
		closed: make(chan struct{}), terminated: make(chan struct{}),
	}
	setup, err := (dshAssembler{plugins: runtimeplugin.MustBuiltinRegistry()}).Setup(context.Background(), bridge, providerSessionAssembly{request: ProviderSessionLaunchRequest{
		Provider: runtimeprofile.ProviderDSH, Runner: "sandbox",
		Continuation: owner.Continuation{ID: "continuation-1", OwnerID: "owner-1", NativeSessionID: "native-1"},
		Facts:        ProviderSessionLaunchFacts{Workdir: "/task/workdir", HostTaskRoot: "/host/task"},
	}})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	params := bridge.lastParams(t)
	if params["native_session_id"] != "native-1" || params["cwd"] != "/task/workdir" {
		t.Fatalf("setup params = %#v", params)
	}
	if setup.Session.SessionID() != "native-1" {
		t.Fatalf("session id = %q", setup.Session.SessionID())
	}
	wantPath := "/host/task/runtime-home/dsh/--task-workdir--/native-1/session.v4.jsonl.zstd"
	if setup.NativePath != wantPath {
		t.Fatalf("native path = %q, want %q", setup.NativePath, wantPath)
	}
}

func TestDSHAssemblerSetupRejectsChangedResumeIdentity(t *testing.T) {
	bridge := &recordingDSHSetupBridge{
		result: `{"session_id":"different-native","session_path":"/task/runtime-home/dsh/x/session.v4.jsonl.zstd"}`,
		closed: make(chan struct{}), terminated: make(chan struct{}),
	}
	_, err := (dshAssembler{plugins: runtimeplugin.MustBuiltinRegistry()}).Setup(context.Background(), bridge, providerSessionAssembly{request: ProviderSessionLaunchRequest{
		Provider:     runtimeprofile.ProviderDSH,
		Continuation: owner.Continuation{ID: "continuation-1", OwnerID: "owner-1", NativeSessionID: "native-1"},
		Facts:        ProviderSessionLaunchFacts{Workdir: "/task/workdir"},
	}})
	if err == nil || !strings.Contains(err.Error(), "identity changed") {
		t.Fatalf("setup error = %v, want identity changed", err)
	}
}

func TestDSHAssemblerRejectsCustomCLIArguments(t *testing.T) {
	assembler := dshAssembler{
		plugins:       runtimeplugin.MustBuiltinRegistry(),
		sandboxBridge: "/usr/local/bin/pentest-provider-bridge",
		resolveHostBridge: func() (string, error) {
			return "/opt/cyberpenda/bin/pentest-provider-bridge", nil
		},
	}
	assembly := providerSessionAssembly{
		env: map[string]string{"DSH_HOME": "/work/runtime-home/dsh"},
		request: ProviderSessionLaunchRequest{
			Provider: runtimeprofile.ProviderDSH,
			Facts: ProviderSessionLaunchFacts{
				ProviderBinary: "dsh", SettingsPath: "/work/runtime-home/dsh/cyberpenda.patch.yml", CustomArgs: []string{"--verbose"},
			},
		},
	}
	if _, _, err := assembler.HostCommand(assembly); err == nil || !strings.Contains(err.Error(), "accepts no custom CLI arguments") {
		t.Fatalf("host error = %v", err)
	}
	if _, err := assembler.SandboxCommand(assembly); err == nil || !strings.Contains(err.Error(), "accepts no custom CLI arguments") {
		t.Fatalf("sandbox error = %v", err)
	}
}

func TestDSHAssemblerRedactsExactCredentialEnvValuesWithoutSecretShapedNames(t *testing.T) {
	secret := "opaque-custom-credential-value"
	bridge := &recordingDSHSetupBridge{
		result: `{"session_id":"native-1","session_path":"/task/runtime-home/dsh/x/native-1/session.v4.jsonl.zstd"}`,
		closed: make(chan struct{}), terminated: make(chan struct{}),
	}
	setup, err := (dshAssembler{plugins: runtimeplugin.MustBuiltinRegistry()}).Setup(context.Background(), bridge, providerSessionAssembly{request: ProviderSessionLaunchRequest{
		Provider: runtimeprofile.ProviderDSH, Runner: "sandbox",
		Facts: ProviderSessionLaunchFacts{
			Workdir: "/task/workdir", HostTaskRoot: "/host/task",
			Env: map[string]string{"MIMO": secret}, CredentialEnvNames: []string{"MIMO"},
		},
	}})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	dshSession, ok := setup.Session.(*runtime.DSHProviderSession)
	if !ok {
		t.Fatalf("session type = %T", setup.Session)
	}
	var got []map[string]any
	dshSession.SetEventSink(func(_ task.EventKind, payload task.EventPayload) { got = append(got, map[string]any(payload)) })
	text := `{"type":"dsh_acp_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"token ` + secret + `"}}}`
	encoded, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	params, err := json.Marshal(map[string]any{"session_id": "native-1", "turn_id": "turn-1", "stream": "dsh_acp", "text": string(encoded)})
	if err != nil {
		t.Fatal(err)
	}
	dshSession.HandleEvent(runtime.SandboxBridgeEvent{Method: "dsh/runtime_output", Params: params}, nil)
	if len(got) != 1 {
		t.Fatalf("events = %#v", got)
	}
	gotText, _ := got[0]["text"].(string)
	if strings.Contains(gotText, secret) {
		t.Fatalf("event leaked exact custom credential env value: %#v", got[0])
	}
}

func TestProviderSessionBridgeEnvCarriesCredentialNameMetadata(t *testing.T) {
	env := providerSessionBridgeEnv(runtimeprofile.ProviderDSH, ProviderSessionLaunchFacts{
		Env:                map[string]string{"MIMO": "opaque-custom-credential-value"},
		CredentialEnvNames: []string{"MIMO"},
	})
	if env["CYBERPENDA_CREDENTIAL_ENV_NAMES"] != "MIMO" {
		t.Fatalf("bridge env = %#v", env)
	}
	if env["MIMO"] != "opaque-custom-credential-value" {
		t.Fatalf("credential env missing: %#v", env)
	}
}
