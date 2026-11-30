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

func TestAssetGateControlsDispatchAndAttentionResolves(t *testing.T) {
	ctx := context.Background()
	service, assets, created, db := newTestService(t)
	item := addAsset(t, assets, created.ID, "example.com")
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	run, err := service.CreateRun(ctx, created.ID, RunInput{Objective: "Coordinate web work"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.CreateTask(ctx, created.ID, run.ID, TaskInput{Title: "Test example.com", AssetIDs: []string{item.ID}}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.CreateDispatch(ctx, created.ID, task.ID, DispatchInput{TargetTaskID: "runtime-task-1"}, testActor()); !errors.Is(err, ErrGateRequired) {
		t.Fatalf("ungated dispatch err=%v", err)
	}
	gate, err := service.CreateGate(ctx, created.ID, GateInput{TaskID: task.ID, AssetID: item.ID, Action: task.GateAction, Reason: "first test"}, testActor())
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
	if _, err = service.CreateDispatch(ctx, created.ID, task.ID, DispatchInput{TargetTaskID: "runtime-task-1"}, testActor()); !errors.Is(err, ErrGateRequired) {
		t.Fatalf("pending gate dispatch err=%v", err)
	}
	if gate, err = service.DecideGate(ctx, created.ID, gate.ID, "approved", "approved for testing", testActor()); err != nil || gate.Status != "approved" {
		t.Fatalf("decide: %#v err=%v", gate, err)
	}
	if open, err = service.ListAttention(ctx, created.ID, "open"); err != nil || len(open) != 0 {
		t.Fatalf("attention after decision: %#v err=%v", open, err)
	}
	dispatch, err := service.CreateDispatch(ctx, created.ID, task.ID, DispatchInput{TargetTaskID: "runtime-task-1"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	if dispatch, err = service.StartDispatch(ctx, created.ID, dispatch.ID); err != nil || dispatch.Status != "in_progress" {
		t.Fatalf("start: %#v err=%v", dispatch, err)
	}
	if dispatch, err = service.SettleDispatch(ctx, created.ID, dispatch.ID, "succeeded", "done"); err != nil || dispatch.Status != "succeeded" {
		t.Fatalf("settle: %#v err=%v", dispatch, err)
	}
	task, err = service.GetTask(ctx, created.ID, task.ID)
	if err != nil || task.Status != "succeeded" || task.ResultSummary != "done" {
		t.Fatalf("task: %#v err=%v", task, err)
	}
}

func TestOutOfScopeAssetCannotBeGated(t *testing.T) {
	ctx := context.Background()
	service, assets, created, _ := newTestService(t)
	item := addAsset(t, assets, created.ID, "outside.test")
	if _, err := service.CreateGate(ctx, created.ID, GateInput{AssetID: item.ID, Action: "test"}, testActor()); !errors.Is(err, ErrOutOfScope) {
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

func TestReadyTasksRespectDependencies(t *testing.T) {
	ctx := context.Background()
	service, _, created, _ := newTestService(t)
	run, err := service.CreateRun(ctx, created.ID, RunInput{Objective: "chain"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	first, err := service.CreateTask(ctx, created.ID, run.ID, TaskInput{Title: "first"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.CreateTask(ctx, created.ID, run.ID, TaskInput{Title: "second", DependsOn: []string{first.ID}}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	ready, err := service.ListTasks(ctx, created.ID, run.ID, true)
	if err != nil || len(ready) != 1 || ready[0].ID != first.ID {
		t.Fatalf("ready: %#v err=%v", ready, err)
	}
	if _, err = service.SetTaskStatus(ctx, created.ID, first.ID, "succeeded"); err != nil {
		t.Fatal(err)
	}
	ready, err = service.ListTasks(ctx, created.ID, run.ID, true)
	if err != nil || len(ready) != 1 || ready[0].ID != second.ID {
		t.Fatalf("ready after dependency: %#v err=%v", ready, err)
	}
}

func TestRuntimeCannotAnswerOperatorQuestion(t *testing.T) {
	ctx := context.Background()
	service, _, created, _ := newTestService(t)
	message, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Decision?", RecipientKind: "operator"}, Actor{Kind: "runtime", ActorID: "runtime"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ReplyMessage(ctx, created.ID, message.ID, "self answer", Actor{Kind: "runtime", ActorID: "runtime"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("runtime reply err=%v", err)
	}
}

func TestDispatchRequiresDependenciesAndSingleActiveAssignment(t *testing.T) {
	ctx := context.Background()
	service, _, created, db := newTestService(t)
	insertRuntimeTask(t, db, created.ID, "runtime-task-1")
	insertRuntimeTask(t, db, created.ID, "runtime-task-2")
	run, err := service.CreateRun(ctx, created.ID, RunInput{Objective: "chain"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	first, err := service.CreateTask(ctx, created.ID, run.ID, TaskInput{Title: "first"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.CreateTask(ctx, created.ID, run.ID, TaskInput{Title: "second", DependsOn: []string{first.ID}}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.CreateDispatch(ctx, created.ID, second.ID, DispatchInput{TargetTaskID: "runtime-task-1"}, testActor()); !errors.Is(err, ErrConflict) {
		t.Fatalf("dependency dispatch err=%v", err)
	}
	dispatch, err := service.CreateDispatch(ctx, created.ID, first.ID, DispatchInput{TargetTaskID: "runtime-task-1"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.CreateDispatch(ctx, created.ID, first.ID, DispatchInput{TargetTaskID: "runtime-task-2"}, testActor()); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate dispatch err=%v", err)
	}
	if _, err = service.SetTaskStatus(ctx, created.ID, first.ID, "canceled"); err != nil {
		t.Fatal(err)
	}
	if _, err = service.StartDispatch(ctx, created.ID, dispatch.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("canceled start err=%v", err)
	}
	dispatch, err = service.GetDispatch(ctx, created.ID, dispatch.ID)
	if err != nil || dispatch.Status != "canceled" {
		t.Fatalf("dispatch after cancel: %#v err=%v", dispatch, err)
	}
}

func TestOutOfScopeGateCanBeRejected(t *testing.T) {
	ctx := context.Background()
	service, assets, created, db := newTestService(t)
	item := addAsset(t, assets, created.ID, "example.com")
	gate, err := service.CreateGate(ctx, created.ID, GateInput{AssetID: item.ID, Action: "test"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE projects SET scope_json='{}' WHERE id=?`, created.ID); err != nil {
		t.Fatal(err)
	}
	gate, err = service.DecideGate(ctx, created.ID, gate.ID, "rejected", "out of scope now", testActor())
	if err != nil || gate.Status != "rejected" {
		t.Fatalf("reject out-of-scope gate: %#v err=%v", gate, err)
	}
}

func TestRuntimeReplyRecipientAndFollowUpAttention(t *testing.T) {
	ctx := context.Background()
	service, _, created, _ := newTestService(t)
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
	service, _, created, _ := newTestService(t)
	runtimeActor := Actor{Kind: "runtime", ActorID: "runtime", TaskID: "runtime-task-1"}
	question, err := service.CreateMessage(ctx, created.ID, MessageInput{Type: "question", Subject: "Runtime status?", RecipientKind: "task", RecipientTaskID: "runtime-task-1"}, testActor())
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 200; index++ {
		if _, err = service.CreateMessage(ctx, created.ID, MessageInput{Type: "status", Subject: "status", RecipientKind: "task", RecipientTaskID: "runtime-task-1"}, runtimeActor); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = service.ReplyMessage(ctx, created.ID, question.ID, "over quota", runtimeActor); !errors.Is(err, ErrConflict) {
		t.Fatalf("reply quota err=%v", err)
	}
}
