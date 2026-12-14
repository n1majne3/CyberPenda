package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/session"
	"pentest/internal/steering"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

type turnQueueFixture struct {
	server   *Server
	provider *fakeprovider.Session
	kind     owner.Kind
	id       string
	base     string
}

func forEachTurnQueue(t *testing.T, run func(*testing.T, turnQueueFixture)) {
	t.Helper()
	for _, runner := range []task.Runner{task.RunnerHost, task.RunnerSandbox} {
		for _, kind := range []owner.Kind{owner.KindTask, owner.KindSession} {
			t.Run(string(runner)+"/"+string(kind), func(t *testing.T) {
				run(t, newTurnQueueFixture(t, kind, runner))
			})
		}
	}
}

func newTurnQueueFixture(t *testing.T, kind owner.Kind, runner task.Runner) turnQueueFixture {
	t.Helper()
	if kind == owner.KindSession {
		server, provider, session := newSessionControlFixture(t, 0, session.Runner(runner))
		return turnQueueFixture{server, provider, kind, session.ID, "/api/sessions/" + session.ID}
	}
	provider := fakeprovider.New(fakeprovider.Config{
		SessionID: "queue-thread",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InTurnSteer: true, InterruptThenReplace: true,
		},
	})
	closed := make(chan struct{})
	t.Cleanup(func() { close(closed) })
	factory := &activitySessionFactory{session: provider, adapter: runtime.NewProviderSessionRunAdapter(provider, closed), runner: runner, provider: runtimeprofile.ProviderCodex}
	server, created, _ := newRuntimeActivityFixture(t, runtimeprofile.ProviderCodex, runner, factory)
	launchActivityTask(t, server, created)
	waitForProviderRequests(t, provider, 1)
	return turnQueueFixture{server, provider, kind, created.ID, "/api/projects/" + created.ProjectID + "/tasks/" + created.ID}
}

func (f turnQueueFixture) post(t *testing.T, path, key, body string, want int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, f.base+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	f.server.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s returned %d, want %d: %.300s", path, key, w.Code, want, w.Body.String())
	}
}

func (f turnQueueFixture) queue(t *testing.T, key string) {
	t.Helper()
	f.post(t, "/steer/queue?delivery=next_turn", key, `{"directive":`+quoteJSON(key)+`}`, http.StatusAccepted)
}

func (f turnQueueFixture) record(t *testing.T, key string, want owner.SteeringState) *owner.SteeringRecord {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.Now().Add(3 * time.Second)
	for {
		record, err := f.server.steering.ByRequestID(f.kind, f.id, key)
		if err != nil {
			t.Fatalf("%s has no durable receipt: %v", key, err)
		}
		if record.State == want {
			return record
		}
		if record.State.Terminal() || time.Now().After(deadline) {
			t.Fatalf("%s = %s (%s), want %s", key, record.State, record.ErrorCode, want)
		}
		<-ticker.C
	}
}

func (f turnQueueFixture) complete(t *testing.T) {
	t.Helper()
	turnID := f.provider.TurnState().ActiveTurnID
	if turnID == "" {
		t.Fatal("no active provider turn")
	}
	if err := f.provider.EmitObservation(runtime.ProviderSessionObservation{
		Kind: runtime.ProviderSessionObservationTurnCompleted, ProviderTurnID: turnID, Status: "completed",
	}); err != nil {
		t.Fatal(err)
	}
}

