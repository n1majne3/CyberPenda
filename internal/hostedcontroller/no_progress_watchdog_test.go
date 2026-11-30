package hostedcontroller_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pentest/internal/hostedcontroller"
)

func newWatchdogHTTPApp(handler http.Handler, noProgressAfter time.Duration, diagnostics io.Writer) *hostedcontroller.HTTPApp {
	return hostedcontroller.NewHTTPApp(hostedcontroller.HTTPAppConfig{
		BaseURL: "http://hosted.test", Client: transcriptHTTPClient(handler), PollPeriod: time.Millisecond,
		IdleRecoveryAfter: time.Hour, NoProgressAfter: noProgressAfter, Diagnostics: diagnostics,
	})
}

func busyTaskHandler() map[string]any {
	return map[string]any{
		"status":           "running",
		"runtime_activity": map[string]any{"liveness": "live", "turn_activity": "busy"},
	}
}

func waitForCount(t *testing.T, counter *atomic.Int32, want int32, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) && counter.Load() < want {
		time.Sleep(time.Millisecond)
	}
}

func decodeSteerBody(t *testing.T, request *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
		t.Fatalf("decode steer body: %v", err)
	}
	return body
}

// A live busy Runtime whose Transcript stops moving forward is interrupted
// and replaced, because a queued or in-turn steer may never reach it.
func TestHTTPAppWaitInterruptSteersLiveBusyRuntimeWithoutProgress(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var steerCalls atomic.Int32
	var sawForceReplace atomic.Bool
	var sawHostedAttribution atomic.Bool
	var sawWatchdogRequestID atomic.Bool
	var directive strings.Builder
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/steer":
			steerCalls.Add(1)
			body := decodeSteerBody(t, request)
			sawForceReplace.Store(body["force_replace"] == true)
			sawHostedAttribution.Store(body["submitted_by"] == "hosted-controller")
			sawWatchdogRequestID.Store(strings.HasPrefix(fmt.Sprint(body["request_id"]), "hosted-watchdog-"))
			directive.WriteString(fmt.Sprint(body["message"]))
			response.WriteHeader(http.StatusAccepted)
		case base:
			writeStreamJSON(t, response, busyTaskHandler())
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newWatchdogHTTPApp(handler, time.Millisecond, nil).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	waitForCount(t, &steerCalls, 1, 500*time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if steerCalls.Load() == 0 {
		t.Fatal("live busy Runtime without progress was never steered")
	}
	if !sawForceReplace.Load() {
		t.Fatal("no-progress recovery did not request interrupt-then-replace")
	}
	if !sawHostedAttribution.Load() {
		t.Fatal("no-progress recovery lost the hosted-controller attribution")
	}
	if !sawWatchdogRequestID.Load() {
		t.Fatal("no-progress recovery carried no idempotent request_id")
	}
	text := directive.String()
	for _, want := range []string{"pentest-tsecbench-client state", "continue scoring", "Do not end the turn"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no-progress directive misses %q: %q", want, text)
		}
	}
}

