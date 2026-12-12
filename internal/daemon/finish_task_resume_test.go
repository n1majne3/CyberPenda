package daemon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/task"
)

func TestFinishTaskCompletesLiveIdleRuntimeAndClosesResources(t *testing.T) {
	session, adapter := newFinishSessionPair("finish-session")
	factory := &finishSessionFactory{session: session, adapter: adapter}
	server, created, _ := newFinishTaskFixture(t, factory)
	launchFinishTask(t, server, created)

	detailReq := httptest.NewRequest(http.MethodGet, "/api/projects/"+created.ProjectID+"/tasks/"+created.ID, nil)
	detailResp := httptest.NewRecorder()
	server.ServeHTTP(detailResp, detailReq)
	if detailResp.Code != http.StatusOK {
		t.Fatalf("detail status = %d body %s", detailResp.Code, detailResp.Body.String())
	}
	var before struct {
		RuntimeControls struct {
			FinishAvailable bool `json:"finish_available"`
		} `json:"runtime_controls"`
		RuntimeActivity struct {
			Liveness     string `json:"liveness"`
			TurnActivity string `json:"turn_activity"`
		} `json:"runtime_activity"`
	}
	if err := json.Unmarshal(detailResp.Body.Bytes(), &before); err != nil {
		t.Fatal(err)
	}
	if !before.RuntimeControls.FinishAvailable {
		t.Fatalf("finish_available = false for live idle activity %#v", before.RuntimeActivity)
	}

	resp := postFinish(server, created.ProjectID, created.ID)
	if resp.Code != http.StatusOK {
		t.Fatalf("finish status = %d body %s", resp.Code, resp.Body.String())
	}
	var body struct {
		Status          string `json:"status"`
		RuntimeActivity struct {
			Liveness string `json:"liveness"`
		} `json:"runtime_activity"`
		LatestContinuation *struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"latest_continuation"`
		RuntimeControls struct {
			FinishAvailable bool `json:"finish_available"`
			ResumeAvailable bool `json:"resume_available"`
		} `json:"runtime_controls"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "completed" {
		t.Fatalf("task status = %q, want completed", body.Status)
	}
	if body.LatestContinuation == nil || body.LatestContinuation.Status != "completed" {
		t.Fatalf("continuation = %#v, want completed", body.LatestContinuation)
	}
	if body.RuntimeActivity.Liveness == "live" {
		t.Fatalf("runtime still live after finish: %#v", body.RuntimeActivity)
	}
	if body.RuntimeControls.FinishAvailable {
		t.Fatal("finish_available should be false after finish")
	}
	if !body.RuntimeControls.ResumeAvailable {
		t.Fatal("completed task must remain resumable")
	}
	if _, ok := server.providerSessions.get(created.ID); ok {
		t.Fatal("provider session still bound after finish")
	}
	if server.harness.IsActive(created.ID) {
		t.Fatal("harness still active after finish")
	}

	events, err := server.tasks.Events(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawOperatorFinish bool
	for _, event := range events {
		if event.Payload["kind"] == "runtime_activity" || event.Payload["phase"] == "runtime_activity" {
			t.Fatalf("runtime_activity audit event leaked: %#v", event)
		}
		if event.Kind == task.EventKindLifecycle && event.Payload["phase"] == "completed" && event.Payload["reason"] == "operator_finish" {
			sawOperatorFinish = true
		}
	}
	if !sawOperatorFinish {
		t.Fatal("expected lifecycle completed reason=operator_finish")
	}
	var completedPhases int
	for _, event := range events {
		if event.Kind == task.EventKindLifecycle && event.Payload["phase"] == "completed" {
			completedPhases++
			if event.Payload["reason"] != "operator_finish" {
				t.Fatalf("unexpected completed lifecycle without operator_finish: %#v", event.Payload)
			}
		}
	}
	if completedPhases != 1 {
		t.Fatalf("completed lifecycle events = %d, want exactly 1 operator_finish", completedPhases)
	}
}

func TestFinishTaskRejectsBusyRuntime(t *testing.T) {
	bound, adapter := newFinishSessionPair("finish-busy")
	session := &forceBusySession{finishBoundSession: bound.(*finishBoundSession)}
	factory := &finishSessionFactory{session: session, adapter: adapter}
	server, created, _ := newFinishTaskFixture(t, factory)
	launchFinishTask(t, server, created)

	// Force live/busy without holding the daemon control lock so Finish can
	// acquire the lock and apply the activity gate.
	session.busy = true
	activity := getTaskActivity(t, server, created.ProjectID, created.ID)
	if activity.RuntimeActivity.Liveness != "live" || activity.RuntimeActivity.TurnActivity != "busy" {
		t.Fatalf("setup want live busy, got %#v", activity.RuntimeActivity)
	}

	resp := postFinish(server, created.ProjectID, created.ID)
	if resp.Code != http.StatusConflict {
		t.Fatalf("finish busy status = %d body %s, want 409", resp.Code, resp.Body.String())
	}
	lower := strings.ToLower(resp.Body.String())
	if !strings.Contains(lower, "idle") && !strings.Contains(lower, "busy") {
		t.Fatalf("finish busy error should mention idle/busy: %s", resp.Body.String())
	}
	found, err := server.tasks.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if found.Status != task.StatusRunning {
		t.Fatalf("busy finish must leave task running, got %q", found.Status)
	}
	if _, ok := server.providerSessions.get(created.ID); !ok {
		t.Fatal("busy finish must not close the provider session")
	}

	session.busy = false
	stopResp := postStop(server, created.ProjectID, created.ID)
	if stopResp.Code != http.StatusOK {
		t.Fatalf("stop status = %d body %s", stopResp.Code, stopResp.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	var stopped task.Task
	for time.Now().Before(deadline) {
		stopped, err = server.tasks.Get(created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stopped.Status == task.StatusStopped {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if stopped.Status != task.StatusStopped {
		t.Fatalf("after stop status = %q, want stopped", stopped.Status)
	}
	detailed, err := server.taskDetail(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !detailed.RuntimeControls.ResumeAvailable {
		t.Fatal("stopped task must be resumable")
	}
}

func TestFinishTaskControlLockConflictsWithConcurrentStop(t *testing.T) {
	session, adapter := newFinishSessionPair("finish-lock")
	factory := &finishSessionFactory{session: session, adapter: adapter}
	server, created, _ := newFinishTaskFixture(t, factory)
	launchFinishTask(t, server, created)

	if !server.acquireTaskControl(created.ID) {
		t.Fatal("expected to acquire control for setup")
	}
	finishResp := postFinish(server, created.ProjectID, created.ID)
	stopResp := postStop(server, created.ProjectID, created.ID)
	server.releaseTaskControl(created.ID)

	if finishResp.Code != http.StatusConflict {
		t.Fatalf("finish under lock status = %d body %s", finishResp.Code, finishResp.Body.String())
	}
	if stopResp.Code != http.StatusConflict {
		t.Fatalf("stop under lock status = %d body %s", stopResp.Code, stopResp.Body.String())
	}
	if !strings.Contains(finishResp.Body.String(), "task control operation already active") {
		t.Fatalf("finish conflict body = %s", finishResp.Body.String())
	}
	found, err := server.tasks.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if found.Status != task.StatusRunning {
		t.Fatalf("status = %q after rejected concurrent controls", found.Status)
	}
}

func TestFinishTaskIdempotentSecondFinishConflicts(t *testing.T) {
	session, adapter := newFinishSessionPair("finish-idem")
	factory := &finishSessionFactory{session: session, adapter: adapter}
	server, created, _ := newFinishTaskFixture(t, factory)
	launchFinishTask(t, server, created)

	first := postFinish(server, created.ProjectID, created.ID)
	if first.Code != http.StatusOK {
		t.Fatalf("first finish status = %d body %s", first.Code, first.Body.String())
	}
	second := postFinish(server, created.ProjectID, created.ID)
	if second.Code != http.StatusConflict {
		t.Fatalf("second finish status = %d body %s, want 409", second.Code, second.Body.String())
	}
	found, err := server.tasks.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if found.Status != task.StatusCompleted {
		t.Fatalf("status after second finish = %q", found.Status)
	}
}

func TestConcurrentResumeSecondConflictsWithoutStoppingFirst(t *testing.T) {
	newSession := func(open int) (runtime.ProviderSession, runtime.Adapter) {
		return newFinishSessionPairWithCaps(fmt.Sprintf("resume-race-%d", open), runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true, ResumeSession: true,
		})
	}
	seedSession, seedAdapter := newSession(0)
	factory := &finishSessionFactory{session: seedSession, adapter: seedAdapter, newSession: newSession}
	server, created, _ := newFinishTaskFixture(t, factory)
	launchFinishTask(t, server, created)

	finishResp := postFinish(server, created.ProjectID, created.ID)
	if finishResp.Code != http.StatusOK {
		t.Fatalf("finish status = %d body %s", finishResp.Code, finishResp.Body.String())
	}
	beforeLatest, err := server.tasks.LatestContinuation(created.ID)
	if err != nil || beforeLatest == nil {
		t.Fatalf("latest continuation before resume: %v %#v", err, beforeLatest)
	}
	beforeNumber := beforeLatest.Number
	opensBefore := factory.openCount()

	const n = 8
	type result struct {
		code int
		body string
	}
	results := make(chan result, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/projects/"+created.ProjectID+"/tasks/"+created.ID+"/resume", bytes.NewReader([]byte(`{}`)))
			req.Header.Set("Content-Type", "application/json")
			resp := httptest.NewRecorder()
			server.ServeHTTP(resp, req)
			results <- result{code: resp.Code, body: resp.Body.String()}
		}()
	}
	wg.Wait()
	close(results)

	var accepted, conflicted int
	for r := range results {
		switch r.code {
		case http.StatusAccepted:
			accepted++
		case http.StatusConflict:
			conflicted++
		default:
			t.Fatalf("unexpected resume status %d body %s", r.code, r.body)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted resumes = %d, want 1 (rest conflict)", accepted)
	}
	if conflicted != n-1 {
		t.Fatalf("conflicted resumes = %d, want %d", conflicted, n-1)
	}
	if factory.openCount() != opensBefore+1 {
		t.Fatalf("opens before=%d after=%d, want exactly one new Runtime", opensBefore, factory.openCount())
	}
	waitForTaskRunning(t, server, created.ID)
	if _, ok := server.providerSessions.get(created.ID); !ok {
		t.Fatal("first resume Runtime ownership lost after concurrent resumes")
	}
	latest, err := server.tasks.LatestContinuation(created.ID)
	if err != nil || latest == nil {
		t.Fatalf("latest continuation: %v %#v", err, latest)
	}
	if latest.Number > beforeNumber+1 {
		t.Fatalf("continuation number jumped from %d to %d after concurrent resumes", beforeNumber, latest.Number)
	}
}
