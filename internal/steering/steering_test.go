package steering

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"pentest/internal/owner"
	"pentest/internal/store"
)

const testClientSelectionIdentity = "{\"model_provider_id\":\"test-provider\",\"model\":\"test-model\",\"requested_reasoning_effort\":\"\"}"

func newTestService(t *testing.T) *Service {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewService(db)
}

func TestAcceptAssignsFIFOQueueOrderPerOwner(t *testing.T) {
	service := newTestService(t)
	ctx := context.Background()
	input := AcceptRequest{
		RequestID: "req-1", ClientSelectionIdentity: testClientSelectionIdentity, Message: "first", Mode: owner.SteeringModeInTurnSteer,
		ExpectedProviderTurnID: "turn-expected",
	}
	first, err := service.Accept(ctx, owner.KindTask, "task-1", input, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Accept(ctx, owner.KindTask, "task-1", AcceptRequest{RequestID: "req-2", ClientSelectionIdentity: testClientSelectionIdentity, Message: "second", Mode: owner.SteeringModeInTurnSteer}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sessionFirst, err := service.Accept(ctx, owner.KindSession, "session-1", input, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.State != owner.SteeringPending || first.QueueOrder != 1 || second.QueueOrder != 2 {
		t.Fatalf("task queue order = %d, %d (states %s, %s), want 1 then 2", first.QueueOrder, second.QueueOrder, first.State, second.State)
	}
	if first.ExpectedProviderTurnID != "turn-expected" || sessionFirst.ExpectedProviderTurnID != "turn-expected" {
		t.Fatalf("expected provider Turn was not durable: task=%#v session=%#v", first, sessionFirst)
	}
	if sessionFirst.QueueOrder != 1 {
		t.Fatalf("session queue order = %d, want owner-local order 1", sessionFirst.QueueOrder)
	}
	oldest, err := service.OldestPending(owner.KindTask, "task-1")
	if err != nil || oldest == nil || oldest.RequestID != "req-1" {
		t.Fatalf("oldest pending = %#v err=%v, want req-1", oldest, err)
	}
}

func TestAcceptRequiresClientSelectionIdentity(t *testing.T) {
	service := newTestService(t)

	_, err := service.Accept(context.Background(), owner.KindTask, "task-1", AcceptRequest{
		RequestID: "missing-selection-identity", Message: "focus", Mode: owner.SteeringModeInTurnSteer,
	}, nil)
	if err == nil {
		t.Fatal("expected missing client selection identity to be rejected")
	}
}

func TestAcceptPersistsClientSelectionIdentity(t *testing.T) {
	service := newTestService(t)
	ctx := context.Background()
	const identity = "{\"model_provider_id\":\"provider-1\",\"model\":\"model-1\",\"requested_reasoning_effort\":\"high\"}"
	record, err := service.Accept(ctx, owner.KindTask, "task-1", AcceptRequest{
		RequestID: "selection-identity", Message: "focus", Mode: owner.SteeringModeInTurnSteer,
		ClientSelectionIdentity: identity,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if record.ClientSelectionIdentity != identity {
		t.Fatalf("accepted client selection identity = %q, want %q", record.ClientSelectionIdentity, identity)
	}
	loaded, err := service.ByRequestID(owner.KindTask, "task-1", "selection-identity")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ClientSelectionIdentity != identity {
		t.Fatalf("loaded client selection identity = %q, want %q", loaded.ClientSelectionIdentity, identity)
	}
}

func TestDuplicateRequestIdentityIsRejected(t *testing.T) {
	service := newTestService(t)
	ctx := context.Background()
	input := AcceptRequest{RequestID: "dup", ClientSelectionIdentity: testClientSelectionIdentity, Message: "same", Mode: owner.SteeringModeInTurnSteer}
	if _, err := service.Accept(ctx, owner.KindTask, "task-1", input, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Accept(ctx, owner.KindTask, "task-1", input, nil); !errors.Is(err, ErrDuplicateRequest) {
		t.Fatalf("duplicate accept error = %v, want ErrDuplicateRequest", err)
	}
}

func TestFenceTransitionIsExactlyOnce(t *testing.T) {
	service := newTestService(t)
	ctx := context.Background()
	record, err := service.Accept(ctx, owner.KindTask, "task-1", AcceptRequest{
		RequestID: "fence", ClientSelectionIdentity: testClientSelectionIdentity, Message: "fence me", Mode: owner.SteeringModeInterruptThenReplace,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	fenced, err := service.MarkDispatchStarted(ctx, record.ID, "continuation-1", record.CreatedAt)
	if err != nil || fenced.State != owner.SteeringDispatchStarted {
		t.Fatalf("fence = %#v err=%v, want dispatch_started", fenced, err)
	}
	if fenced.ContinuationID != "continuation-1" || fenced.SendStartedAt == nil {
		t.Fatalf("fence evidence = %#v", fenced)
	}
	// A second fence is an idempotent replay of the durable state.
	again, err := service.MarkDispatchStarted(ctx, record.ID, "continuation-2", record.CreatedAt)
	if err != nil || again.State != owner.SteeringDispatchStarted || again.ContinuationID != "continuation-1" {
		t.Fatalf("second fence = %#v err=%v, must not rewrite the fence", again, err)
	}
}

func TestClosedReasonVocabularyRejectsArbitraryReasons(t *testing.T) {
	service := newTestService(t)
	ctx := context.Background()
	record, err := service.Accept(ctx, owner.KindTask, "task-1", AcceptRequest{
		RequestID: "reason", ClientSelectionIdentity: testClientSelectionIdentity, Message: "reject bad reason", Mode: owner.SteeringModeInTurnSteer,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.MarkFailed(ctx, record.ID, "not-a-closed-reason", "freeform"); !errors.Is(err, ErrInvalidReason) {
		t.Fatalf("arbitrary reason error = %v, want ErrInvalidReason", err)
	}
	if _, err := service.SettleOwner(ctx, owner.KindTask, "task-1", "freeform", "settle"); !errors.Is(err, ErrInvalidReason) {
		t.Fatalf("arbitrary settle reason error = %v, want ErrInvalidReason", err)
	}
	if _, err := service.MarkActionRequired(ctx, record.ID, owner.SteeringReasonDeliveryAmbiguous, "ambiguous"); err != nil {
		t.Fatal(err)
	}
	terminal, err := service.ByRequestID(owner.KindTask, "task-1", "reason")
	if err != nil || terminal.State != owner.SteeringActionRequired || terminal.ErrorCode != owner.SteeringReasonDeliveryAmbiguous {
		t.Fatalf("action_required record = %#v err=%v", terminal, err)
	}
}

func TestSettleOwnerDistinguishesPreFenceAndPostFence(t *testing.T) {
	service := newTestService(t)
	ctx := context.Background()
	pending, err := service.Accept(ctx, owner.KindTask, "task-1", AcceptRequest{
		RequestID: "pre-fence", ClientSelectionIdentity: testClientSelectionIdentity, Message: "never sent", Mode: owner.SteeringModeInTurnSteer,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = pending
	fenced, err := service.Accept(ctx, owner.KindTask, "task-1", AcceptRequest{
		RequestID: "post-fence", ClientSelectionIdentity: testClientSelectionIdentity, Message: "may have been sent", Mode: owner.SteeringModeInTurnSteer,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.MarkDispatchStarted(ctx, fenced.ID, "", fenced.CreatedAt); err != nil {
		t.Fatal(err)
	}
	settled, err := service.SettleOwner(ctx, owner.KindTask, "task-1", owner.SteeringReasonOwnerStopped, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	byRequest := func(requestID string) *owner.SteeringRecord {
		record, err := service.ByRequestID(owner.KindTask, "task-1", requestID)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	pre := byRequest("pre-fence")
	if pre.State != owner.SteeringFailed || pre.ErrorCode != owner.SteeringReasonOwnerStopped {
		t.Fatalf("pre-fence settlement = %#v, want failed(owner_stopped)", pre)
	}
	post := byRequest("post-fence")
	if post.State != owner.SteeringActionRequired || post.ErrorCode != owner.SteeringReasonDeliveryAmbiguous {
		t.Fatalf("post-fence settlement = %#v, want action_required(delivery_ambiguous)", post)
	}
	if len(settled) != 2 {
		t.Fatalf("settled records = %d, want 2", len(settled))
	}
}
