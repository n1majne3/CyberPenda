package hostedcontroller

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pentest/internal/orchestrationassets"
)

func runLeaderLock(t *testing.T, args ...string) map[string]any {
	t.Helper()
	script := filepath.Join("..", "orchestrationassets", "assets", "ctf-orchestrator", "scripts", "leader_lock.py")
	command := exec.Command("python3", append([]string{script}, args...)...)
	out, err := command.Output()
	if err != nil {
		t.Fatalf("leader_lock %v: %v", args, err)
	}
	result := map[string]any{}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("leader_lock output is not JSON: %q: %v", out, err)
	}
	return result
}

func TestLeaderLockHelperImplementsTheCASProtocol(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required in the hosted runtime image")
	}
	lock := filepath.Join(t.TempDir(), "graph", "leader.lock")

	if got := runLeaderLock(t, "check", "--lock", lock)["result"]; got != "missing" {
		t.Fatalf("missing lock check = %v", got)
	}
	acquired := runLeaderLock(t, "acquire", "--lock", lock)
	if acquired["result"] != "acquired" || acquired["nonce"] == "" {
		t.Fatalf("acquire = %v", acquired)
	}
	nonce := acquired["nonce"].(string)
	if got := runLeaderLock(t, "check", "--lock", lock)["result"]; got != "fresh" {
		t.Fatalf("fresh check = %v", got)
	}
	if got := runLeaderLock(t, "heartbeat", "--lock", lock, "--nonce", nonce)["result"]; got != "heartbeat-ok" {
		t.Fatalf("owner heartbeat = %v", got)
	}
	if got := runLeaderLock(t, "heartbeat", "--lock", lock, "--nonce", "foreign")["result"]; got != "stolen" {
		t.Fatalf("foreign heartbeat must be reported stolen, got %v", got)
	}

	stale := int(time.Now().Unix()) - 400
	if err := os.WriteFile(lock, []byte(strconv.Itoa(stale)+"\t"+nonce+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runLeaderLock(t, "check", "--lock", lock)["result"]; got != "stale" {
		t.Fatalf("stale check = %v", got)
	}
	if err := os.WriteFile(lock, []byte("garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runLeaderLock(t, "check", "--lock", lock)["result"]; got != "malformed" {
		t.Fatalf("malformed check = %v", got)
	}
}

func TestHostedSkillPublishesTheLeaderLockHelper(t *testing.T) {
	files, err := orchestrationassets.OrchestratorSkillFiles()
	if err != nil {
		t.Fatalf("read orchestration Skill assets: %v", err)
	}
	helper := files["scripts/leader_lock.py"]
	if helper == "" {
		t.Fatal("leader_lock.py must be embedded")
	}
	for _, required := range []string{"check", "acquire", "heartbeat", "stolen", "malformed"} {
		if !strings.Contains(helper, required) {
			t.Fatalf("embedded helper misses %q", required)
		}
	}
	for _, name := range []string{"SKILL.md", "references/graph-protocol.md"} {
		if !strings.Contains(files[name], "leader_lock.py") {
			t.Fatalf("orchestrator prose %s must direct agents to the helper", name)
		}
	}
}
