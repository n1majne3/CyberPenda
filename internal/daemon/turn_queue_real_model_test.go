package daemon

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pentest/internal/modelprovider"
	"pentest/internal/owner"
	"pentest/internal/project"
	"pentest/internal/runner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/transcript"
)

const liveModelTimeout = 90 * time.Second

type liveModelGate struct {
	model, token, endpoint string
	receipts               chan string
	release                chan struct{}
}

func newLiveModelGate(t *testing.T, model string) *liveModelGate {
	t.Helper()
	addr := net.ParseIP(os.Getenv("CYBERPENDA_QUEUE_BIND"))
	if !addr.IsPrivate() && !addr.IsLoopback() {
		t.Fatal("CYBERPENDA_QUEUE_BIND must be a local private IP reachable from the sandbox")
	}
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: addr})
	if err != nil {
		t.Fatal(err)
	}
	g := &liveModelGate{
		model: model, token: rand.Text(), endpoint: "http://" + listener.Addr().String(),
		receipts: make(chan string, 32), release: make(chan struct{}),
	}
	server := &http.Server{Handler: g, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 120 * time.Second}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })
	return g
}

func (g *liveModelGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || (r.Header.Get("Authorization") != "Bearer "+g.token && r.Header.Get("X-Api-Key") != g.token) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/v1/responses", "/v1/messages", "/v1/chat/completions":
	default:
		http.NotFound(w, r)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	var payload struct {
		Model string `json:"model"`
	}
	if err != nil || json.Unmarshal(raw, &payload) != nil || payload.Model != g.model {
		http.Error(w, "unexpected model", 400)
		g.receipts <- "rejected model " + payload.Model
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), liveModelTimeout)
	defer cancel()
	upstream, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:3425"+r.URL.Path, bytes.NewReader(raw))
	if err != nil {
		http.Error(w, "request", 400)
		return
	}
	upstream.Header.Set("Content-Type", "application/json")
	for _, key := range []string{"Accept", "Anthropic-Version", "Anthropic-Beta"} {
		if value := r.Header.Get(key); value != "" {
			upstream.Header.Set(key, value)
		}
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(upstream)
	if err != nil {
		http.Error(w, "gateway", 502)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		g.receipts <- fmt.Sprintf("Magpie %s HTTP %d", r.URL.Path, resp.StatusCode)
		http.Error(w, "unexpected status", resp.StatusCode)
		return
	}
	last := ""
	lastIndex := -1
	for _, label := range []string{"ALPHA", "BRAVO", "CHARLIE", "DELTA", "ECHO", "FOXTROT", "GOLF", "HOTEL", "INDIA", "JULIET", "KILO", "pending-exit"} {
		if pos := bytes.LastIndex(raw, []byte("check-"+label)); pos > lastIndex {
			last = label
			lastIndex = pos
		}
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	reader := bufio.NewReader(resp.Body)
	modelName := []byte(strings.ToLower(strings.TrimPrefix(g.model, "litellm/")))
	confirmed := false
	for {
		line, readErr := reader.ReadBytes('\n')
		if !confirmed && bytes.Contains(bytes.ToLower(line), modelName) {
			confirmed = true
			g.receipts <- last + " " + r.URL.Path
			switch last {
			case "GOLF", "KILO":
				<-ctx.Done()
				return
			case "BRAVO", "DELTA":
				select {
				case <-g.release:
				case <-ctx.Done():
					return
				}
			}
		}
		if len(line) > 0 {
			if _, err := w.Write(line); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
		if readErr != nil {
			if !confirmed && ctx.Err() == nil {
				g.receipts <- "missing model identity in " + r.URL.Path
			}
			return
		}
	}
}

func (g *liveModelGate) wait(t *testing.T, label string) {
	t.Helper()
	timer := time.NewTimer(liveModelTimeout)
	defer timer.Stop()
	for {
		select {
		case receipt := <-g.receipts:
			t.Logf("real inference: %s", receipt)
			if strings.HasPrefix(receipt, label+" ") {
				return
			}
			if !strings.HasPrefix(receipt, " ") {
				t.Fatalf("waiting for %s, got %s", label, receipt)
			}
		case <-timer.C:
			t.Fatalf("no inference for %s", label)
		}
	}
}

func livePrompt(label string) string {
	return "Local text-only QA. Do not use tools, files, or network. Use the last check label in this message. " +
		"On resume the final Harness Steering label supersedes the original goal. " +
		"Reply only with that uppercase label followed immediately by 9321, without a prefix or punctuation. check-" + label
}

func newLiveModelOwner(t *testing.T, kind owner.Kind, provider runtimeprofile.Provider, g *liveModelGate) sandboxQueueProbe {
	t.Helper()
	cli, image := sandboxEngine(t)
	root := t.TempDir()
	prod := NewProductionProviderSessionFactory(ProductionProviderSessionFactoryConfig{Docker: runtime.DockerCLISandboxBridgeDocker{ContainerCLI: cli}, Diagnostics: func(line string) {
		if strings.Contains(strings.ToLower(line), "error") {
			t.Logf("provider: %.160s", strings.ReplaceAll(line, g.token, "[redacted]"))
		}
	}})
	noProxy := []string{"-e", "NO_PROXY=" + os.Getenv("CYBERPENDA_QUEUE_BIND"), "-e", "no_proxy=" + os.Getenv("CYBERPENDA_QUEUE_BIND")}
	factory := ProviderSessionFactoryFunc(func(ctx context.Context, r ProviderSessionLaunchRequest) (ProviderSessionBinding, error) {
		args := sandboxBridgeTestArgs(r.Facts.SandboxCreateArgs)
		r.Facts.SandboxCreateArgs = slices.Insert(args, 1, noProxy...)
		return prod.Open(ctx, r)
	})
	s, err := NewServer(Config{DBPath: filepath.Join(root, "db"), RuntimeRoot: filepath.Join(root, "runs"), DisableBuiltinSkills: true, ProviderSessionFactory: factory, ContainerCLI: cli, SandboxImage: image})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	SetPreflightContainerRunnerForTest(s, func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && (args[0] == "run" || args[0] == "create") {
			args = slices.Insert(args, 1, noProxy...)
		}
		return runner.DefaultCommandRunner(ctx, name, args...)
	})
	protocol := modelprovider.ProtocolOpenAIChatCompletions
	base := g.endpoint + "/v1"
	switch provider {
	case runtimeprofile.ProviderCodex:
		protocol = modelprovider.ProtocolOpenAIResponses
	case runtimeprofile.ProviderClaudeCode:
		protocol = modelprovider.ProtocolAnthropicMessages
		base = g.endpoint
	}
	mp, err := s.modelProviders.Create(modelprovider.CreateRequest{Name: "Local QA", Endpoints: []modelprovider.Endpoint{{Protocol: protocol, BaseURL: base}}, Catalog: modelprovider.Catalog{Manual: []string{g.model}, DefaultModel: g.model}})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(mp.APIKeyEnv, g.token)
	profile, err := s.profiles.Create("Live QA", provider, runtimeprofile.Fields{ModelProviderID: mp.ID, ModelOverride: g.model, DefaultRunner: "sandbox"})
	if err != nil {
		t.Fatal(err)
	}
	route := "/api/sessions"
	fields := map[string]any{"runtime_profile_id": profile.ID, "runner": "sandbox", "run_controls": map[string]any{"blackboard_mode": "disabled", "container_cli": cli}}
	if kind == owner.KindTask {
		created, err := s.projects.Create("Local QA", "", project.Scope{Domains: []string{"example.invalid"}}, project.Defaults{})
		if err != nil {
			t.Fatal(err)
		}
		route = "/api/projects/" + created.ID + "/tasks"
		fields["type"] = task.TypePentest
		fields["goal"] = livePrompt("ALPHA")
	} else {
		fields["input"] = livePrompt("ALPHA")
	}
	raw, _ := json.Marshal(fields)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, route, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	s.ServeHTTP(w, req)
	var created struct {
		ID string `json:"id"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.ID == "" {
		var failure struct {
			Error     string `json:"error"`
			Preflight struct {
				Checks []struct{ Name, Status, Detail string }
			} `json:"preflight"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &failure)
		for _, check := range failure.Preflight.Checks {
			if check.Status != "pass" {
				t.Logf("preflight %s: %.220s", check.Name, strings.ReplaceAll(check.Detail, g.token, "[redacted]"))
			}
		}
		t.Fatalf("create %s: %d %.200s", kind, w.Code, strings.ReplaceAll(failure.Error, g.token, "[redacted]"))
	}
	return sandboxQueueProbe{turnQueueFixture: turnQueueFixture{server: s, kind: kind, id: created.ID, base: route + "/" + created.ID}, cli: cli}
}

