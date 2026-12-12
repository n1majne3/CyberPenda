package adapters

import "strings"

type TaskResumeRequest struct {
	TaskGoal string
	Steering []string
}

func BuildTaskResumePrompt(request TaskResumeRequest) string {
	var prompt strings.Builder
	prompt.WriteString("Task Goal:\n")
	prompt.WriteString(strings.TrimSpace(request.TaskGoal))
	if len(request.Steering) != 0 {
		prompt.WriteString("\n\nHarness Steering:\n")
		for _, directive := range request.Steering {
			prompt.WriteString("- ")
			prompt.WriteString(strings.TrimSpace(directive))
			prompt.WriteByte('\n')
		}
	}
	return strings.TrimSpace(prompt.String())
}
