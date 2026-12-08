package orchestration

import (
	"context"
	"testing"
)

func TestRecordAuditorHintIsIdempotentPerSource(t *testing.T) {
	service, _, project, _ := newTestService(t)
	ctx := context.Background()
	source := "auditor:objective_stalled:objective:stalled:3"

	created, err := service.RecordAuditorHint(ctx, project.ID, source, "Objective stalled", "Three attempts ended without success")
	if err != nil || !created {
		t.Fatalf("first hint = %v, %v, want created", created, err)
	}
	created, err = service.RecordAuditorHint(ctx, project.ID, source, "Objective stalled", "Three attempts ended without success")
	if err != nil || created {
		t.Fatalf("replayed hint = %v, %v, want skipped", created, err)
	}

	items, err := service.ListAttention(ctx, project.ID, "open")
	if err != nil {
		t.Fatalf("list attention: %v", err)
	}
	if len(items) != 1 || items[0].Kind != AttentionKindAuditorHint || items[0].SourceID != source || items[0].Message != nil || items[0].Gate != nil {
		t.Fatalf("auditor attention items = %#v", items)
	}
}

func TestRecordAuditorHintRejectsEmptyInput(t *testing.T) {
	service, _, project, _ := newTestService(t)
	if _, err := service.RecordAuditorHint(context.Background(), project.ID, "", "Title", ""); err != ErrInvalidInput {
		t.Fatalf("empty source error = %v, want ErrInvalidInput", err)
	}
	if _, err := service.RecordAuditorHint(context.Background(), project.ID, "auditor:src", "", ""); err != ErrInvalidInput {
		t.Fatalf("empty title error = %v, want ErrInvalidInput", err)
	}
}