func (p sandboxQueueProbe) waitAnswer(t *testing.T, label string) {
	t.Helper()
	started := time.Now()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	deadline := started.Add(liveModelTimeout)
	for {
		provider, bound := p.server.steeringProvider(p.kind, p.id)
		if !bound || sessionOffline(provider) {
			t.Fatalf("lost provider before %s", label)
		}
		busy := providerSessionTurnState(provider).TurnBusy()
		if !busy || time.Now().After(deadline) {
			w := httptest.NewRecorder()
			p.server.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p.base+"/transcript", nil))
			var page struct {
				Entries []transcript.Entry `json:"entries"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK {
				t.Fatalf("read transcript: %v, HTTP %d", err, w.Code)
			}
			var answers int
			for _, entry := range page.Entries {
				if entry.Kind != transcript.KindMessage || entry.Role != transcript.RoleAssistant {
					continue
				}
				answers++
				if !busy && strings.Contains(entry.Text, label+"9321") {
					t.Logf("assistant reply verified: %s after %s", label, time.Since(started).Round(time.Millisecond))
					return
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("missing final output %s, busy=%t, assistant messages=%d", label, busy, answers)
			}
		}
		<-ticker.C
	}
}

func TestSandboxRealModelControls(t *testing.T) {
	runRealModelScenarios(t, false)
}

func TestSandboxRealModelBrowser(t *testing.T) {
	if os.Getenv("CYBERPENDA_QUEUE_BROWSER") != "1" {
		t.Skip("requires a built web client and Playwright Chromium")
	}
	runRealModelScenarios(t, true)
}

func runRealModelScenarios(t *testing.T, browser bool) {
	t.Helper()
	model := os.Getenv("CYBERPENDA_QUEUE_MODEL")
	if os.Getenv("CYBERPENDA_QUEUE_SANDBOX") != "1" || !strings.HasPrefix(model, "litellm/") {
		t.Skip("requires a Magpie LiteLLM route")
	}
	for _, provider := range []runtimeprofile.Provider{runtimeprofile.ProviderCodex, runtimeprofile.ProviderClaudeCode, runtimeprofile.ProviderPi, runtimeprofile.ProviderDSH} {
		for _, kind := range []owner.Kind{owner.KindTask, owner.KindSession} {
			t.Run(string(provider)+"/"+string(kind), func(t *testing.T) {
				g := newLiveModelGate(t, model)
				p := newLiveModelOwner(t, kind, provider, g)
				g.wait(t, "ALPHA")
				p.waitAnswer(t, "ALPHA")
				p.queueModelPrompt(t, "BRAVO")
				g.wait(t, "BRAVO")
				if browser {
					cid, _, _ := p.identity(t)
					runQueueBrowser(t, p.turnQueueFixture, provider == runtimeprofile.ProviderCodex)
					assertSandboxRemoved(t, p.cli, cid)
					return
				}
				testLiveQueueAndResume(t, p, g, provider)
			})
		}
	}
}

func (p sandboxQueueProbe) queueModelPrompt(t *testing.T, label string) {
	t.Helper()
	p.post(t, "/steer/queue?delivery=next_turn", label, `{"directive":`+quoteJSON(livePrompt(label))+`}`, http.StatusAccepted)
}

func testLiveQueueAndResume(t *testing.T, p sandboxQueueProbe, g *liveModelGate, provider runtimeprofile.Provider) {
	t.Helper()
	kind := p.kind
	cid, native, turn := p.identity(t)
	for _, key := range []string{"CHARLIE", "DELTA", "ECHO", "ECHO"} {
		p.queueModelPrompt(t, key)
	}
	if got := strings.Join(p.pending(t), ","); got != "CHARLIE,DELTA,ECHO" {
		t.Fatalf("pending order: %s", got)
	}
	mode := "interrupt_then_replace"
	if provider == runtimeprofile.ProviderCodex {
		mode = "in_turn_steer"
	}
	promote := func(target string, want int) {
		t.Helper()
		p.post(t, "/steer/queue/control", "", `{"request_id":"DELTA","action":"`+mode+`","expected_turn_id":`+quoteJSON(target)+`}`, want)
	}
	promote("stale", http.StatusConflict)
	p.post(t, "/steer/queue/control", "", `{"request_id":"CHARLIE","action":"cancel"}`, http.StatusOK)
	promote(turn, http.StatusAccepted)
	p.record(t, "DELTA", owner.SteeringApplied)
	if provider == runtimeprofile.ProviderCodex {
		if _, _, got := p.identity(t); got != turn {
			t.Fatal("Codex steer replaced the turn")
		}
		p.post(t, "/steer", "forced", `{"message":`+quoteJSON(livePrompt("DELTA"))+`,"force_replace":true}`, http.StatusAccepted)
		p.record(t, "forced", owner.SteeringApplied)
	}
	g.wait(t, "DELTA")
	if next, thread, got := p.identity(t); next != cid || thread != native || got == turn {
		t.Fatal("replacement lost container or session, or kept old turn")
	}
	p.queueModelPrompt(t, "FOXTROT")
	close(g.release)
	g.wait(t, "ECHO")
	g.wait(t, "FOXTROT")
	p.record(t, "ECHO", owner.SteeringApplied)
	p.record(t, "FOXTROT", owner.SteeringApplied)
	for _, label := range []string{"DELTA", "ECHO", "FOXTROT"} {
		p.waitAnswer(t, label)
	}
	p.queueModelPrompt(t, "GOLF")
	g.wait(t, "GOLF")
	p.queueModelPrompt(t, "HOTEL")
	p.post(t, "/stop", "", `{}`, http.StatusOK)
	if r := p.record(t, "HOTEL", owner.SteeringFailed); r.SendStartedAt != nil || r.ErrorCode != owner.SteeringReasonOwnerStopped {
		t.Fatalf("stop: %s", r.ErrorCode)
	}
	assertSandboxRemoved(t, p.cli, cid)
	resume := `{"input":` + quoteJSON(livePrompt("INDIA")) + `}`
	if kind == owner.KindTask {
		p.post(t, "/steer", "resume", `{"directive":`+quoteJSON(livePrompt("INDIA"))+`}`, http.StatusOK)
		resume = `{}`
	}
	p.post(t, "/resume", "", resume, http.StatusAccepted)
	g.wait(t, "INDIA")
	p.waitAnswer(t, "INDIA")
	p.queueModelPrompt(t, "JULIET")
	g.wait(t, "JULIET")
	p.waitAnswer(t, "JULIET")
	resumed, thread, _ := p.currentIdentity(t)
	if resumed == cid || thread != native || len(p.pending(t)) != 0 {
		t.Fatal("resume did not restore the native session in a fresh container with an empty queue")
	}
	p.queueModelPrompt(t, "KILO")
	g.wait(t, "KILO")
	p.queueModelPrompt(t, "pending-exit")
	if err := exec.CommandContext(t.Context(), p.cli, "kill", resumed).Run(); err != nil {
		t.Fatalf("simulate provider loss: %v", err)
	}
	assertSandboxRemoved(t, p.cli, resumed)
	if r := p.record(t, "pending-exit", owner.SteeringFailed); r.SendStartedAt != nil || r.ErrorCode == owner.SteeringReasonOwnerStopped {
		t.Fatalf("unexpected exit: %s", r.ErrorCode)
	}
}