// Ordinary forward Transcript progress before the threshold keeps the
// watchdog quiet even though the Turn stays busy.
func TestHTTPAppWaitForwardProgressPreventsNoProgressSteer(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	started := time.Now()
	var steerCalls atomic.Int32
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			afterRaw := request.URL.Query().Get("after")
			if afterRaw == "" {
				writeStreamPage(t, response, 0, false)
				return
			}
			after, err := strconv.Atoi(afterRaw)
			if err != nil {
				t.Fatalf("delta cursor %q: %v", afterRaw, err)
			}
			// Emit one fresh tool result every couple of milliseconds, far
			// inside the stall threshold, so the stall timer never reaches it.
			target := int(time.Since(started).Milliseconds() / 2)
			if after < target {
				writeStreamPage(t, response, after+1, false,
					streamEntry(fmt.Sprintf("progress-%d", after+1), after+1, "tool_result", "tool", "heartbeat", started.UTC().Format(time.RFC3339)))
				return
			}
			writeStreamPage(t, response, after, false)
		case base + "/steer":
			steerCalls.Add(1)
			response.WriteHeader(http.StatusAccepted)
		case base:
			writeStreamJSON(t, response, busyTaskHandler())
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newWatchdogHTTPApp(handler, 100*time.Millisecond, nil).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	time.Sleep(150 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if steerCalls.Load() != 0 {
		t.Fatalf("steer calls = %d, want 0 while forward progress continues", steerCalls.Load())
	}
}

// Transcript rows caused by Harness Steering — directive echoes, native-steer
// ladder rows, lifecycle process markers, and error rows — are control noise,
// not recovered progress, so the watchdog still fires.
func TestHTTPAppWaitControlNoiseDoesNotCountAsProgress(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var steerCalls atomic.Int32
	var noiseEmitted atomic.Bool
	createdAt := time.Now().UTC().Format(time.RFC3339)
	controlRows := []map[string]any{
		{"id": "ctrl-1-steering", "seq": 1, "continuation": 1, "kind": "message", "role": "user",
			"text":       "Hosted Runtime stayed busy but made no forward progress, so its turn was interrupted and replaced.",
			"details":    map[string]any{"submitted_by": "hosted-controller", "phase": "steering_requested"},
			"created_at": createdAt},
		{"id": "ctrl-2-native-steer", "seq": 2, "continuation": 1, "kind": "continuation", "role": "system",
			"text":       "Native steer applied",
			"status":     "applied",
			"details":    map[string]any{"request_id": "hosted-watchdog-1", "mode": "interrupt_then_replace"},
			"created_at": createdAt},
		{"id": "ctrl-3-process", "seq": 3, "continuation": 1, "kind": "runtime_output", "role": "runtime",
			"text": "Runtime process started", "status": "collapsed", "created_at": createdAt},
		{"id": "ctrl-4-error", "seq": 4, "continuation": 1, "kind": "error", "role": "runtime",
			"text": "Provider turn failed", "status": "failed", "created_at": createdAt},
	}
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			afterRaw := request.URL.Query().Get("after")
			if afterRaw == "" {
				writeStreamPage(t, response, 0, false)
				return
			}
			if noiseEmitted.CompareAndSwap(false, true) {
				writeStreamPage(t, response, 4, false, controlRows...)
				return
			}
			writeStreamPage(t, response, 4, false)
		case base + "/steer":
			steerCalls.Add(1)
			response.WriteHeader(http.StatusAccepted)
		case base:
			writeStreamJSON(t, response, busyTaskHandler())
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newWatchdogHTTPApp(handler, time.Millisecond, nil).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	waitForCount(t, &steerCalls, 1, 500*time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if steerCalls.Load() == 0 {
		t.Fatal("steering control noise masqueraded as progress; watchdog never fired")
	}
}

// A Turn that was idle past the threshold earns a fresh full busy window when
// it becomes busy: the stall clock alone must not interrupt it early.
func TestHTTPAppWaitNewBusyWindowGetsFullThreshold(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	started := time.Now()
	const threshold = 80 * time.Millisecond
	const idleUntil = 150 * time.Millisecond
	var steerCalls atomic.Int32
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/steer":
			steerCalls.Add(1)
			response.WriteHeader(http.StatusAccepted)
		case base:
			turnActivity := "busy"
			if time.Since(started) < idleUntil {
				turnActivity = "idle"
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
		done <- newWatchdogHTTPApp(handler, threshold, nil).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	// Half a threshold into the new busy window the watchdog must still hold,
	// even though the transcript has been silent since Wait started.
	if delay := time.Until(started.Add(idleUntil + threshold/2)); delay > 0 {
		time.Sleep(delay)
	}
	if steerCalls.Load() != 0 {
		t.Fatal("watchdog interrupted a fresh busy window before its own threshold elapsed")
	}
	waitForCount(t, &steerCalls, 1, 500*time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if steerCalls.Load() == 0 {
		t.Fatal("watchdog never fired after a full silent busy window")
	}
}

// A stall episode gets at most two recovery attempts, then the watchdog waits
// for platform termination instead of interrupting forever.
func TestHTTPAppWaitBoundsNoProgressAttempts(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var steerCalls atomic.Int32
	var diagnostics strings.Builder
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/steer":
			steerCalls.Add(1)
			response.WriteHeader(http.StatusAccepted)
		case base:
			writeStreamJSON(t, response, busyTaskHandler())
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newWatchdogHTTPApp(handler, time.Millisecond, &diagnostics).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	waitForCount(t, &steerCalls, 2, 500*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if steerCalls.Load() != 2 {
		t.Fatalf("steer calls = %d, want bounded 2", steerCalls.Load())
	}
	if !strings.Contains(diagnostics.String(), "budget exhausted") {
		t.Fatalf("missing exhausted log: %q", diagnostics.String())
	}
}

// Genuine forward progress after one interrupt resets the per-episode budget,
// so a later stall earns its own two attempts. Total calls settle at 3.
func TestHTTPAppWaitNoProgressBudgetResetsAfterProgress(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var steerCalls atomic.Int32
	var progressEmitted atomic.Bool
	createdAt := time.Now().UTC().Format(time.RFC3339)
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			afterRaw := request.URL.Query().Get("after")
			if afterRaw == "" {
				writeStreamPage(t, response, 0, false)
				return
			}
			after, err := strconv.Atoi(afterRaw)
			if err != nil {
				t.Fatalf("delta cursor %q: %v", afterRaw, err)
			}
			if steerCalls.Load() >= 1 && !progressEmitted.Load() {
				progressEmitted.Store(true)
				writeStreamPage(t, response, after+1, false,
					streamEntry("progress-1", after+1, "tool_result", "tool", "heartbeat", createdAt))
				return
			}
			writeStreamPage(t, response, after, false)
		case base + "/steer":
			steerCalls.Add(1)
			response.WriteHeader(http.StatusAccepted)
		case base:
			writeStreamJSON(t, response, busyTaskHandler())
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newWatchdogHTTPApp(handler, time.Millisecond, nil).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	waitForCount(t, &steerCalls, 3, 500*time.Millisecond)
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if steerCalls.Load() != 3 {
		t.Fatalf("steer calls = %d, want 1 in the first episode plus a reset budget of 2", steerCalls.Load())
	}
	if !progressEmitted.Load() {
		t.Fatal("test never delivered forward progress")
	}
}

// When the daemon rejects interrupt-then-replace, the watchdog falls back to
// one steer with a daemon-chosen mode and records the rejection.
func TestHTTPAppWaitNoProgressInterruptConflictFallsBack(t *testing.T) {
	const base = "/api/projects/project-1/tasks/task-1"
	var interruptCalls atomic.Int32
	var fallbackCalls atomic.Int32
	var diagnostics strings.Builder
	handler := http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case base + "/transcript":
			writeStreamPage(t, response, 0, false)
		case base + "/steer":
			body := decodeSteerBody(t, request)
			if body["force_replace"] == true {
				interruptCalls.Add(1)
				http.Error(response, "provider session does not support interrupt_then_replace", http.StatusConflict)
				return
			}
			fallbackCalls.Add(1)
			writeStreamJSON(t, response, map[string]any{"request_id": body["request_id"], "mode": "send_turn", "outcome": "accepted"})
		case base:
			writeStreamJSON(t, response, busyTaskHandler())
		default:
			http.NotFound(response, request)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- newWatchdogHTTPApp(handler, time.Millisecond, &diagnostics).Wait(ctx, hostedcontroller.HostedEvaluationReference{ProjectID: "project-1", TaskID: "task-1"}, io.Discard, nil)
	}()
	waitForCount(t, &fallbackCalls, 1, 500*time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Wait after platform end = %v", err)
	}
	if interruptCalls.Load() == 0 || fallbackCalls.Load() == 0 {
		t.Fatalf("interrupt calls = %d, fallback calls = %d; want the rejected interrupt followed by a fallback steer", interruptCalls.Load(), fallbackCalls.Load())
	}
	if !strings.Contains(diagnostics.String(), "interrupt-then-replace steer rejected") {
		t.Fatalf("missing rejection log: %q", diagnostics.String())
	}
	if !strings.Contains(diagnostics.String(), "accepted (mode send_turn)") {
		t.Fatalf("missing accepted log with daemon-chosen mode: %q", diagnostics.String())
	}
}
