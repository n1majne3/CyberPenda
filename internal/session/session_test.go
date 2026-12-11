package session

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"pentest/internal/store"
)

type recordingSessionTerminalMarker struct{ ids []string }

func (marker *recordingSessionTerminalMarker) MarkContinuationTerminal(_ context.Context, id string) error {
	marker.ids = append(marker.ids, id)
	return nil
}
func inMemoryAttachment(name, contents string) Attachment {
	return Attachment{
		Name: name,
		Size: int64(len(contents)),
		Open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader([]byte(contents))), nil
		},
	}
}

func assertFileContents(t *testing.T, name, want string) {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

func TestSessionLifecyclePreservesIdentityAndDeletesOnlyAfterArchive(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = db.Close() }()
	service := NewService(db, filepath.Join(dataRoot, "sessions"))

	created, err := service.Create(CreateRequest{Input: "Keep this conversation"})
	if err != nil {
		t.Fatalf("create Session: %v", err)
	}
	if err := service.Delete(created.ID); !errors.Is(err, ErrOpenSession) {
		t.Fatalf("delete open Session error = %v, want %v", err, ErrOpenSession)
	}

	rename, err := service.Rename(created.ID, "Renamed conversation")
	if err != nil {
		t.Fatalf("rename Session: %v", err)
	}
	if rename.ID != created.ID || rename.Title != "Renamed conversation" {
		t.Fatalf("renamed Session = %#v", rename)
	}
	archived, err := service.Archive(created.ID)
	if err != nil {
		t.Fatalf("archive Session: %v", err)
	}
	if archived.ID != created.ID || archived.Lifecycle != LifecycleArchived {
		t.Fatalf("archived Session = %#v", archived)
	}
	if _, err := service.Archive(created.ID); !errors.Is(err, ErrAlreadyArchived) {
		t.Fatalf("archive archived Session error = %v, want %v", err, ErrAlreadyArchived)
	}
	restored, err := service.Restore(created.ID)
	if err != nil {
		t.Fatalf("restore Session: %v", err)
	}
	if restored.ID != created.ID || restored.Title != "Renamed conversation" || restored.Lifecycle != LifecycleOpen {
		t.Fatalf("restored Session = %#v", restored)
	}
	events, err := service.Events(created.ID)
	if err != nil {
		t.Fatalf("read retained Session Events: %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("retained Session Events = %d, want conversation + rename + archive + restore", len(events))
	}
	if _, err := service.Archive(created.ID); err != nil {
		t.Fatalf("archive before permanent delete: %v", err)
	}
	if err := service.Delete(created.ID); err != nil {
		t.Fatalf("delete archived Session: %v", err)
	}
	if _, err := service.Get(created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted Session error = %v, want %v", err, ErrNotFound)
	}
	if _, err := os.Stat(created.Workdir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted Session Workdir stat error = %v, want not-exist", err)
	}
}

func TestCommittedSessionDeletionLeavesRetryableWorkdirCleanup(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	created, err := service.Create(CreateRequest{Input: "delete me"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Archive(created.ID); err != nil {
		t.Fatal(err)
	}
	cleanupFailure := errors.New("filesystem busy")
	service.removeAll = func(string) error { return cleanupFailure }
	if err := service.Delete(created.ID); err != nil {
		t.Fatalf("committed logical deletion reported failure: %v", err)
	}
	if _, err := service.Get(created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted Session still exists: %v", err)
	}
	quarantine := filepath.Join(dataRoot, "sessions", ".deleting-"+created.ID)
	if _, err := os.Stat(quarantine); err != nil {
		t.Fatalf("retry marker missing: %v", err)
	}
	service.removeAll = os.RemoveAll
	if err := service.CleanupDeletedWorkdirs(); err != nil {
		t.Fatalf("retry cleanup: %v", err)
	}
	if _, err := os.Stat(quarantine); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retry marker remains: %v", err)
	}
}

func TestCleanupRestoresAQuarantinedWorkdirWhenDeletionDidNotCommit(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	created, err := service.Create(CreateRequest{Input: "survive restart"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Archive(created.ID); err != nil {
		t.Fatal(err)
	}
	quarantine := filepath.Join(dataRoot, "sessions", ".deleting-"+created.ID)
	if err := os.Rename(created.Workdir, quarantine); err != nil {
		t.Fatal(err)
	}
	if err := service.CleanupDeletedWorkdirs(); err != nil {
		t.Fatalf("startup recovery: %v", err)
	}
	if _, err := service.Get(created.ID); err != nil {
		t.Fatalf("archived Session lost: %v", err)
	}
	if _, err := os.Stat(created.Workdir); err != nil {
		t.Fatalf("archived Workdir was not restored: %v", err)
	}
}

func TestTerminalSessionContinuationClosesItsCapability(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	marker := &recordingSessionTerminalMarker{}
	service.SetContinuationTerminalMarker(marker)
	created, err := service.Create(CreateRequest{Input: "finish"})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := service.CreateContinuation(created.ID, "profile-1", "fake", RunnerSandbox, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateContinuationStatus(continuation.ID, RuntimeStatusCompleted); err != nil {
		t.Fatal(err)
	}
	if len(marker.ids) != 1 || marker.ids[0] != continuation.ID {
		t.Fatalf("terminal capability notifications = %#v", marker.ids)
	}
}

func TestSessionContinuationsRetainRuntimeSelectionAndConversation(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = db.Close() }()
	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	created, err := service.Create(CreateRequest{Input: "Inspect the attached application"})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	config, err := service.RecordRuntimeConfig(created.ID, "profile-codex", map[string]any{
		"provider": "codex", "model": "gpt-5", "reasoning_effort": "high",
	})
	if err != nil {
		t.Fatalf("record runtime config: %v", err)
	}
	continuation, err := service.CreateContinuation(created.ID, config.RuntimeProfileID, "codex", RunnerSandbox, config.Config)
	if err != nil {
		t.Fatalf("create continuation: %v", err)
	}
	if continuation.Number != 1 || continuation.Status != RuntimeStatusPending {
		t.Fatalf("continuation = %#v", continuation)
	}
	if _, err := service.UpdateContinuationStatus(continuation.ID, RuntimeStatusRunning); err != nil {
		t.Fatalf("mark continuation running: %v", err)
	}
	if _, err := service.AppendEvent(created.ID, EventKindConversation, EventPayload{"role": "assistant", "text": "I will inspect the application now.", "continuation_id": continuation.ID}); err != nil {
		t.Fatalf("append runtime conversation: %v", err)
	}
	if _, err := service.AppendEvent(created.ID, EventKindRuntimeOutput, EventPayload{"stream": "stdout", "text": "bounded output"}); err != nil {
		t.Fatalf("append runtime timeline event: %v", err)
	}
	if _, err := service.UpdateContinuationStatus(continuation.ID, RuntimeStatusCompleted); err != nil {
		t.Fatalf("complete continuation: %v", err)
	}

	conversation, err := service.Conversation(created.ID)
	if err != nil {
		t.Fatalf("load conversation: %v", err)
	}
	if len(conversation) != 2 || conversation[0].Kind != EventKindConversation || conversation[1].Payload["role"] != "assistant" {
		t.Fatalf("conversation = %#v", conversation)
	}
	versions, err := service.RuntimeConfigVersions(created.ID)
	if err != nil {
		t.Fatalf("load runtime config history: %v", err)
	}
	if len(versions) != 1 || versions[0].Config["reasoning_effort"] != "high" {
		t.Fatalf("runtime config versions = %#v", versions)
	}
}

func TestPublishStagedAttachmentDoesNotReplaceExistingFile(t *testing.T) {
	workdir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workdir, "notes.txt"), []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	temporary, err := os.CreateTemp(workdir, ".staged-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := temporary.WriteString("new"); err != nil {
		t.Fatal(err)
	}
	if err := temporary.Close(); err != nil {
		t.Fatal(err)
	}

	name, err := publishStagedAttachment(workdir, "notes.txt", temporary.Name(), map[string]struct{}{
		attachmentNameCollisionKey("notes.txt"): {},
	})
	if err != nil {
		t.Fatal(err)
	}
	if name != "notes-1.txt" {
		t.Fatalf("published name = %q, want notes-1.txt", name)
	}
	existing, err := os.ReadFile(filepath.Join(workdir, "notes.txt"))
	if err != nil || string(existing) != "existing" {
		t.Fatalf("existing attachment = %q, err=%v", existing, err)
	}
	published, err := os.ReadFile(filepath.Join(workdir, name))
	if err != nil || string(published) != "new" {
		t.Fatalf("published attachment = %q, err=%v", published, err)
	}
	if _, err := os.Stat(temporary.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged file remained after publish: %v", err)
	}
}

func TestSessionHistoryEventWindowReadsOnlyTheRequestedProjectionWindow(t *testing.T) {
	dataRoot := t.TempDir()
	db, err := store.Open(filepath.Join(dataRoot, "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	service := NewService(db, filepath.Join(dataRoot, "sessions"))
	created, err := service.Create(CreateRequest{Input: "history"})
	if err != nil {
		t.Fatal(err)
	}
	for index := 1; index <= 5; index++ {
		if _, err := service.AppendEvent(created.ID, EventKindLifecycle, EventPayload{"phase": index}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.AppendEvent(created.ID, EventKindConversation, EventPayload{"role": "assistant", "text": "irrelevant"}); err != nil {
		t.Fatal(err)
	}

	window, err := service.HistoryEventWindow(created.ID, EventWindowQuery{
		Projection: EventProjectionTimeline,
		Limit:      3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(window.Events) != 3 || window.Events[0].Seq != 4 || window.Events[2].Seq != 6 {
		t.Fatalf("initial Session Timeline Event window = %#v, want seqs 4..6", window.Events)
	}
	if window.Cursor != 6 || !window.HasOlder {
		t.Fatalf("initial Session Timeline Event window cursor=%d has_older=%t, want 6/true", window.Cursor, window.HasOlder)
	}
}

func TestSessionOwnerContractRemainsProjectFree(t *testing.T) {
	contract := (Session{ID: "session-1", Workdir: "/tmp/session-1"}).OwnerContract()
	if err := contract.Validate(); err != nil {
		t.Fatalf("validate Session owner contract: %v", err)
	}
	if contract.ProjectID != "" || contract.TaskID != "" || !contract.IsSession() || contract.Capabilities.ProjectScope || contract.Capabilities.ProjectArtifacts {
		t.Fatalf("Session owner contract leaked Project capabilities: %#v", contract)
	}
}

func TestNewSessionCanonicalizesEnabledInputWithoutRewritingHistoricalMode(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := NewService(db, filepath.Join(root, "sessions"))
	created, err := service.Create(CreateRequest{Input: "Inspect", BlackboardMode: BlackboardModeInteractive})
	if err != nil || created.RunControls.BlackboardMode != BlackboardModeWorkingGraph {
		t.Fatalf("new mode = %s, err=%v", created.RunControls.BlackboardMode, err)
	}
	if _, err := db.Exec(`UPDATE sessions SET blackboard_mode='interactive' WHERE id=?`, created.ID); err != nil {
		t.Fatal(err)
	}
	historical, err := service.Get(created.ID)
	if err != nil || historical.RunControls.BlackboardMode != BlackboardModeInteractive {
		t.Fatalf("historical mode = %s, err=%v", historical.RunControls.BlackboardMode, err)
	}
}
