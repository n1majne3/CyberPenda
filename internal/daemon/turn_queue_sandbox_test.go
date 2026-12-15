package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pentest/internal/owner"
	"pentest/internal/runner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
	"pentest/internal/session"
	"pentest/internal/task"
)

type sandboxQueueProbe struct {
	turnQueueFixture
	dir, cli      string
	requestNumber int
}

func sandboxEngine(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("CYBERPENDA_QUEUE_SANDBOX") != "1" {
		t.Skip("requires a local CyberPenda sandbox image")
	}
	cli, image := os.Getenv("PENTEST_CONTAINER_CLI"), os.Getenv("PENTEST_SANDBOX_IMAGE")
	if cli == "" || image == "" {
		t.Fatal("PENTEST_CONTAINER_CLI and PENTEST_SANDBOX_IMAGE are required")
	}
	return cli, image
}

func isolatedSandboxArgs(args []string) []string {
	return slices.Insert(sandboxBridgeTestArgs(args), 1, "--network=none")
}

func sandboxBridgeTestArgs(args []string) []string {
	flags := []string{"create", "--pull=never"}
	if binary := os.Getenv("CYBERPENDA_QUEUE_BRIDGE"); binary != "" {
		flags = append(flags, "--mount", "type=bind,src="+runner.FormatContainerHostPath(binary)+",dst=/usr/local/bin/pentest-provider-bridge,readonly")
	}
	return append(flags, args[1:]...)
}

func newSandboxQueueProbe(t *testing.T, kind owner.Kind) sandboxQueueProbe {
	t.Helper()
	cli, image := sandboxEngine(t)
	dir := t.TempDir()
	script, err := os.ReadFile(filepath.Join("..", "..", "verification", "runtime-steering", "sandbox_probe.py"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.py"), script, 0600); err != nil {
		t.Fatal(err)
	}
	prod := NewProductionProviderSessionFactory(ProductionProviderSessionFactoryConfig{
		Docker:      runtime.DockerCLISandboxBridgeDocker{ContainerCLI: cli},
		Diagnostics: func(line string) { t.Logf("sandbox: %.260s", line) },
	})
	factory := ProviderSessionFactoryFunc(func(ctx context.Context, request ProviderSessionLaunchRequest) (ProviderSessionBinding, error) {
		if request.Runner != task.RunnerSandbox || request.Provider != runtimeprofile.ProviderCodex {
			return ProviderSessionBinding{}, fmt.Errorf("unexpected launch %s/%s", request.Runner, request.Provider)
		}
		args := request.Facts.SandboxCreateArgs
		if len(args) < 3 || args[len(args)-2] != image || args[len(args)-1] != "codex" {
			return ProviderSessionBinding{}, fmt.Errorf("expected the configured sandbox image followed by codex")
		}
		args = slices.Insert(args, len(args)-1, "/probe/server.py")
		args = slices.Insert(args, 1, "--mount", "type=bind,src="+runner.FormatContainerHostPath(dir)+",dst=/probe", "--entrypoint", "python3")
		request.Facts.SandboxCreateArgs = isolatedSandboxArgs(args)
		binding, err := prod.Open(ctx, request)
		if err != nil {
			t.Logf("open sandbox bridge: %v", err)
		}
		return binding, err
	})
	probe := sandboxQueueProbe{dir: dir, cli: cli}
	if kind == owner.KindTask {
		server, created, _ := newRuntimeActivityFixture(t, runtimeprofile.ProviderCodex, task.RunnerSandbox, factory)
		server.containerCLI = cli
		server.sandboxImage = image
		SetPreflightContainerRunnerForTest(server, ReadySandboxPreflightProbeForTest)
		launchActivityTask(t, server, created)
		probe.turnQueueFixture = turnQueueFixture{server: server, kind: kind, id: created.ID, base: "/api/projects/" + created.ProjectID + "/tasks/" + created.ID}
	} else {
		server, created := launchControlSession(t, 0, session.RunnerSandbox, Config{ProviderSessionFactory: factory, ContainerCLI: cli, SandboxImage: image})
		probe.turnQueueFixture = turnQueueFixture{server: server, kind: kind, id: created.ID, base: "/api/sessions/" + created.ID}
	}
	return probe
}

func (p sandboxQueueProbe) readReceipt(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join(p.dir, name)
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.Now().Add(30 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil && len(data) > 0 {
			return data
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for model receipt %s: %v", name, err)
		}
		<-ticker.C
	}
}

func (p *sandboxQueueProbe) waitRequest(t *testing.T, message string) string {
	t.Helper()
	for {
		p.requestNumber++
		data := p.readReceipt(t, fmt.Sprintf("%d.json", p.requestNumber))
		var input struct {
			Model string          `json:"model"`
			Last  json.RawMessage `json:"last"`
		}
		if err := json.Unmarshal(data, &input); err != nil {
			t.Fatal(err)
		}
		last := string(input.Last)
		if strings.Contains(last, message) {
			return input.Model
		}
		if message != "replace-note" || !(strings.Contains(last, "inline-note") || strings.Contains(last, "inline-again")) {
			t.Fatalf("request %d (%s) does not contain %q in last input %.150s", p.requestNumber, input.Model, message, last)
		}
		t.Logf("Codex sent a model request for same-turn input before replacement (request %d)", p.requestNumber)
	}
}

func (p sandboxQueueProbe) releaseRequest(t *testing.T) {
	t.Helper()
	name := fmt.Sprintf("release-%d", p.requestNumber)
	if err := os.WriteFile(filepath.Join(p.dir, name), nil, 0600); err != nil {
		t.Fatal(err)
	}
}

func (p sandboxQueueProbe) identity(t *testing.T) (string, string, string) {
	t.Helper()
	cid, native, turn := p.currentIdentity(t)
	if turn == "" {
		t.Fatal("missing active turn")
	}
	return cid, native, turn
}

func (p sandboxQueueProbe) currentIdentity(t *testing.T) (string, string, string) {
	t.Helper()
	var cid, native string
	var bound runtime.ProviderSession
	if p.kind == owner.KindTask {
		active, err := p.server.tasks.ActiveContinuation(p.id)
		if err != nil || active == nil {
			t.Fatalf("active task: %v", err)
		}
		cid, native = active.ContainerID, active.NativeSessionID
		bound, _ = p.server.providerSessions.get(p.id)
	} else {
		active, err := p.server.sessions.ActiveContinuation(p.id)
		if err != nil || active == nil {
			t.Fatalf("active session: %v", err)
		}
		cid, native = active.ContainerID, active.NativeSessionID
		bound, _ = p.server.sessionProviderSessions.get(p.id)
	}
	if bound == nil || cid == "" || native != bound.SessionID() {
		t.Fatalf("missing container or thread metadata: container=%q native=%q", cid, native)
	}
	return cid, native, providerSessionTurnState(bound).ActiveTurnID
}

func assertSandboxRemoved(t *testing.T, cli, cid string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		out, err := exec.CommandContext(ctx, cli, "ps", "-a", "--no-trunc", "--filter", "id="+cid, "--format", "{{.ID}}").Output()
		if err != nil {
			t.Fatalf("check cleanup: %v", err)
		}
		if len(strings.TrimSpace(string(out))) == 0 {
			return
		}
		<-ticker.C
	}
}

