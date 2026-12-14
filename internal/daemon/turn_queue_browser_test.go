package daemon

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"pentest/internal/owner"
)

func TestRuntimeTurnQueueBrowser(t *testing.T) {
	if os.Getenv("CYBERPENDA_QUEUE_BROWSER") != "1" {
		t.Skip("requires a built web client and Playwright Chromium")
	}
	forEachTurnQueue(t, func(t *testing.T, f turnQueueFixture) {
		runQueueBrowser(t, f, f.kind == owner.KindTask)
		calls := f.provider.LastRequests()
		if len(calls) != 2 || calls[1].Message != "second" {
			t.Fatalf("unexpected delivery after reload, promotion and stop: %#v", calls)
		}
	})
}

func TestSandboxRuntimeTurnQueueBrowserLive(t *testing.T) {
	if os.Getenv("CYBERPENDA_QUEUE_BROWSER") != "1" || os.Getenv("CYBERPENDA_QUEUE_SANDBOX") != "1" {
		t.Skip("requires a built web client, Playwright Chromium and a local CyberPenda sandbox image")
	}
	for _, kind := range []owner.Kind{owner.KindTask, owner.KindSession} {
		t.Run(string(kind), func(t *testing.T) {
			p := newSandboxQueueProbe(t, kind)
			p.waitRequest(t, "")
			cid, _, _ := p.identity(t)
			runQueueBrowser(t, p.turnQueueFixture, true)
			assertSandboxRemoved(t, p.cli, cid)
		})
	}
}

func runQueueBrowser(t *testing.T, f turnQueueFixture, steer bool) {
	t.Helper()
	web := filepath.Join("..", "..", "web")
	dist := filepath.Join(web, "dist")
	assets := http.FileServer(http.Dir(dist))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/"):
			f.server.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/assets/"):
			assets.ServeHTTP(w, r)
		default:
			http.ServeFile(w, r, filepath.Join(dist, "index.html"))
		}
	}))
	defer server.Close()
	url := server.URL + strings.TrimPrefix(f.base, "/api")
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join(web, "e2e", "runtime-queue.mjs"), url, string(f.kind), strconv.FormatBool(steer))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v\n%s", err, output)
	}
}
