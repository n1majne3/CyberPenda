package task_test

import (
	"strings"
	"testing"

	"pentest/internal/task"
)

func TestPentestRuntimeInstructionsRequireExecutedProofBasis(t *testing.T) {
	text := task.TypePentest.RuntimeInstructions()
	for _, want := range []string{"proof_basis", "executed_live", "executed_lab", "counterevidence", "reachability", "simpler explanation"} {
		if !strings.Contains(text, want) {
			t.Fatalf("Pentest instructions miss %q:\n%s", want, text)
		}
	}
	if strings.Contains(task.TypeCTFChallenge.RuntimeInstructions(), "proof_basis") {
		t.Fatal("CTF instructions must not use Finding proof_basis")
	}
}
