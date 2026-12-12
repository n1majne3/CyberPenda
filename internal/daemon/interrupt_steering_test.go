package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/project"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

func TestInterruptSteerWithoutBlackboardConsumesInputOnlyOnce(t *testing.T) {
	root := t.TempDir()
	runtimeRoot := filepath.Join(root, "runs")
	factory := ProviderSessionFactoryFunc(func(_ context.Context, req ProviderSessionLaunchRequest) (ProviderSessionBinding, error) {
		args := []string{req.LaunchGoal}
		if req.Continuation.NativeSessionID != "" {
			args = []string{"resume", req.Continuation.NativeSessionID, req.LaunchGoal}
		}
		session := fakeprovider.New(fakeprovider.Config{Capabilities: runtimeplugin.Capabilities{}})
		adapter := runtime.NewCommandAdapter(runtime.CommandAdapterConfig{
			Name: string(req.Provider), Program: req.Facts.ProviderBinary, Args: args,
			Workdir: req.Facts.Workdir, Env: req.Facts.Env,
		})
		return ProviderSessionBinding{Session: session, Adapter: adapter}, nil
	})
	server, err := NewServer(Config{Version: "test", DBPath: filepath.Join(root, "interrupt-steer.db"), RuntimeRoot: runtimeRoot, DisableBuiltinSkills: true, ProviderSessionFactory: factory})
	if err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	createdProject, err := server.projects.Create("Interrupt steer", "", project.Scope{Domains: []string{"steer.test"}}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	binary := filepath.Join(root, "codex-interrupt")
	script := "#!/bin/sh\n" +
		"echo codex-provider:$*\n" +
		"case \"$*\" in *resume*) exit 0 ;; esac\n" +
		"exec sleep 20\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatalf("write Codex test binary: %v", err)
	}
	profile, err := server.profiles.Create("Codex interrupt", runtimeprofile.ProviderCodex, runtimeprofile.Fields{BinaryPath: binary, Model: "gpt-test"})
	if err != nil {
		t.Fatalf("create Runtime Profile: %v", err)
	}
	createdTask, err := server.tasks.Create(task.CreateRequest{
		ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "map the Task Goal before continuing", RuntimeProfileID: profile.ID, Runner: task.RunnerHost,
		RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerHost),
		RunControls:   task.RunControls{BlackboardMode: task.BlackboardModeDisabled},
	})
	if err != nil {
		t.Fatalf("create Task: %v", err)
	}
	plan, err := server.buildTaskLaunchPlan(createdTask, createdTask.Goal, "", "", "")
	if err != nil {
		t.Fatalf("build initial plan: %v", err)
	}
	if err := server.launchTaskInBackground(createdTask, plan, createdTask.Goal); err != nil {
		t.Fatalf("launch initial Continuation: %v", err)
	}
	initialOutput := false
	waitForTaskEvent(t, server, createdTask.ID, func(events []task.Event) bool {
		for _, event := range events {
			text, _ := event.Payload["text"].(string)
			if event.Kind == task.EventKindRuntimeOutput && strings.Contains(text, "codex-provider:") {
				initialOutput = true
			}
		}
		return initialOutput
	})
	if !initialOutput {
		t.Fatal("initial Runtime did not receive its input")
	}
	waitForTaskRunning(t, server, createdTask.ID)
	first, err := server.tasks.LatestContinuation(createdTask.ID)
	if err != nil || first == nil {
		t.Fatalf("read first Continuation: %#v, %v", first, err)
	}
	sessionPath := filepath.Join(runtimeRoot, createdTask.ID, "runtime-home", "codex", "sessions", "2026", "07", "17", "rollout-interrupt.jsonl")
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o700); err != nil {
		t.Fatalf("prepare native session directory: %v", err)
	}
	sessionMeta := `{"timestamp":"2026-07-17T00:00:00Z","type":"session_meta","payload":{"session_id":"sess-interrupt","cwd":"` + runtimeRoot + `"}}` + "\n"
	if err := os.WriteFile(sessionPath, []byte(sessionMeta), 0o600); err != nil {
		t.Fatalf("write native session: %v", err)
	}

	_ = server.providerSessions.remove(createdTask.ID)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+createdProject.ID+"/tasks/"+createdTask.ID+"/steer", strings.NewReader(`{"directive":"continue from the checkpoint"}`))
	request.SetPathValue("id", createdProject.ID)
	request.SetPathValue("task_id", createdTask.ID)
	server.handleSteerTask(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("interrupt steer status = %d, body=%s", response.Code, response.Body.String())
	}
	second, err := server.tasks.LatestContinuation(createdTask.ID)
	if err != nil || second == nil || second.ID == first.ID {
		t.Fatalf("read resumed Continuation: %#v, %v", second, err)
	}
	events, err := server.tasks.Events(createdTask.ID)
	if err != nil {
		t.Fatalf("read interrupt steer Events: %v", err)
	}
	var resumedOutput string
	waitForTaskEvent(t, server, createdTask.ID, func(events []task.Event) bool {
		resumedOutput = ""
		for _, event := range events {
			if event.ContinuationID != second.ID || event.Kind != task.EventKindRuntimeOutput {
				continue
			}
			text, _ := event.Payload["text"].(string)
			if strings.Contains(text, "codex-provider:") {
				resumedOutput += text
			}
		}
		return strings.Contains(resumedOutput, "continue from the checkpoint")
	})
	for _, required := range []string{createdTask.Goal, "continue from the checkpoint"} {
		if !strings.Contains(resumedOutput, required) {
			t.Errorf("resumed Runtime omitted %q: %s", required, resumedOutput)
		}
	}
	events, err = server.tasks.Events(createdTask.ID)
	if err != nil {
		t.Fatalf("read final interrupt steer Events: %v", err)
	}
	appliedCount := 0
	for _, event := range events {
		if event.Kind == task.EventKindSteering && event.Payload["phase"] == "steering_applied" {
			appliedCount++
			if event.ContinuationID != second.ID {
				t.Errorf("steering_applied is outside resumed Continuation: %#v", event)
			}
		}
	}
	if appliedCount != 1 {
		t.Fatalf("steering_applied count = %d, want 1", appliedCount)
	}
	unconsumed, err := server.tasks.UnconsumedHarnessSteering(context.Background(), createdTask.ID)
	if err != nil || len(unconsumed) != 0 {
		t.Fatalf("successful interrupt resume left steering retryable: %#v, %v", unconsumed, err)
	}
}