func (f turnQueueFixture) pending(t *testing.T) []string {
	t.Helper()
	w := httptest.NewRecorder()
	f.server.ServeHTTP(w, httptest.NewRequest(http.MethodGet, f.base, nil))
	var view struct {
		Controls struct {
			Available  bool `json:"next_turn_available"`
			Deliveries []struct {
				Key   string `json:"request_id"`
				State string `json:"state"`
			} `json:"deliveries"`
		} `json:"runtime_controls"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || w.Code != http.StatusOK || !view.Controls.Available {
		t.Fatalf("read live queue: status=%d err=%v body=%.250s", w.Code, err, w.Body.String())
	}
	var keys []string
	for _, item := range view.Controls.Deliveries {
		if item.State == "pending" {
			keys = append(keys, item.Key)
		}
	}
	return keys
}

func TestNextTurnQueueWaitsForEachTurnAcrossRefreshAndReplay(t *testing.T) {
	forEachTurnQueue(t, func(t *testing.T, f turnQueueFixture) {
		for _, key := range []string{"first", "second", "third", "second"} {
			f.queue(t, key)
			if r := f.record(t, key, owner.SteeringPending); r.SendStartedAt != nil {
				t.Fatalf("fenced %s before the current turn settled", key)
			}
		}
		f.post(t, "/steer/queue?delivery=next_turn", "second", `{"message":"different"}`, http.StatusConflict)
		for i, key := range []string{"first", "second", "third"} {
			if got := strings.Join(f.pending(t), ","); got != []string{"first,second,third", "second,third", "third"}[i] {
				t.Fatalf("reloaded pending messages: %s", got)
			}
			if got := len(f.provider.LastRequests()); got != i+1 {
				t.Fatalf("provider received %d requests before completion %d", got, i+1)
			}
			f.complete(t)
			f.record(t, key, owner.SteeringApplied)
			requests := f.provider.LastRequests()
			if len(requests) != i+2 || requests[i+1].Message != key || requests[i+1].TurnKind != runtime.RuntimeTurnKindWork {
				t.Fatalf("after %s: %#v", key, requests)
			}
		}
		f.queue(t, "first")
		if len(f.pending(t)) != 0 || len(f.provider.LastRequests()) != 4 {
			t.Fatal("replay duplicated a queued message")
		}
	})
}

func TestNextTurnQueueSelectedDeliveryAndCancellation(t *testing.T) {
	forEachTurnQueue(t, func(t *testing.T, f turnQueueFixture) {
		for _, key := range []string{"first", "second", "third"} {
			f.queue(t, key)
		}
		turn := f.provider.TurnState().ActiveTurnID
		mode := "in_turn_steer"
		if f.kind == owner.KindSession {
			mode = "interrupt_then_replace"
		}
		path := "/steer/queue/control"
		f.post(t, path, "", `{"request_id":"second","action":"`+mode+`","expected_turn_id":"stale"}`, http.StatusConflict)
		f.record(t, "second", owner.SteeringPending)
		body := `{"request_id":"second","action":"` + mode + `","expected_turn_id":` + quoteJSON(turn) + `}`
		f.post(t, path, "", body, http.StatusAccepted)
		r := f.record(t, "second", owner.SteeringApplied)
		if string(r.Mode) != mode || r.ExpectedProviderTurnID != turn {
			t.Fatalf("promoted mode=%s target=%s", r.Mode, r.ExpectedProviderTurnID)
		}
		f.post(t, path, "", body, http.StatusConflict)
		f.post(t, path, "", `{"request_id":"first","action":"cancel"}`, http.StatusOK)
		f.post(t, path, "", `{"request_id":"first","action":"cancel"}`, http.StatusOK)
		if r := f.record(t, "first", owner.SteeringFailed); r.ErrorCode != "operator_canceled" || r.SendStartedAt != nil {
			t.Fatalf("cancellation = %#v", r)
		}
		if got := strings.Join(f.pending(t), ","); got != "third" {
			t.Fatalf("pending after promotion and cancellation: %s", got)
		}
		f.complete(t)
		f.record(t, "third", owner.SteeringApplied)
		if calls := f.provider.LastRequests(); len(calls) != 3 || calls[1].Message != "second" || calls[2].Message != "third" {
			t.Fatalf("provider calls: %#v", calls)
		}
	})
}

func TestNextTurnQueueStopAndReplay(t *testing.T) {
	forEachTurnQueue(t, func(t *testing.T, f turnQueueFixture) {
		f.queue(t, "stopped")
		f.post(t, "/stop", "", `{}`, http.StatusOK)
		f.queue(t, "stopped")
		r := f.record(t, "stopped", owner.SteeringFailed)
		if r.SendStartedAt != nil || r.ErrorCode != owner.SteeringReasonOwnerStopped || len(f.provider.LastRequests()) != 1 {
			t.Fatalf("stopped receipt: %#v", r)
		}
		f.post(t, "/steer/queue?delivery=next_turn", "late", `{"message":"late"}`, http.StatusConflict)
	})
}

func TestNextTurnQueueDoesNotBlockLiveSteers(t *testing.T) {
	f := newTurnQueueFixture(t, owner.KindTask, task.RunnerHost)
	turn := f.provider.TurnState().ActiveTurnID
	f.queue(t, "later")
	for _, key := range []string{"now1", "now2"} {
		f.post(t, "/steer", key, `{"message":`+quoteJSON(key)+`}`, http.StatusAccepted)
		if r := f.record(t, key, owner.SteeringApplied); r.Mode != owner.SteeringModeInTurnSteer || r.ExpectedProviderTurnID != turn {
			t.Fatalf("%s changed the running turn", key)
		}
	}
	f.complete(t)
	f.record(t, "later", owner.SteeringApplied)
	if calls := f.provider.LastRequests(); len(calls) != 4 || calls[3].RequestID != "later" {
		t.Fatalf("provider calls: %#v", calls)
	}
}

func TestQueueRestartSettlesBeforeAndAfterSendFence(t *testing.T) {
	root := t.TempDir()
	cfg := Config{DBPath: filepath.Join(root, "queue.db"), RuntimeRoot: root, DisableBuiltinSkills: true}
	s, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.sessions.Create(session.CreateRequest{Input: "test restart"})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"unknown", "waiting"} {
		r, err := s.steering.Accept(t.Context(), owner.KindSession, created.ID, steering.AcceptRequest{
			RequestID: key, SessionID: "original", Message: key, Mode: owner.SteeringModeSendTurn, ClientSelectionIdentity: "{}",
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if key == "unknown" {
			if _, err := s.steering.MarkDispatchStarted(t.Context(), r.ID, "old", time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		reopened, err := NewServer(cfg)
		if err != nil {
			t.Fatal(err)
		}
		waiting, err := reopened.steering.ByRequestID(owner.KindSession, created.ID, "waiting")
		if err != nil || waiting.State != owner.SteeringFailed || waiting.SendStartedAt != nil {
			t.Errorf("unbound pre-fence request = %#v, %v", waiting, err)
		}
		unknown, err := reopened.steering.ByRequestID(owner.KindSession, created.ID, "unknown")
		if err != nil || unknown.State != owner.SteeringActionRequired || unknown.ErrorCode != owner.SteeringReasonDeliveryAmbiguous {
			t.Errorf("post-fence request = %#v, %v", unknown, err)
		}
		if err := reopened.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProviderDisconnectAfterSendIsAmbiguous(t *testing.T) {
	for _, err := range []error{io.EOF, io.ErrUnexpectedEOF, io.ErrClosedPipe, runtime.ErrProviderSessionClosed, runtime.ErrSandboxBridgeClosed, runtime.ErrHostBridgeClosed} {
		failure := classifyNativeSteerFailure(&runtime.ProviderSessionOperationError{Mode: runtime.ProviderSessionModeSendTurn, Cause: err})
		if failure.state != owner.SteeringActionRequired || failure.reason != owner.SteeringReasonDeliveryAmbiguous {
			t.Errorf("transport loss %v became %s/%s", err, failure.state, failure.reason)
		}
	}
}

func TestNextTurnQueueAppliesModelOnlyOnDelivery(t *testing.T) {
	forEachTurnQueue(t, func(t *testing.T, f turnQueueFixture) {
		model := func() string {
			w := httptest.NewRecorder()
			f.server.ServeHTTP(w, httptest.NewRequest(http.MethodGet, f.base, nil))
			var view struct {
				Controls struct {
					Selection struct {
						Model string `json:"model"`
					} `json:"turn_selection"`
				} `json:"runtime_controls"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || w.Code != http.StatusOK {
				t.Fatalf("view: %v / %d", err, w.Code)
			}
			return view.Controls.Selection.Model
		}
		initial := model()
		f.post(t, "/steer/queue?delivery=next_turn", "new-model", `{"message":"new model","model":"gpt-strong"}`, http.StatusAccepted)
		if got := model(); got != initial {
			t.Fatalf("queued model applied early: %s -> %s", initial, got)
		}
		f.complete(t)
		f.record(t, "new-model", owner.SteeringApplied)
		if got := model(); got != "gpt-strong" {
			t.Fatalf("model after delivery = %s", got)
		}
		if got := f.provider.LastRequests()[1].Model; got != "gpt-strong" {
			t.Fatalf("wire model = %s", got)
		}
	})
}

