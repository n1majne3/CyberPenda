package adapters

import "testing"

func TestBuildBlackboardV2ResumePromptIncludesAuditorHints(t *testing.T) {
	prompt := BuildBlackboardV2ResumePrompt(BlackboardV2ResumeRequest{
		TaskGoal:   "Get access to the admin panel",
		AuditHints: []string{"Objective objective:web stalled after 3 unsuccessful attempts: change the angle"},
	})
	want := "Task Goal:\nGet access to the admin panel\n\nAuditor Hints (do not repeat a stalled direction):\n- Objective objective:web stalled after 3 unsuccessful attempts: change the angle"
	if prompt != want {
		t.Fatalf("resume prompt = %q, want %q", prompt, want)
	}
}

func TestBuildBlackboardV2ResumePromptOmitsAuditorSectionWithoutHints(t *testing.T) {
	prompt := BuildBlackboardV2ResumePrompt(BlackboardV2ResumeRequest{TaskGoal: "Get access"})
	if prompt != "Task Goal:\nGet access" {
		t.Fatalf("resume prompt = %q", prompt)
	}
}
