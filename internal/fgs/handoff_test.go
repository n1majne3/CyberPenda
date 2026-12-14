package fgs_test

import (
	"strings"
	"testing"

	"pentest/internal/fgs"
)

func validHandoff() *fgs.Handoff {
	return &fgs.Handoff{Target: "10.0.0.5:8080", Scope: "Only the upload API; do not touch login", DoNotRepeat: []string{"anonymous GET /admin (403)"}, ExpectedOutput: "Result file graph/results/step-upload.md with tested payloads"}
}

func TestDispatchedStepRequiresHandoff(t *testing.T) {
	_, _, send := provenanceStart(t)
	r := send(2, fgs.Operation{Op: "step.transition", Key: "step:probe", From: "open", To: "running", Executor: "execute-1"})
	if r.State != "action_required" || !strings.Contains(r.Message, "handoff") || !strings.Contains(r.Message, "target") {
		t.Fatalf("dispatch without handoff: %+v", r)
	}
	_, _, send = provenanceStart(t)
	r = send(2, fgs.Operation{Op: "step.create", Key: "step:upload", Goal: "goal:admin", Action: "Test upload", Executor: "execute-2"})
	if r.State != "action_required" || !strings.Contains(r.Message, "handoff") {
		t.Fatalf("dispatched Step creation without handoff: %+v", r)
	}
}

func TestHandoffIsValidatedAndStored(t *testing.T) {
	s, c, send := provenanceStart(t)
	r := send(2,
		fgs.Operation{Op: "step.create", Key: "step:upload", Goal: "goal:admin", Action: "Test upload", Handoff: validHandoff()},
		fgs.Operation{Op: "step.transition", Key: "step:upload", From: "open", To: "running", Executor: "execute-1"},
		fgs.Operation{Op: "step.transition", Key: "step:probe", From: "open", To: "running", Executor: "execute-2", Handoff: validHandoff()})
	if r.State != "applied" {
		t.Fatalf("handoff rejected: %+v", r)
	}
	graph, err := s.Read(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range graph.Nodes {
		if (node.Key == "step:upload" || node.Key == "step:probe") && (node.Handoff == nil || node.Handoff.Target != "10.0.0.5:8080" || len(node.Handoff.DoNotRepeat) != 1) {
			t.Fatalf("handoff not stored: %+v", node)
		}
	}
	r = send(3, fgs.Operation{Op: "step.transition", Key: "step:probe", From: "running", To: "blocked", Reason: "waiting", Handoff: validHandoff()})
	if r.State != "action_required" || !strings.Contains(r.Message, "running") {
		t.Fatalf("handoff outside dispatch: %+v", r)
	}
}

func TestHandoffRejectionsExplainRepair(t *testing.T) {
	cases := []struct {
		name    string
		handoff fgs.Handoff
		want    string
	}{
		{"missing target", fgs.Handoff{Scope: "upload", ExpectedOutput: "result"}, "target"},
		{"missing scope", fgs.Handoff{Target: "10.0.0.5", ExpectedOutput: "result"}, "scope"},
		{"missing output", fgs.Handoff{Target: "10.0.0.5", Scope: "upload"}, "expected_output"},
		{"blank exclusion", fgs.Handoff{Target: "10.0.0.5", Scope: "upload", ExpectedOutput: "result", DoNotRepeat: []string{" "}}, "do_not_repeat"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, send := provenanceStart(t)
			handoff := tc.handoff
			r := send(2, fgs.Operation{Op: "step.create", Key: "step:upload", Goal: "goal:admin", Action: "Test upload", Handoff: &handoff})
			if r.State != "action_required" || !strings.Contains(r.Message, tc.want) {
				t.Fatalf("receipt: %+v", r)
			}
		})
	}
}