func TestNextTurnQueueRejectsChangedIntentAndAttachment(t *testing.T) {
	f := newTurnQueueFixture(t, owner.KindSession, task.RunnerHost)
	f.queue(t, "queued")
	f.post(t, "/steer", "queued", `{"message":"queued"}`, http.StatusConflict)
	for index, contents := range []string{"v1", "v1", "v2"} {
		request := multipartSessionRequest(t, http.MethodPost, f.base+"/steer/queue?delivery=next_turn",
			`{"message":"review notes"}`, "notes.txt", contents)
		request.Header.Set("Idempotency-Key", "upload")
		response := httptest.NewRecorder()
		f.server.ServeHTTP(response, request)
		want := http.StatusAccepted
		if index == 2 {
			want = http.StatusConflict
		}
		if response.Code != want {
			t.Errorf("attachment %d status = %d, want %d", index, response.Code, want)
		}
	}
	if got := strings.Join(f.pending(t), ","); got != "queued,upload" {
		t.Fatalf("after attachment replay: %s", got)
	}
}

func TestNextTurnQueuePromotionNeverSilentlyInterrupts(t *testing.T) {
	f := newTurnQueueFixture(t, owner.KindTask, task.RunnerHost)
	f.queue(t, "note")
	record := f.record(t, "note", owner.SteeringPending)
	record.Mode = owner.SteeringModeInTurnSteer
	record.ExpectedProviderTurnID = "target"
	adapter := f.server.steeringAdapterFor(*record)
	transport := &scriptedSteerExecutorTransport{onSend: func(_ context.Context, request runtime.SandboxBridgeRequest) (runtime.SandboxBridgeResponse, error) {
		if request.Method != "turn/steer" {
			t.Fatalf("promotion sent an unrequested %s", request.Method)
		}
		return runtime.SandboxBridgeResponse{Error: json.RawMessage(`{"code":-32601,"message":"Method not found"}`)}, nil
	}}
	provider := runtime.NewCodexProviderSession(runtime.CodexProviderSessionConfig{
		ThreadID: record.SessionID, ActiveTurnID: "target", Transport: transport,
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InTurnSteer: true, InterruptThenReplace: true},
	})
	_, err := provider.SteerInTurn(t.Context(), adapter.providerRequest(record), nil)
	if !errors.Is(err, runtime.ErrProviderMethodUnavailable) {
		t.Fatalf("unsupported same-turn promotion: %v", err)
	}
}

func TestNextTurnQueueStopCancelsIdleWaiter(t *testing.T) {
	forEachTurnQueue(t, func(t *testing.T, f turnQueueFixture) {
		f.queue(t, "pending-stop")
		server := f.server
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		deadline := time.Now().Add(3 * time.Second)
		for {
			server.controlMu.Lock()
			waiting := server.waitingForIdle[f.id] && !server.activeControls[f.id] && server.queuedProviderControls[f.id] == 0
			ctx := server.providerTaskContexts[f.id]
			server.controlMu.Unlock()
			if waiting {
				f.post(t, "/stop", "", `{}`, http.StatusOK)
				if ctx.Err() == nil {
					t.Fatal("Stop left the previous runtime's queue waiter active")
				}
				if r := f.record(t, "pending-stop", owner.SteeringFailed); r.SendStartedAt != nil || r.ErrorCode != owner.SteeringReasonOwnerStopped {
					t.Fatalf("stopped request: %s, send started: %v", r.ErrorCode, r.SendStartedAt)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("queue did not release control while waiting")
			}
			<-ticker.C
		}
	})
}
