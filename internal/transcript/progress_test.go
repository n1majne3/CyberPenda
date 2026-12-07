package transcript_test

import (
	"testing"

	"pentest/internal/transcript"
)

func TestIsForwardProgress(t *testing.T) {
	cases := []struct {
		name  string
		entry transcript.Entry
		want  bool
	}{
		{name: "tool call", entry: transcript.Entry{Kind: transcript.KindToolCall}, want: true},
		{name: "tool result", entry: transcript.Entry{Kind: transcript.KindToolResult}, want: true},
		{name: "reasoning", entry: transcript.Entry{Kind: transcript.KindReasoning}, want: true},
		{name: "subagent block", entry: transcript.Entry{Kind: transcript.KindSubagentBlock}, want: true},
		{name: "assistant message", entry: transcript.Entry{Kind: transcript.KindMessage, Role: transcript.RoleAssistant}, want: true},
		{name: "user message is control input", entry: transcript.Entry{Kind: transcript.KindMessage, Role: transcript.RoleUser}, want: false},
		{name: "system message is control noise", entry: transcript.Entry{Kind: transcript.KindMessage, Role: transcript.RoleSystem}, want: false},
		{name: "ordinary runtime output", entry: transcript.Entry{ID: "event-runtime", Kind: transcript.KindRuntimeOutput}, want: true},
		{name: "runtime process lifecycle row", entry: transcript.Entry{ID: "event-process", Kind: transcript.KindRuntimeOutput}, want: false},
		{name: "continuation row", entry: transcript.Entry{Kind: transcript.KindContinuation}, want: false},
		{name: "error row", entry: transcript.Entry{Kind: transcript.KindError}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := transcript.IsForwardProgress(tc.entry); got != tc.want {
				t.Fatalf("IsForwardProgress(%#v) = %v, want %v", tc.entry, got, tc.want)
			}
		})
	}
}

func TestForwardProgressRequiresTranscriptProjection(t *testing.T) {
	events := []transcript.Event{
		{
			ID: "ev-error", Seq: 1, Kind: "runtime_output",
			Payload: map[string]any{
				"stream": transcript.PiSessionStream,
				"text":   `{"type":"message","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"provider context exhausted"}}`,
			},
		},
		{
			ID: "ev-output", Seq: 2, Kind: "runtime_output",
			Payload: map[string]any{"stream": "stdout", "text": "ordinary runtime output"},
		},
	}
	entries := transcript.BuildWindow(transcript.Subject{}, events, transcript.WindowContext{Adapter: "pi"})
	if len(entries) != 2 {
		t.Fatalf("expected two projected entries, got %#v", entries)
	}
	if entries[0].Kind != transcript.KindError || transcript.IsForwardProgress(entries[0]) {
		t.Fatalf("embedded provider error must not be progress: %#v", entries[0])
	}
	if entries[1].Kind != transcript.KindRuntimeOutput || !transcript.IsForwardProgress(entries[1]) {
		t.Fatalf("ordinary runtime output must be progress: %#v", entries[1])
	}
	if events[0].Kind != events[1].Kind {
		t.Fatal("test requires both source events to use the same raw kind")
	}
}
