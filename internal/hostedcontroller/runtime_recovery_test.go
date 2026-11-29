package hostedcontroller_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pentest/internal/hostedcontroller"
)

func TestHTTPAppWaitResumesTerminalRuntimeOnce(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var taskPolls atomic.Int32
	var resumeCalls atomic.Int32
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/resume":
			resumeCalls.Add(1)
			response.WriteHeader(http.StatusAccepted)
		case base:
			poll := taskPolls.Add(1)
			if poll == 1 || resumeCalls.Load() > 0 {
				writeStreamJSON(t, response, map[string]any{"status": "running"})
			} else {
				writeStreamJSON(t, response, map[string]any{"status": "failed"})
			}
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newTranscriptHTTPApp(handler).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) && resumeCalls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if resumeCalls.Load() != 1 {
		t.Fatalf("resume calls = %d, want 1", resumeCalls.Load())
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
}

func TestHTTPAppWaitBoundsRuntimeRecoveryAttempts(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var taskPolls atomic.Int32
	var resumeCalls atomic.Int32
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/resume":
			resumeCalls.Add(1)
			http.Error(response, "resume backend failed", http.StatusInternalServerError)
		case base:
			if taskPolls.Add(1) == 1 {
				writeStreamJSON(t, response, map[string]any{"status": "running"})
			} else {
				writeStreamJSON(t, response, map[string]any{"status": "failed"})
			}
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newTranscriptHTTPApp(handler).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	time.Sleep(60 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if resumeCalls.Load() != 2 {
		t.Fatalf("resume calls = %d, want bounded 2", resumeCalls.Load())
	}
}

func TestHTTPAppWaitSteersLiveIdleRuntime(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var taskPolls atomic.Int32
	var steerCalls atomic.Int32
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/steer":
			steerCalls.Add(1)
			response.WriteHeader(http.StatusAccepted)
		case base:
			taskPolls.Add(1)
			turnActivity := "idle"
			if steerCalls.Load() > 0 {
				turnActivity = "busy"
			}
			writeStreamJSON(t, response, map[string]any{
				"status":           "running",
				"runtime_activity": map[string]any{"liveness": "live", "turn_activity": turnActivity},
			})
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newTranscriptHTTPApp(handler).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) && steerCalls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if steerCalls.Load() != 1 {
		t.Fatalf("steer calls = %d, want 1", steerCalls.Load())
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
}

func TestHTTPAppWaitDoesNotResumeCompletedRuntime(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var taskPolls atomic.Int32
	var resumeCalls atomic.Int32
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/resume":
			resumeCalls.Add(1)
			response.WriteHeader(http.StatusAccepted)
		case base:
			if taskPolls.Add(1) == 1 {
				writeStreamJSON(t, response, map[string]any{"status": "running"})
			} else {
				writeStreamJSON(t, response, map[string]any{"status": "completed"})
			}
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newTranscriptHTTPApp(handler).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if resumeCalls.Load() != 0 {
		t.Fatalf("resume calls = %d, want 0", resumeCalls.Load())
	}
}

func TestHTTPAppWaitConflictDoesNotConsumeRecoveryBudget(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var taskPolls atomic.Int32
	var resumeCalls atomic.Int32
	var diagnostics strings.Builder
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/resume":
			call := resumeCalls.Add(1)
			if call <= 3 {
				http.Error(response, "task is already running", http.StatusConflict)
				return
			}
			response.WriteHeader(http.StatusAccepted)
		case base:
			poll := taskPolls.Add(1)
			if poll == 1 || resumeCalls.Load() >= 4 {
				writeStreamJSON(t, response, map[string]any{"status": "running"})
			} else {
				writeStreamJSON(t, response, map[string]any{"status": "failed"})
			}
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newTranscriptHTTPAppWithDiagnostics(handler, &diagnostics).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) && resumeCalls.Load() < 4 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if resumeCalls.Load() != 4 {
		t.Fatalf("resume calls = %d, want 3 conflicts plus 1 accepted", resumeCalls.Load())
	}
}
