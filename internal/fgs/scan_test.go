package fgs_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"pentest/internal/fgs"
)

func TestMailboxScanAcceptsBoundedPagesWithoutLosingUpdates(t *testing.T) {
	s, c := fixture(t)
	t.Cleanup(func() { s.CloseScans() })
	for i := 0; i < 7; i++ {
		_, err := fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "goal.create", Key: fmt.Sprintf("goal:%d", i), Title: "Check", SuccessCriteria: "Checked"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	complete := false
	for i := 0; i < 30; i++ {
		page, err := s.ReceivePage(t.Context(), c, "scan", 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Receipts) > 2 {
			t.Fatalf("unbounded receipt page: %d", len(page.Receipts))
		}
		if page.Complete {
			complete = true
			break
		}
	}
	if !complete {
		t.Fatal("scan did not finish")
	}
	graph, err := s.Read(t.Context(), c)
	if err != nil || len(graph.Nodes) != 7 {
		t.Fatalf("graph: %+v %v", graph, err)
	}
}

func TestMailboxPagesFindRepairBeyondBlockedPageAfterScanRestart(t *testing.T) {
	s, c := fixture(t)
	t.Cleanup(func() { s.CloseScans() })
	first, err := fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "step.create", Key: "step:missing", Goal: "goal:missing", Action: "Check"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err = fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "goal.create", Key: fmt.Sprintf("goal:%d", i), Title: "Check", SuccessCriteria: "Checked"}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = fgs.EmitResolution(t.Context(), c, "scan", fgs.Identity{ContinuationID: "scan", IntentID: first.ID}, nil, "Not needed"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReceivePage(t.Context(), c, "scan", 2); err != nil {
		t.Fatal(err)
	}
	s.CloseScans()
	for i := 0; i < 50; i++ {
		if _, err = s.ReceivePage(t.Context(), c, "scan", 2); err != nil {
			t.Fatal(err)
		}
		graph, err := s.Read(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		if len(graph.Nodes) == 5 {
			return
		}
	}
	t.Fatal("repair beyond the blocked page did not release queued updates")
}

func TestMailboxRepairKeepsQueuedWorkBeforeLaterPageUpdates(t *testing.T) {
	s, c := fixture(t)
	t.Cleanup(s.CloseScans)
	const continuation = "scan"
	first, err := fgs.Emit(t.Context(), c, continuation, []fgs.Operation{{Op: "step.create", Key: "step:bad", Goal: "goal:missing", Action: "Bad"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fgs.Emit(t.Context(), c, continuation, []fgs.Operation{{Op: "goal.create", Key: "goal:queued", Title: "Queued", SuccessCriteria: "Checked"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = fgs.EmitResolution(t.Context(), c, continuation, fgs.Identity{ContinuationID: continuation, IntentID: first.ID}, nil, "Withdraw"); err != nil {
		t.Fatal(err)
	}
	last, err := fgs.Emit(t.Context(), c, continuation, []fgs.Operation{{Op: "goal.transition", Key: "goal:queued", From: "open", To: "active"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		if _, err = s.ReceivePage(t.Context(), c, continuation, 2); err != nil {
			t.Fatal(err)
		}
		r, err := s.Receipt(t.Context(), c, continuation, last.ID)
		if err == nil {
			if r.State != "applied" {
				t.Fatalf("later update overtook queued work: %+v", r)
			}
			return
		}
	}
	t.Fatal("queued work did not settle")
}

func TestMailboxScanFindsUpdatePublishedAfterComplete(t *testing.T) {
	s, c := fixture(t)
	t.Cleanup(s.CloseScans)
	if _, err := fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "goal.create", Key: "goal:first", Title: "First", SuccessCriteria: "Checked"}}); err != nil {
		t.Fatal(err)
	}
	complete := false
	for i := 0; i < 20; i++ {
		page, err := s.ReceivePage(t.Context(), c, "scan", 64)
		if err != nil {
			t.Fatal(err)
		}
		if page.Complete {
			complete = true
			break
		}
	}
	if !complete {
		t.Fatal("initial scan did not complete")
	}
	second, err := fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "goal.create", Key: "goal:second", Title: "Second", SuccessCriteria: "Checked"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if _, err = s.ReceivePage(t.Context(), c, "scan", 64); err != nil {
			t.Fatal(err)
		}
		if receipt, receiptErr := s.Receipt(t.Context(), c, "scan", second.ID); receiptErr == nil {
			if receipt.State != "applied" {
				t.Fatalf("second receipt: %+v", receipt)
			}
			return
		}
	}
	t.Fatal("scan did not ingest update published after completion")
}

func TestMailboxScanRestoresReceiptAfterDeliveryFailure(t *testing.T) {
	s, c := fixture(t)
	t.Cleanup(s.CloseScans)
	continuation := "scan"
	update, err := fgs.Emit(t.Context(), c, continuation, []fgs.Operation{{Op: "goal.create", Key: "goal:receipt", Title: "Receipt", SuccessCriteria: "Checked"}})
	if err != nil {
		t.Fatal(err)
	}
	receiptDir := filepath.Join(c.Workdir, "graph", "receipts", continuation)
	if err = os.MkdirAll(filepath.Dir(receiptDir), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(receiptDir, []byte("blocked receipt directory"), 0600); err != nil {
		t.Fatal(err)
	}
	var scanErr error
	for i := 0; i < 20; i++ {
		if _, scanErr = s.ReceivePage(t.Context(), c, continuation, 64); scanErr != nil {
			break
		}
	}
	if scanErr == nil {
		t.Fatal("blocked receipt delivery should fail")
	}
	if err = os.Remove(receiptDir); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if _, err = s.ReceivePage(t.Context(), c, continuation, 64); err != nil {
			t.Fatal(err)
		}
		if _, err = os.Stat(filepath.Join(receiptDir, update.ID+".json")); err == nil {
			return
		}
	}
	t.Fatal("scan did not restore the missing receipt")
}

func TestMailboxScanFindsUpdatePublishedDuringDiscovery(t *testing.T) {
	s, c := fixture(t)
	t.Cleanup(s.CloseScans)
	for i := 0; i < 3; i++ {
		if _, err := fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "goal.create", Key: fmt.Sprintf("goal:early-%d", i), Title: "Early", SuccessCriteria: "Checked"}}); err != nil {
			t.Fatal(err)
		}
	}
	if page, err := s.ReceivePage(t.Context(), c, "scan", 1); err != nil || page.Complete {
		t.Fatalf("first discovery page: %+v %v", page, err)
	}
	late, err := fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "goal.create", Key: "goal:late", Title: "Late", SuccessCriteria: "Checked"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		if _, err = s.ReceivePage(t.Context(), c, "scan", 1); err != nil {
			t.Fatal(err)
		}
		if receipt, receiptErr := s.Receipt(t.Context(), c, "scan", late.ID); receiptErr == nil {
			if receipt.State != "applied" {
				t.Fatalf("late receipt: %+v", receipt)
			}
			return
		}
	}
	t.Fatal("scan missed update published during discovery")
}

func TestMailboxScanRefreshesRejectionReceiptAfterCrossContinuationRepair(t *testing.T) {
	s, c := fixture(t)
	t.Cleanup(s.CloseScans)
	first, err := fgs.Emit(t.Context(), c, "old", []fgs.Operation{{Op: "step.create", Key: "step:missing", Goal: "goal:missing", Action: "Check"}})
	if err != nil {
		t.Fatal(err)
	}
	settle := func(continuation string) {
		for i := 0; i < 30; i++ {
			if _, err = s.ReceivePage(t.Context(), c, continuation, 64); err != nil {
				t.Fatal(err)
			}
		}
	}
	settle("old")
	if _, err = fgs.Emit(t.Context(), c, "new", []fgs.Operation{{Op: "goal.create", Key: "goal:new", Title: "New", SuccessCriteria: "Checked"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = fgs.EmitResolution(t.Context(), c, "new", fgs.Identity{ContinuationID: "old", IntentID: first.ID}, nil, "No longer needed"); err != nil {
		t.Fatal(err)
	}
	settle("new")
	if _, err = s.ReceivePage(t.Context(), c, "old", 64); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(c.Workdir, "graph", "receipts", "old", first.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var receipt fgs.Receipt
	if err = json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.State != "superseded" {
		t.Fatalf("old receipt file: %+v", receipt)
	}
}

func TestMailboxScanSettlesWhilePublishingContinues(t *testing.T) {
	s, c := fixture(t)
	t.Cleanup(s.CloseScans)
	for i := 0; i < 6; i++ {
		if _, err := fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "goal.create", Key: fmt.Sprintf("goal:initial-%d", i), Title: "Initial", SuccessCriteria: "Checked"}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ReceivePage(t.Context(), c, "scan", 1); err != nil {
		t.Fatal(err)
	}
	publish := make(chan struct{}, 80)
	publisherDone := make(chan error, 1)
	go func() {
		count := 0
		for range publish {
			_, err := fgs.Emit(t.Context(), c, "scan", []fgs.Operation{{Op: "goal.create", Key: fmt.Sprintf("goal:live-%d", count), Title: "Live", SuccessCriteria: "Checked"}})
			if err != nil {
				publisherDone <- err
				return
			}
			count++
		}
		publisherDone <- nil
	}()
	var scanErr error
	settled := false
	for i := 0; i < 80; i++ {
		publish <- struct{}{}
		page, err := s.ReceivePage(t.Context(), c, "scan", 1)
		if err != nil {
			scanErr = err
			break
		}
		if len(page.Receipts) != 0 {
			settled = true
			break
		}
	}
	close(publish)
	if err := <-publisherDone; err != nil {
		t.Fatal(err)
	}
	if scanErr != nil {
		t.Fatal(scanErr)
	}
	if !settled {
		t.Fatal("scan made no settlement progress while publishing continued")
	}
}
