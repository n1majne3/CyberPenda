package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

func serveHostDSHSetup(t *testing.T, starter *productionFactoryHostStarter, sessionPath string) {
	t.Helper()
	go func() {
		scanner := bufio.NewScanner(starter.inputR)
		for scanner.Scan() {
			var request runtime.SandboxBridgeRequest
			_ = json.Unmarshal(scanner.Bytes(), &request)
			result := `{"ok":true}`
			if request.Method == "dsh/session_start" {
				result = `{"session_id":"host-dsh-1","session_path":` + quoteJSON(sessionPath) + `}`
			}
			_, _ = io.WriteString(starter.outputW, `{"jsonrpc":"2.0","id":"`+request.ID+`","result":`+result+"}\n")
		}
	}()
}

func TestProductionProviderSessionFactoryOpensHostDSHThroughACPBridge(t *testing.T) {
	starter := newProductionFactoryHostStarter()
	bridgePath := "/opt/cyberpenda/bin/pentest-provider-bridge"
	dshHome := t.TempDir()
	sessionPath := filepath.Join(dshHome, "--work--", "host-dsh-1", "session.v4.jsonl.zstd")
	serveHostDSHSetup(t, starter, sessionPath)
	factory := NewProductionProviderSessionFactory(ProductionProviderSessionFactoryConfig{
		HostStarter: starter, HostBridgeCommand: bridgePath,
	})

	binding, err := factory.Open(context.Background(), ProviderSessionLaunchRequest{
		Owner: owner.NewTaskContract("host-dsh-task", "project-test", ""), Continuation: owner.Continuation{ID: "host-dsh-cont", OwnerID: "host-dsh-task"},
		Provider: runtimeprofile.ProviderDSH, Runner: task.RunnerHost,
		Facts: ProviderSessionLaunchFacts{
			ProviderBinary: "/usr/local/bin/dsh", SettingsPath: "/work/runtime-home/dsh/cyberpenda.patch.yml",
			Workdir: "/work", Env: map[string]string{"DSH_HOME": dshHome, "DEEPSEEK_API_KEY": "sk-projected-dsh"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer binding.Session.Close(context.Background())
	if binding.Session.SessionID() != "host-dsh-1" {
		t.Fatalf("session id = %q", binding.Session.SessionID())
	}
	capabilities := binding.Session.Capabilities()
	if !capabilities.PersistentSession || !capabilities.SendTurn || !capabilities.InterruptTurn ||
		!capabilities.InterruptThenReplace || !capabilities.PermissionResponse || !capabilities.ResumeSession {
		t.Fatalf("capabilities = %#v", capabilities)
	}
	if capabilities.InTurnSteer {
		t.Fatal("host DSH advertised in-turn steering")
	}
	spec := starter.lastSpec()
	if spec.Program != bridgePath {
		t.Fatalf("host bridge program = %q", spec.Program)
	}
	joined := strings.Join(append([]string{spec.Program}, spec.Args...), " ")
	want := bridgePath + " --provider dsh --mcp-config /work/runtime-home/dsh/mcp.json -- /usr/local/bin/dsh --patch /work/runtime-home/dsh/cyberpenda.patch.yml --profile acp"
	if !strings.Contains(joined, want) {
		t.Fatalf("host dsh bridge argv = %q, want fragment %q", joined, want)
	}
	for _, forbidden := range []string{"inspect target", "deepseek-chat", "--json"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("one-shot or model data leaked into ACP argv %q", joined)
		}
	}
	if spec.Env["DSH_HOME"] != dshHome || spec.Env["DEEPSEEK_API_KEY"] != "sk-projected-dsh" {
		t.Fatalf("host env not preserved: %#v", spec.Env)
	}

	rebound, err := factory.Open(context.Background(), ProviderSessionLaunchRequest{
		Owner: owner.NewTaskContract("host-dsh-task", "project-test", ""), Continuation: owner.Continuation{ID: "host-dsh-cont-2", OwnerID: "host-dsh-task"},
		Provider: runtimeprofile.ProviderDSH, Runner: task.RunnerHost,
		Facts: ProviderSessionLaunchFacts{Workdir: "/work", SettingsPath: "/work/runtime-home/dsh/cyberpenda.patch.yml", Env: map[string]string{"DSH_HOME": dshHome}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rebound.Session != binding.Session {
		t.Fatal("host DSH factory replaced Task session on second Open")
	}
	starter.mu.Lock()
	starts := len(starter.specs)
	starter.mu.Unlock()
	if starts != 1 {
		t.Fatalf("host process starts = %d, want 1", starts)
	}
}

func TestProductionProviderSessionFactoryHostDSHCloseKillsProcessGroupAndRemovesMCPConfig(t *testing.T) {
	starter := newProductionFactoryHostStarter()
	dshHome := t.TempDir()
	mcpPath := filepath.Join(dshHome, "mcp.json")
	if err := os.WriteFile(mcpPath, []byte(`{"mcpServers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(dshHome, "--work--", "host-dsh-clean", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte("session"), 0o600); err != nil {
		t.Fatal(err)
	}
	serveHostDSHSetup(t, starter, sessionPath)
	factory := NewProductionProviderSessionFactory(ProductionProviderSessionFactoryConfig{
		HostStarter: starter, HostBridgeCommand: "/bridge/provider",
	})
	binding, err := factory.Open(context.Background(), ProviderSessionLaunchRequest{
		Owner: owner.NewTaskContract("host-dsh-clean", "project-test", ""), Continuation: owner.Continuation{ID: "c1", OwnerID: "host-dsh-clean"},
		Provider: runtimeprofile.ProviderDSH, Runner: task.RunnerHost,
		Facts: ProviderSessionLaunchFacts{Workdir: "/work", SettingsPath: "/work/runtime-home/dsh/cyberpenda.patch.yml", Env: map[string]string{"DSH_HOME": dshHome}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := binding.Session.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	starter.mu.Lock()
	killed := starter.killed
	starter.mu.Unlock()
	if !killed {
		t.Fatal("host DSH close did not kill process group")
	}
	if _, err := os.Stat(mcpPath); !os.IsNotExist(err) {
		t.Fatalf("mcp config must be removed after close, err=%v", err)
	}
	if _, err := os.Stat(sessionPath); err != nil {
		t.Fatalf("native session artifact should remain for cross-process recovery: %v", err)
	}
}
