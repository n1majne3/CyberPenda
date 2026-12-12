package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/store"
)

func TestCreateSessionDerivesTitleAndOwnsInitialConversation(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = db.Close() }()

	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	input := "\n  Review the exposed admin route  \nwith a second line"
	created, err := service.Create(CreateRequest{Input: input})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	if !strings.HasPrefix(created.ID, "session-") {
		t.Fatalf("session id = %q, want an explicit Session identity", created.ID)
	}
	if created.Title != "Review the exposed admin route" {
		t.Fatalf("session title = %q", created.Title)
	}
	if created.Lifecycle != LifecycleOpen {
		t.Fatalf("session lifecycle = %q, want %q", created.Lifecycle, LifecycleOpen)
	}
	wantWorkdir := filepath.Join(dataRoot, "sessions", created.ID)
	if created.Workdir != wantWorkdir {
		t.Fatalf("session workdir = %q, want %q", created.Workdir, wantWorkdir)
	}
	info, err := os.Stat(wantWorkdir)
	if err != nil {
		t.Fatalf("stat session workdir: %v", err)
	}
	if !info.IsDir() {
		t.Fatal("session workdir is not a directory")
	}

	events, err := service.Events(created.ID)
	if err != nil {
		t.Fatalf("list session events: %v", err)
	}
	if len(events) != 1 || events[0].Seq != 1 || events[0].Kind != EventKindConversation {
		t.Fatalf("initial session events = %#v", events)
	}
	var payload struct {
		Role string `json:"role"`
		Text string `json:"text"`
	}
	encoded, err := json.Marshal(events[0].Payload)
	if err != nil {
		t.Fatalf("encode initial event: %v", err)
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("decode initial event: %v", err)
	}
	if payload.Role != "user" || payload.Text != input {
		t.Fatalf("initial conversation payload = %#v", payload)
	}
}

func TestCreateSessionAtomicallyPersistsInitialRuntimeSnapshotAndContinuation(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	snapshot := map[string]any{
		"snapshot_version":       1,
		"runtime_plugin_id":      "codex",
		"runner":                 "sandbox",
		"runtime_turn_selection": map[string]any{"model_provider_id": "mimo", "model": "mimo-v2.5-pro"},
	}
	created, err := service.Create(CreateRequest{
		Input: "Inspect the standalone target",
		InitialRuntime: &CreateContinuationRequest{
			RuntimeProvider: "codex", Runner: RunnerSandbox, RuntimeConfig: snapshot,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.LatestContinuation == nil || created.LatestContinuation.RuntimeConfigID == "" {
		t.Fatalf("created Session = %#v, want initial Continuation pinned to Snapshot", created)
	}
	versions, err := service.RuntimeConfigVersions(created.ID)
	if err != nil || len(versions) != 1 || versions[0].Config["snapshot_version"] != float64(1) {
		t.Fatalf("Runtime Configuration versions = %#v, err=%v", versions, err)
	}
	events, err := service.Conversation(created.ID)
	if err != nil || len(events) != 1 || events[0].Payload["continuation_id"] != created.LatestContinuation.ID {
		t.Fatalf("initial input = %#v, err=%v", events, err)
	}
}

func TestCreateSessionPersistsWorkingGraphBlackboardMode(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = db.Close() }()

	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	created, err := service.Create(CreateRequest{
		Input:          "Inspect the standalone target",
		BlackboardMode: BlackboardModeWorkingGraph,
	})
	if err != nil {
		t.Fatalf("create working-graph Session: %v", err)
	}
	if created.RunControls.BlackboardMode != BlackboardModeWorkingGraph {
		t.Fatalf("created run controls = %#v", created.RunControls)
	}

	reloaded, err := service.Get(created.ID)
	if err != nil {
		t.Fatalf("reload working-graph Session: %v", err)
	}
	if reloaded.RunControls.BlackboardMode != BlackboardModeWorkingGraph {
		t.Fatalf("reloaded run controls = %#v", reloaded.RunControls)
	}
}

func TestCreateSessionPersistsDisabledBlackboardMode(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = db.Close() }()

	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	created, err := service.Create(CreateRequest{
		Input:          "Inspect without Blackboard",
		BlackboardMode: BlackboardModeDisabled,
	})
	if err != nil {
		t.Fatalf("create disabled Session: %v", err)
	}
	if created.RunControls.BlackboardMode != BlackboardModeDisabled {
		t.Fatalf("created disabled Session = %#v", created)
	}

	reloaded, err := service.Get(created.ID)
	if err != nil {
		t.Fatalf("reload disabled Session: %v", err)
	}
	if reloaded.RunControls.BlackboardMode != BlackboardModeDisabled {
		t.Fatalf("reloaded disabled Session = %#v", reloaded)
	}
}

func TestSessionBlackboardModeDefaultsToDisabledAndRejectsUnknownValues(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	stamp := "2026-08-29T00:00:00Z"
	if _, err := db.Exec(`INSERT INTO sessions
		(id,title,lifecycle,workdir,created_at,updated_at,last_activity_at)
		VALUES ('legacy-session','Legacy Session','open','/tmp/legacy-session',?,?,?)`, stamp, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	reloaded, err := service.Get("legacy-session")
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.RunControls.BlackboardMode != BlackboardModeDisabled {
		t.Fatalf("normalized legacy Session = %#v", reloaded)
	}

	_, err = service.Create(CreateRequest{Input: "invalid mode", BlackboardMode: "assisted"})
	if !errors.Is(err, ErrInvalidBlackboardMode) {
		t.Fatalf("invalid Blackboard Mode error = %v", err)
	}
}

func TestListSessionsAppliesAnOptionalActivityLimit(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = db.Close() }()
	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	for _, input := range []string{"one", "two", "three"} {
		if _, err := service.Create(CreateRequest{Input: input}); err != nil {
			t.Fatalf("create %s: %v", input, err)
		}
	}

	limited, err := service.ListLimited(LifecycleOpen, 2)
	if err != nil {
		t.Fatalf("list limited Sessions: %v", err)
	}
	if len(limited) != 2 {
		t.Fatalf("limited Sessions = %d, want 2", len(limited))
	}
	if _, err := service.ListLimited(LifecycleOpen, -1); !errors.Is(err, ErrInvalidLimit) {
		t.Fatalf("negative limit error = %v, want ErrInvalidLimit", err)
	}
}
