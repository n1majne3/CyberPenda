package fgs_test

import (
	"fmt"
	"math/rand"
	"testing"
	"testing/quick"

	"pentest/internal/fgs"
)

func TestMailboxScanEventuallySettlesEveryPublishedIntentProperty(t *testing.T) {
	property := func(seed int64, countInput, pageInput uint) bool {
		s, c := fixture(t)
		defer s.CloseScans()
		random := rand.New(rand.NewSource(seed))
		count := 1 + int(countInput%8)
		basePage := 1 + int(pageInput%4)
		const continuation = "scan"
		emit := func(index int) fgs.Update {
			identity, err := fgs.Emit(t.Context(), c, continuation, []fgs.Operation{{
				Op: "goal.create", Key: fmt.Sprintf("goal:%d", index), Title: "Check", SuccessCriteria: "Checked",
			}})
			if err != nil {
				t.Fatal(err)
			}
			return identity
		}
		emitted := []fgs.Update{emit(0)}
		next := 1
		actions := make([]bool, 0, count*6)
		for next < count {
			actions = append(actions, true)
			next++
		}
		next = 1
		for range count * 5 {
			actions = append(actions, false)
		}
		random.Shuffle(len(actions), func(i, j int) { actions[i], actions[j] = actions[j], actions[i] })
		receive := func() bool {
			limit := basePage + random.Intn(2)
			page, err := s.ReceivePage(t.Context(), c, continuation, limit)
			return err == nil && len(page.Receipts) <= limit
		}
		for _, emitNext := range actions {
			if emitNext {
				emitted = append(emitted, emit(next))
				next++
				continue
			}
			if !receive() {
				return false
			}
		}
		settled := map[string]fgs.Receipt{}
		for range count*20 + 30 {
			if len(settled) == len(emitted) {
				graph, err := s.Read(t.Context(), c)
				if err != nil || len(graph.Nodes) != len(emitted) {
					return false
				}
				for _, identity := range emitted {
					receipt := settled[identity.ID]
					if receipt.State != "applied" || receipt.ContinuationID != continuation {
						return false
					}
				}
				return true
			}
			if !receive() {
				return false
			}
			for _, identity := range emitted {
				if _, ok := settled[identity.ID]; ok {
					continue
				}
				if receipt, err := s.Receipt(t.Context(), c, continuation, identity.ID); err == nil {
					settled[identity.ID] = receipt
				}
			}
		}
		return false
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 30, Rand: rand.New(rand.NewSource(3))}); err != nil {
		t.Fatal(err)
	}
}
