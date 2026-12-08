package orchestration

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"pentest/internal/asset"
	"pentest/internal/project"
	"pentest/internal/store"
)

func newTestService(t *testing.T) (*Service, *asset.Service, project.Project, *store.DB) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	assets := asset.NewService(db, projects)
	created, err := projects.Create("Orchestration Project", "", project.Scope{Domains: []string{"example.com"}}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(db, projects, assets), assets, created, db
}
func testActor() Actor { return Actor{Kind: "operator", ActorID: "test-operator"} }
func insertRuntimeTask(t *testing.T, db *store.DB, projectID, id string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := db.Exec(`INSERT INTO tasks (id,project_id,goal,status,runner,runtime_profile_id,run_controls_json,scope_snapshot_json,created_at,updated_at,task_type) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, id, projectID, "target", "pending", "sandbox", "profile", "{}", "{}", now, now, "pentest")
	if err != nil {
		t.Fatal(err)
	}
}
func insertSession(t *testing.T, db *store.DB, id string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := db.Exec(`INSERT INTO sessions (id,title,lifecycle,workdir,created_at,updated_at,last_activity_at) VALUES(?,?,?,?,?,?,?)`, id, "session", "open", "/tmp/"+id, now, now, now)
	if err != nil {
		t.Fatal(err)
	}
}
func addAsset(t *testing.T, assets *asset.Service, projectID, value string) asset.View {
	t.Helper()
	result, err := assets.Upsert(context.Background(), projectID, []asset.Input{{Type: asset.TypeRootDomain, Value: value}}, asset.Origin{Kind: asset.OriginOperator, ActorID: "test-operator"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Assets) != 1 {
		t.Fatalf("assets: %#v", result)
	}
	return result.Assets[0]
}

func TestAssetGateCreatesAttentionAndDecisionResolvesIt(t *testing.T) {
	ctx := context.Background()
	service, assets, created, db := newTestService(t)
	item := addAsset(t, assets, created.ID, "example.com")
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	if _, err := service.CreateGate(ctx, created.ID, GateInput{AssetID: item.ID}, testActor()); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("ownerless gate err=%v", err)
	}
	gate, err := service.CreateGate(ctx, created.ID, GateInput{TaskID: "runtime-task-1", AssetID: item.ID, Action: "test", Reason: "first test"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	if gate.Status != "pending" || gate.ScopeStatus != asset.ScopeStatusInScope {
		t.Fatalf("gate: %#v", gate)
	}
	open, err := service.ListAttention(ctx, created.ID, "open")
	if err != nil || len(open) != 1 || open[0].Gate == nil {
		t.Fatalf("attention: %#v err=%v", open, err)
	}
	if gate, err = service.DecideGate(ctx, created.ID, gate.ID, "approved", "approved for testing", testActor()); err != nil || gate.Status != "approved" {
		t.Fatalf("decide: %#v err=%v", gate, err)
	}
	if open, err = service.ListAttention(ctx, created.ID, "open"); err != nil || len(open) != 0 {
		t.Fatalf("attention after decision: %#v err=%v", open, err)
	}
}

func TestAssetGateCanAttachToSession(t *testing.T) {
	ctx := context.Background()
	service, assets, created, db := newTestService(t)
	item := addAsset(t, assets, created.ID, "example.com")
	insertSession(t, db, "session-1")
	gate, err := service.CreateGate(ctx, created.ID, GateInput{SessionID: "session-1", AssetID: item.ID, Action: "test"}, testActor())
	if err != nil || gate.SessionID != "session-1" {
		t.Fatalf("session gate: %#v err=%v", gate, err)
	}
}

func TestOutOfScopeAssetCannotBeGated(t *testing.T) {
	ctx := context.Background()
	service, assets, created, db := newTestService(t)
	item := addAsset(t, assets, created.ID, "outside.test")
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	if _, err := service.CreateGate(ctx, created.ID, GateInput{TaskID: "runtime-task-1", AssetID: item.ID, Action: "test"}, testActor()); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("err=%v", err)
	}
}

func TestQuestionMessageCreatesAttentionAndReplyResolvesIt(t *testing.T) {
	ctx := context.Background()
	service, _, created, _ := newTestService(t)
	message, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "May I probe?", Body: "Need a decision", RecipientKind: "operator"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	open, err := service.ListAttention(ctx, created.ID, "open")
	if err != nil || len(open) != 1 || open[0].Message == nil {
		t.Fatalf("attention: %#v err=%v", open, err)
	}
	reply, err := service.ReplyMessage(ctx, created.ID, message.ID, "Yes, inside Scope", testActor())
	if err != nil {
		t.Fatal(err)
	}
	if reply.InReplyTo != message.ID {
		t.Fatalf("reply: %#v", reply)
	}
	if open, err = service.ListAttention(ctx, created.ID, "open"); err != nil || len(open) != 0 {
		t.Fatalf("attention after reply: %#v err=%v", open, err)
	}
	original, err := service.GetMessage(ctx, created.ID, message.ID)
	if err != nil || original.Status != "answered" {
		t.Fatalf("original: %#v err=%v", original, err)
	}
}

func TestRuntimeReplyRecipientAndFollowUpAttention(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	insertRuntimeTask(t, db, created.ID, "runtime-task-2")
	message, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Runtime status?", RecipientKind: "task", RecipientTaskID: "runtime-task-1"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ReplyMessage(ctx, created.ID, message.ID, "wrong runtime", Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-2"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong recipient err=%v", err)
	}
	reply, err := service.ReplyMessage(ctx, created.ID, message.ID, "Need another decision", Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"})
	if err != nil {
		t.Fatal(err)
	}
	open, err := service.ListAttention(ctx, created.ID, "open")
	if err != nil || len(open) != 1 || open[0].Message == nil || open[0].Message.ID != reply.ID {
		t.Fatalf("follow-up attention: %#v err=%v", open, err)
	}
}

func TestRuntimeCannotAnswerOperatorQuestion(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	message, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Decision?", RecipientKind: "operator"}, Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ReplyMessage(ctx, created.ID, message.ID, "self answer", Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("runtime reply err=%v", err)
	}
}

func TestOpenAttentionItemsAreCapped(t *testing.T) {
	ctx := context.Background()
	service, _, created, _ := newTestService(t)
	for index := 0; index < 100; index++ {
		if _, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Decision?", RecipientKind: "operator"}, testActor()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "One too many", RecipientKind: "operator"}, testActor()); !errors.Is(err, ErrConflict) {
		t.Fatalf("cap err=%v", err)
	}
}

func TestRuntimeMessageQuotaIncludesReplies(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	runtimeActor := Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"}
	question, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Runtime status?", RecipientKind: "task", RecipientTaskID: "runtime-task-1"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 20; index++ {
		if _, err = service.CreateMessage(ctx, created.ID, MessageInput{Type: "status", Subject: "status", RecipientKind: "operator"}, runtimeActor); err != nil {
			t.Fatal(err)
		}
	}
	insertRuntimeTask(t, db, created.ID, "runtime-task-2")
	if _, err = service.CreateMessage(ctx, created.ID, MessageInput{Type: "status", Subject: "other", RecipientKind: "operator"}, Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-2"}); err != nil {
		t.Fatalf("other runtime quota err=%v", err)
	}
	if _, err = service.ReplyMessage(ctx, created.ID, question.ID, "over quota", runtimeActor); !errors.Is(err, ErrConflict) {
		t.Fatalf("reply quota err=%v", err)
	}
}

func TestSessionDirectedMessageCanBeAnsweredBySession(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertSession(t, db, "session-1")
	insertSession(t, db, "session-2")
	message, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Session status?", RecipientKind: "session", RecipientSessionID: "session-1"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ReplyMessage(ctx, created.ID, message.ID, "wrong session", Actor{Kind: "runtime", ActorID: "runtime", SessionID: "session-2"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong session err=%v", err)
	}
	reply, err := service.ReplyMessage(ctx, created.ID, message.ID, "Need another decision", Actor{Kind: "runtime", ActorID: "runtime", SessionID: "session-1"})
	if err != nil || reply.SenderSessionID != "session-1" {
		t.Fatalf("session reply: %#v err=%v", reply, err)
	}
	open, err := service.ListAttention(ctx, created.ID, "open")
	if err != nil || len(open) != 1 || open[0].Message == nil || open[0].Message.ID != reply.ID {
		t.Fatalf("session follow-up attention: %#v err=%v", open, err)
	}
}

func TestSessionRuntimeGateDefaultsToSessionOwner(t *testing.T) {
	ctx := context.Background()
	service, assets, created, db := newTestService(t)
	item := addAsset(t, assets, created.ID, "example.com")
	insertSession(t, db, "session-1")
	if _, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Link", RecipientKind: "session", RecipientSessionID: "session-1"}, testActor()); err != nil {
		t.Fatal(err)
	}
	gate, err := service.CreateGate(ctx, created.ID, GateInput{AssetID: item.ID, Action: "test"}, Actor{Kind: "runtime", ActorID: "runtime", SessionID: "session-1"})
	if err != nil || gate.SessionID != "session-1" {
		t.Fatalf("runtime session gate: %#v err=%v", gate, err)
	}
}

func TestTaskRuntimeCannotMessageAnotherRuntimeOwner(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	insertRuntimeTask(t, db, created.ID, "runtime-task-2")
	_, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "handoff", Subject: "Take over", RecipientKind: "task", RecipientTaskID: "runtime-task-2"}, Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("cross-owner coordination err=%v", err)
	}
}

func TestTaskRuntimeCannotAddressSessionDirectly(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	insertSession(t, db, "session-1")
	_, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "handoff", Subject: "Runtime link", RecipientKind: "session", RecipientSessionID: "session-1"}, Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("task-to-session err=%v", err)
	}
}

func TestUnlinkedSessionRuntimeCannotWriteProject(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertSession(t, db, "session-1")
	_, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Unlinked", RecipientKind: "operator"}, Actor{Kind: "runtime", ActorID: "runtime", SessionID: "session-1"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("unlinked session err=%v", err)
	}
}

func TestRuntimeCannotReplyAcrossOwnerKinds(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	insertSession(t, db, "session-1")
	if _, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Link", RecipientKind: "session", RecipientSessionID: "session-1"}, testActor()); err != nil {
		t.Fatal(err)
	}
	status, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "status", Subject: "Session status", RecipientKind: "operator"}, Actor{Kind: "runtime", ActorID: "runtime", SessionID: "session-1"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.ReplyMessage(ctx, created.ID, status.ID, "injected instruction", Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("cross-owner reply err=%v", err)
	}
}

func TestAttentionCapacityIsPerRuntimeOwner(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	insertRuntimeTask(t, db, created.ID, "runtime-task-2")
	first := Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"}
	for index := 0; index < 10; index++ {
		if _, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Question", RecipientKind: "operator"}, first); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Blocked", RecipientKind: "operator"}, first); !errors.Is(err, ErrConflict) {
		t.Fatalf("first runtime cap err=%v", err)
	}
	if _, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Allowed", RecipientKind: "operator"}, Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-2"}); err != nil {
		t.Fatalf("second runtime should remain writable: %v", err)
	}
}

func TestOperatorDirectedRuntimeMessageDropsSessionRecipient(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	insertSession(t, db, "session-1")
	message, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "status", Subject: "status", RecipientKind: "operator", RecipientSessionID: "session-1"}, Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"})
	if err != nil || message.RecipientSessionID != "" {
		t.Fatalf("operator recipient fields: %#v err=%v", message, err)
	}
	items, err := service.ListMessagesForSession(ctx, created.ID, "session-1")
	if err != nil || len(items) != 0 {
		t.Fatalf("session messages: %#v err=%v", items, err)
	}
}

func TestRevisionAdvancesForOrchestrationMutations(t *testing.T) {
	ctx := context.Background()
	service, assets, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	item := addAsset(t, assets, created.ID, "example.com")
	assertRevision := func(want int) {
		t.Helper()
		got, err := service.Revision(ctx, created.ID)
		if err != nil || got != want {
			t.Fatalf("revision=%d err=%v want %d", got, err, want)
		}
	}
	assertRevision(0)
	message, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "May I probe?", RecipientKind: "operator"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	assertRevision(1)
	if _, err = service.ReadMessage(ctx, created.ID, message.ID); err != nil {
		t.Fatal(err)
	}
	assertRevision(2)
	if _, err = service.ReplyMessage(ctx, created.ID, message.ID, "Approved", testActor()); err != nil {
		t.Fatal(err)
	}
	assertRevision(3)
	if _, err = service.ReadMessage(ctx, created.ID, message.ID); err != nil {
		t.Fatal(err)
	}
	assertRevision(3)
	gate, err := service.CreateGate(ctx, created.ID, GateInput{TaskID: "runtime-task-1", AssetID: item.ID, Action: "test"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	assertRevision(4)
	if _, err = service.DecideGate(ctx, created.ID, gate.ID, "approved", "", testActor()); err != nil {
		t.Fatal(err)
	}
	assertRevision(5)
	gate, err = service.CreateGate(ctx, created.ID, GateInput{TaskID: "runtime-task-1", AssetID: item.ID, Action: "retest"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	assertRevision(6)
	open, err := service.ListAttention(ctx, created.ID, "open")
	if err != nil || len(open) != 1 {
		t.Fatalf("attention: %#v err=%v", open, err)
	}
	if _, err = service.DismissAttention(ctx, created.ID, open[0].ID); err != nil {
		t.Fatal(err)
	}
	assertRevision(7)
}
