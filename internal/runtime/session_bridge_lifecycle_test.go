package runtime_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"pentest/internal/runtime"
)

func TestSandboxSessionBridgeDrainsDiagnosticsBeforeControlAck(t *testing.T) {
	for _, withSink := range []bool{false, true} {
		name := "discard"
		if withSink {
			name = "redact"
		}
		t.Run(name, func(t *testing.T) {
			docker := newFakeBridgeDocker()
			defer docker.diagR.Close()
			lines := make(chan string, 2)
			bridge := newStartedBridge(t, docker, func(config *runtime.SandboxBridgeConfig) {
				if withSink {
					config.Diagnostics = func(line string) { lines <- line }
				}
			})
			go func() {
				if !bufio.NewScanner(docker.requestR).Scan() {
					return
				}
				_, _ = io.WriteString(docker.diagW, strings.Repeat("x", 256*1024)+"private-tail\nready\r\n")
				_, _ = io.WriteString(docker.outputW, `{"id":"stop","result":{}}`+"\n")
			}()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if _, err := bridge.Send(ctx, runtime.SandboxBridgeRequest{ID: "stop", Method: "turn/interrupt"}); err != nil {
				t.Fatal(err)
			}
			if withSink {
				select {
				case line := <-lines:
					if line != "ready" {
						t.Fatal("oversized diagnostic was partially exposed")
					}
				case <-ctx.Done():
					t.Fatal("no diagnostics after oversized line")
				}
			}
		})
	}
}

func TestSandboxSessionBridgeWriteDeadlineBreaksStalledAttach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		docker := newFakeBridgeDocker()
		defer docker.outputW.Close()
		defer docker.diagW.Close()
		bridge := newStartedBridge(t, docker)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := bridge.Send(ctx, runtime.SandboxBridgeRequest{ID: "blocked", Method: "turn/steer"})
			result <- err
		}()
		synctest.Wait()
		<-ctx.Done()
		synctest.Wait()
		select {
		case err := <-result:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("write timeout: %v", err)
			}
		default:
			t.Fatal("send blocked past deadline")
		}
		select {
		case <-bridge.Terminated():
		default:
			t.Fatal("partially written stream still live")
		}
	})
}

func TestSandboxSessionBridgeCloseSettlesPendingWithoutProtocolEOF(t *testing.T) {
	docker := newFakeBridgeDocker()
	defer docker.outputW.Close()
	defer docker.diagW.Close()
	bridge := newStartedBridge(t, docker)
	go io.Copy(io.Discard, docker.requestR)
	waiter, err := bridge.BeginSend(runtime.SandboxBridgeRequest{ID: "acked-late", Method: "turn/start"})
	if err != nil {
		t.Fatal(err)
	}
	if err := bridge.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := waiter.Wait(ctx); !errors.Is(err, runtime.ErrSandboxBridgeClosed) {
		t.Fatalf("pending on close: %v", err)
	}
}

type delayedAttachDocker struct {
	*fakeBridgeDocker
	release chan struct{}
}

func (d delayedAttachDocker) Start(ctx context.Context, id string) (runtime.SandboxBridgeIO, error) {
	<-d.release
	return d.fakeBridgeDocker.Start(ctx, id)
}

func TestSandboxSessionBridgeCloseDuringAttachCannotResurrectContainer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		docker := delayedAttachDocker{newFakeBridgeDocker(), make(chan struct{})}
		defer docker.outputW.Close()
		defer docker.diagW.Close()
		bridge, err := runtime.NewSandboxSessionBridge(docker, runtime.SandboxBridgeConfig{TaskID: "task", CreateArgs: []string{"create", "-i", "image"}})
		if err != nil {
			t.Fatal(err)
		}
		started, closed := make(chan error, 1), make(chan error, 1)
		go func() { started <- bridge.Start(t.Context()) }()
		synctest.Wait()
		go func() { closed <- bridge.Close(t.Context()) }()
		synctest.Wait()
		close(docker.release)
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
		if err := <-started; !errors.Is(err, runtime.ErrSandboxBridgeClosed) {
			t.Fatalf("late attach: %v", err)
		}
		if err := bridge.Start(t.Context()); !errors.Is(err, runtime.ErrSandboxBridgeClosed) {
			t.Fatalf("restart after close: %v", err)
		}
		if _, _, stops, removes := docker.counts(); stops != 1 || removes != 1 {
			t.Fatalf("late attach cleanup: %d stops, %d removals", stops, removes)
		}
	})
}

func TestSandboxSessionBridgeCanceledWriterCannotSendLaterOrBreakActiveWriter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		docker := newFakeBridgeDocker()
		defer docker.outputW.Close()
		defer docker.diagW.Close()
		bridge := newStartedBridge(t, docker)
		first := make(chan error, 1)
		go func() {
			_, err := bridge.Send(t.Context(), runtime.SandboxBridgeRequest{ID: "first", Method: "turn/start"})
			first <- err
		}()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		second := make(chan error, 1)
		go func() {
			_, err := bridge.Send(ctx, runtime.SandboxBridgeRequest{ID: "expired", Method: "turn/steer"})
			second <- err
		}()
		if err := <-second; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("waiting writer: %v", err)
		}
		scanner := bufio.NewScanner(docker.requestR)
		if !scanner.Scan() || !strings.Contains(scanner.Text(), `"id":"first"`) {
			t.Fatal("expired writer interrupted an earlier frame")
		}
		_, _ = io.WriteString(docker.outputW, `{"id":"first","result":{}}`+"\n")
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		if err := bridge.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if scanner.Scan() {
			t.Fatal("a canceled control reached the container")
		}
	})
}