func TestSandboxRuntimeTurnQueueLive(t *testing.T) {
	for _, kind := range []owner.Kind{owner.KindTask, owner.KindSession} {
		t.Run(string(kind), func(t *testing.T) {
			p := newSandboxQueueProbe(t, kind)
			p.waitRequest(t, "")
			cid, thread, turn := p.identity(t)
			for _, key := range []string{"drop-note", "inline-note", "after-note", "after-note"} {
				p.queue(t, key)
			}
			if got := strings.Join(p.pending(t), ","); got != "drop-note,inline-note,after-note" {
				t.Fatalf("reloaded queue %s", got)
			}
			control := "/steer/queue/control"
			promote := func(key, mode, target string, status int) {
				t.Helper()
				p.post(t, control, "", `{"request_id":"`+key+`","action":"`+mode+`","expected_turn_id":`+quoteJSON(target)+`}`, status)
			}
			promote("inline-note", "in_turn_steer", "stale", http.StatusConflict)
			promote("inline-note", "in_turn_steer", turn, http.StatusAccepted)
			p.record(t, "inline-note", owner.SteeringApplied)
			p.post(t, "/steer", "inline-again", `{"message":"inline-again"}`, http.StatusAccepted)
			p.record(t, "inline-again", owner.SteeringApplied)
			if _, _, live := p.identity(t); live != turn {
				t.Fatal("steer replaced original turn")
			}
			p.post(t, control, "", `{"request_id":"drop-note","action":"cancel"}`, http.StatusOK)
			p.post(t, "/steer/queue?delivery=next_turn", "replace", `{"message":"replace-note","model":"gpt-strong"}`, http.StatusAccepted)
			promote("replace", "interrupt_then_replace", turn, http.StatusAccepted)
			p.record(t, "replace", owner.SteeringApplied)
			if model := p.waitRequest(t, "replace-note"); model != "gpt-strong" {
				t.Fatalf("replacement model %q", model)
			}
			if next, native, live := p.identity(t); next != cid || native != thread || live == turn {
				t.Fatal("replacement did not keep container and thread with a new turn")
			}
			p.queue(t, "last-note")
			p.releaseRequest(t)
			p.record(t, "after-note", owner.SteeringApplied)
			afterModel := p.waitRequest(t, "after-note")
			p.record(t, "last-note", owner.SteeringPending)
			if kind == owner.KindSession {
				if afterModel != "gpt-session" {
					t.Fatalf("original queued model = %q", afterModel)
				}
				_, _, target := p.identity(t)
				promote("last-note", "interrupt_then_replace", target, http.StatusAccepted)
			} else {
				p.releaseRequest(t)
			}
			p.record(t, "last-note", owner.SteeringApplied)
			if model := p.waitRequest(t, "last-note"); model != "gpt-strong" {
				t.Fatalf("last queued model = %q", model)
			}
			if kind == owner.KindSession {
				p.checkSessionModel(t, "gpt-strong")
			} else {
				p.triggerTaskRecovery(t)
				if model := p.waitRequest(t, noProgressRecoveryMessage); model != "gpt-strong" {
					t.Fatalf("recovery model = %q", model)
				}
			}
			p.queue(t, "stopped-note")
			p.post(t, "/stop", "", `{}`, http.StatusOK)
			if r := p.record(t, "stopped-note", owner.SteeringFailed); r.SendStartedAt != nil || r.ErrorCode != owner.SteeringReasonOwnerStopped {
				t.Fatalf("stopped request: %s, send started: %v", r.ErrorCode, r.SendStartedAt)
			}
			assertSandboxRemoved(t, p.cli, cid)
			resumeBody := `{}`
			if kind == owner.KindSession {
				resumeBody = `{"input":"resume-note"}`
			}
			p.post(t, "/resume", "resume-note", resumeBody, http.StatusAccepted)
			p.waitRequest(t, "")
			resumed, native, resumedTurn := p.identity(t)
			if resumed == cid || native != thread || len(p.pending(t)) != 0 {
				t.Fatal("resume lost thread identity, reused a stopped container or replayed its queue")
			}
			p.queue(t, "before-exit")
			p.post(t, "/steer", "lost-ack", `{"message":"accepted before disconnect"}`, http.StatusAccepted)
			unknown := p.record(t, "lost-ack", owner.SteeringActionRequired)
			if unknown.SendStartedAt == nil || unknown.ErrorCode != owner.SteeringReasonDeliveryAmbiguous {
				t.Fatalf("lost acknowledgement: %s, send started: %v", unknown.ErrorCode, unknown.SendStartedAt)
			}
			accepted := p.readReceipt(t, "accepted-before-exit")
			if string(accepted) != resumedTurn {
				t.Fatal("Codex acknowledged a different turn")
			}
			if r := p.record(t, "before-exit", owner.SteeringFailed); r.SendStartedAt != nil || r.ErrorCode == owner.SteeringReasonOwnerStopped {
				t.Fatalf("unexpected exit: %s, send started: %v", r.ErrorCode, r.SendStartedAt)
			}
			assertSandboxRemoved(t, p.cli, resumed)
		})
	}
}

