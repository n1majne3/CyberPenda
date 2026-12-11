package fgs_test

import (
	"fmt"
	"path/filepath"
	"testing"

	"pentest/internal/fgs"
	"pentest/internal/owner"
	"pentest/internal/store"
)

func BenchmarkFGSReceivePageReplay(b *testing.B) {
	db, err := store.Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	service := fgs.NewService(db)
	contract := owner.NewSessionContract("session-a", b.TempDir())
	for i := 0; i < 128; i++ {
		_, err = fgs.Emit(b.Context(), contract, "scan", []fgs.Operation{{Op: "goal.create", Key: fmt.Sprintf("goal:%03d", i), Title: "Check", SuccessCriteria: "Checked"}})
		if err != nil {
			b.Fatal(err)
		}
	}
	settle := func() {
		for step := 0; step < 20; step++ {
			page, err := service.ReceivePage(b.Context(), contract, "scan", 64)
			if err != nil {
				b.Fatal(err)
			}
			if page.Complete {
				return
			}
		}
		b.Fatal("scan did not complete")
	}
	settle()
	graph, err := service.Read(b.Context(), contract)
	if err != nil || len(graph.Nodes) != 128 {
		b.Fatalf("settled graph has %d nodes: %v", len(graph.Nodes), err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		settle()
	}
}
