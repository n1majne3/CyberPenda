package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pentest/internal/execution"
)

func TestSandboxExecutionHandlesLive(t *testing.T) {
	if os.Getenv("PENTEST_SANDBOX_EXECUTION_SMOKE") != "1" {
		t.Skip("run PENTEST_SANDBOX_EXECUTION_SMOKE=1 for container acceptance")
	}
	image := os.Getenv("PENTEST_SANDBOX_IMAGE")
	if image == "" {
		image = "cyberpenda-sandbox-smoke:ci"
	}
	cli := os.Getenv("PENTEST_CONTAINER_CLI")
	if cli == "" {
		cli = "docker"
	}
	root := t.TempDir()
	for _, dir := range []string{"workdir", "artifacts"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(Config{Version: "smoke", DBPath: filepath.Join(root, "test.db"), RuntimeRoot: filepath.Join(root, "runs"), AuthToken: "operator", DisableBuiltinSkills: true, ContainerCLI: cli})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	api := &http.Server{Handler: server, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = api.Serve(listener) }()
	defer api.Close()

	name := "pentest-exec-smoke-" + strings.ReplaceAll(strings.ToLower(strings.TrimSpace(fmt.Sprintf("%d", time.Now().UnixNano()))), "-", "")
	token := "execution-smoke-token"
	apiURL := fmt.Sprintf("http://127.0.0.1:%d", listener.Addr().(*net.TCPAddr).Port)
	create := exec.Command(cli, "create", "--name", name, "--network", "host",
		"-e", "PENTEST_API_URL",
		"-e", "PENTEST_INTERFACE_TOKEN",
		"-e", "PENTEST_PROJECT_ID",
		"-e", "PENTEST_TASK_ID",
		"-e", "PENTEST_CONTINUATION_ID",
		"-v", root+":/task", "-w", "/task/workdir", image, "sh", "-c", "sleep 300")
	create.Env = append(os.Environ(),
		"PENTEST_API_URL="+apiURL,
		"PENTEST_INTERFACE_TOKEN="+token,
		"PENTEST_PROJECT_ID=project-smoke",
		"PENTEST_TASK_ID=task-smoke",
		"PENTEST_CONTINUATION_ID=cont-smoke")
	createOut, err := create.CombinedOutput()
	if err != nil {
		t.Fatalf("create container: %v\n%s", err, createOut)
	}
	containerID := strings.TrimSpace(string(createOut))
	t.Cleanup(func() { _ = exec.Command(cli, "rm", "-f", containerID).Run() })
	if out, err := exec.Command(cli, "start", containerID).CombinedOutput(); err != nil {
		t.Fatalf("start container: %v\n%s", err, out)
	}
	if _, err := server.db.Exec(`INSERT INTO task_continuations (
		id, task_id, number, runtime_profile_id, runtime_provider, runner, status, container_id, started_at, updated_at
	) VALUES ('cont-smoke','task-smoke',1,'profile','pi','sandbox','running',?, '2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`, containerID); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(token))
	if _, err := server.db.Exec(`INSERT INTO blackboard_continuation_grants (
		grant_id, token_hash, project_id, task_id, continuation_id, runtime_config_version_id,
		runtime_profile_id, runtime_plugin_id, runner, actor_id, access_mode, issued_at
	) VALUES ('grant-smoke',?,?,?,?,?,?,?,?,?,?,?)`,
		hex.EncodeToString(sum[:]), "project-smoke", "task-smoke", "cont-smoke", "config", "profile", "pi", "sandbox", "actor", "full", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	base := apiURL + "/api/v2/projects/project-smoke/tasks/task-smoke/executions"
	call := func(method, target string, payload any) (int, execution.Record) {
		t.Helper()
		var reader *bytes.Reader
		if payload == nil {
			reader = bytes.NewReader(nil)
		} else {
			raw, _ := json.Marshal(payload)
			reader = bytes.NewReader(raw)
		}
		req, err := http.NewRequest(method, target, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var record execution.Record
		_ = json.NewDecoder(response.Body).Decode(&record)
		return response.StatusCode, record
	}
	createExecution := func(command string) execution.Record {
		t.Helper()
		status, record := call(http.MethodPost, base, execution.CreateInput{Command: command, Cwd: "/task/workdir"})
		if status != http.StatusCreated {
			t.Fatalf("create status %d record %+v", status, record)
		}
		return record
	}
	waitTerminal := func(id string) execution.Record {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		for {
			status, record := call(http.MethodGet, base+"/"+id, nil)
			if status != http.StatusOK {
				t.Fatalf("status read %d", status)
			}
			if execution.Terminal(record.Status) {
				return record
			}
			select {
			case <-ctx.Done():
				t.Fatalf("execution %s did not finish: %+v", id, record)
			case <-time.After(150 * time.Millisecond):
			}
		}
	}

	large := createExecution(`i=0; while [ $i -lt 700 ]; do echo output-line-$i-0123456789; i=$((i+1)); done; echo done`)
	completed := waitTerminal(large.ID)
	if completed.Status != execution.StatusCompleted || completed.OutputBytes <= execution.PreviewLimitBytes || !completed.OutputTruncated || len(completed.Preview) > execution.PreviewLimitBytes {
		t.Fatalf("large output record: %+v", completed)
	}
	artifactHostPath := filepath.Join(root, strings.TrimPrefix(completed.ArtifactPath, "/task/"))
	info, err := os.Stat(artifactHostPath)
	if err != nil || info.Size() != completed.OutputBytes {
		t.Fatalf("artifact mismatch stat=%v err=%v record=%+v", info, err, completed)
	}

	cliOut, err := exec.Command(cli, "exec", containerID, "pentestctl", "exec", "run", "--cwd", "/task/workdir", "--", "echo cli-ok").CombinedOutput()
	if err != nil || !strings.Contains(string(cliOut), "cli-ok") || !strings.Contains(string(cliOut), "[execution exec_") {
		t.Fatalf("pentestctl exec run err=%v output=%s", err, cliOut)
	}

	backgroundHandle := createExecution(`sleep 62 & echo background-started`)
	background := waitTerminal(backgroundHandle.ID)
	if background.Status != execution.StatusCompleted || background.CleanupStatus != execution.CleanupProcessGroupReaped {
		t.Fatalf("background record: %+v", background)
	}
	if out, _ := exec.Command(cli, "exec", containerID, "sh", "-c", "ps | grep '[s]leep 62' || true").CombinedOutput(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("background process group still exists: %s", out)
	}

	canceledHandle := createExecution(`sleep 60`)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, current := call(http.MethodGet, base+"/"+canceledHandle.ID, nil)
		if current.Status == execution.StatusRunning {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	status, _ := call(http.MethodPost, base+"/"+canceledHandle.ID+"/cancel", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("cancel status %d", status)
	}
	canceled := waitTerminal(canceledHandle.ID)
	if canceled.Status != execution.StatusCanceled || canceled.CleanupStatus != execution.CleanupProcessGroupReaped {
		t.Fatalf("cancel record: %+v", canceled)
	}
	if out, _ := exec.Command(cli, "exec", containerID, "sh", "-c", "ps | grep '[s]leep 60' || true").CombinedOutput(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("canceled process group still exists: %s", out)
	}

	reapHandle := createExecution(`sleep 61`)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, current := call(http.MethodGet, base+"/"+reapHandle.ID, nil)
		if current.Status == execution.StatusRunning {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	reports, err := server.executions.StopOwner(t.Context(), execution.OwnerKindTask, "task-smoke")
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0].Status != "reaped" {
		t.Fatalf("cleanup reports: %+v", reports)
	}
	reaped := waitTerminal(reapHandle.ID)
	if reaped.Status != execution.StatusCanceled {
		t.Fatalf("owner cleanup record: %+v", reaped)
	}
	if out, _ := exec.Command(cli, "exec", containerID, "sh", "-c", "ps | grep '[s]leep 61' || true").CombinedOutput(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("owner cleanup process group still exists: %s", out)
	}
	if out, err := exec.Command(cli, "exec", containerID, "rm", "-rf", "/task/artifacts/executions").CombinedOutput(); err != nil {
		t.Fatalf("remove smoke artifacts: %v\n%s", err, out)
	}
}