func TestSandboxProviderLifecycleLive(t *testing.T) {
	cli, image := sandboxEngine(t)
	for _, provider := range []runtimeprofile.Provider{runtimeprofile.ProviderCodex, runtimeprofile.ProviderClaudeCode, runtimeprofile.ProviderPi, runtimeprofile.ProviderDSH} {
		t.Run(string(provider), func(t *testing.T) {
			factory := NewProductionProviderSessionFactory(ProductionProviderSessionFactoryConfig{
				Docker:      runtime.DockerCLISandboxBridgeDocker{ContainerCLI: cli},
				Diagnostics: func(line string) { t.Logf("sandbox: %.220s", line) },
			})
			server, created, _ := newRuntimeActivityFixture(t, provider, task.RunnerSandbox, factory)
			server.containerCLI, server.sandboxImage = cli, image
			plan, err := server.buildTaskLaunchPlanWithBinding(created, "hello", "", "", "", nil, &taskLaunchPlan{BlackboardProjection: runner.BlackboardProjectionOmitted})
			if err != nil {
				t.Fatal(err)
			}
			plan.Facts.SandboxCreateArgs = isolatedSandboxArgs(plan.Facts.SandboxCreateArgs)
			req := ProviderSessionLaunchRequest{
				Owner:        owner.NewTaskContract(created.ID, created.ProjectID, ""),
				Continuation: owner.Continuation{ID: "first", OwnerID: created.ID},
				Provider:     provider, Runner: task.RunnerSandbox, Facts: plan.Facts,
			}
			ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
			defer cancel()
			first, err := factory.Open(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = first.Session.Close(context.Background()) })
			bridge, ok := factory.bridges.Get(created.ID)
			if !ok || bridge.ContainerID() == "" || first.Session.SessionID() == "" {
				t.Fatal("missing container or native identity")
			}
			req.Continuation.ID = "second"
			rebound, err := factory.Open(ctx, req)
			if err != nil || rebound.Session != first.Session || rebound.Adapter != first.Adapter {
				t.Fatalf("rebind failed: %v", err)
			}
			if err := rebound.Session.Close(ctx); err != nil {
				t.Fatal(err)
			}
			assertSandboxRemoved(t, cli, bridge.ContainerID())
		})
	}
}
