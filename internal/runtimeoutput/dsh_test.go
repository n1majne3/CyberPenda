package runtimeoutput_test

import (
	"testing"
	"time"

	"pentest/internal/runtimeoutput"
)

func parseDSHFixture(t *testing.T, update map[string]any, includeThinking bool) []runtimeoutput.Turn {
	t.Helper()
	record := map[string]any{
		"type": "dsh_acp_update", "session_id": "session-1", "turn_id": "turn-1", "update": update,
	}
	return runtimeoutput.ParseRecordWithMeta(record, runtimeoutput.RecordMeta{}, runtimeoutput.ParseOptions{IncludeThinking: includeThinking}, time.Unix(100, 0))
}

func TestParseDSHACPTextAndThinkingFixtures(t *testing.T) {
	textTurns := parseDSHFixture(t, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"messageId":     "message-1",
		"content":       map[string]any{"type": "text", "text": "final answer"},
	}, true)
	if len(textTurns) != 1 || textTurns[0].Kind != runtimeoutput.KindText || textTurns[0].Text != "final answer" {
		t.Fatalf("text turns = %#v", textTurns)
	}

	thinking := map[string]any{
		"sessionUpdate": "agent_thought_chunk",
		"messageId":     "message-1",
		"content":       map[string]any{"type": "text", "text": "private-looking reasoning"},
	}
	if got := parseDSHFixture(t, thinking, false); len(got) != 0 {
		t.Fatalf("thinking should be opt-in, got %#v", got)
	}
	got := parseDSHFixture(t, thinking, true)
	if len(got) != 1 || got[0].Kind != runtimeoutput.KindReasoning || got[0].Text != "private-looking reasoning" || got[0].LifecyclePhase != runtimeoutput.ReasoningPhaseCompleted {
		t.Fatalf("thinking turns = %#v", got)
	}
}

func TestParseDSHACPToolFixtures(t *testing.T) {
	use := parseDSHFixture(t, map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "call-1",
		"title":         "bash",
		"status":        "in_progress",
		"rawInput":      map[string]any{"command": "echo hello"},
	}, true)
	if len(use) != 1 || use[0].Kind != runtimeoutput.KindToolUse || use[0].Tool != "bash" || use[0].ToolCallID != "call-1" {
		t.Fatalf("tool use turns = %#v", use)
	}
	if use[0].Input["command"] != "echo hello" {
		t.Fatalf("tool input = %#v", use[0].Input)
	}

	result := parseDSHFixture(t, map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    "call-1",
		"status":        "completed",
		"content": []any{
			map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "hello"}},
		},
	}, true)
	if len(result) != 1 || result[0].Kind != runtimeoutput.KindToolResult || result[0].Output != "hello" || result[0].ToolCallID != "call-1" {
		t.Fatalf("tool result turns = %#v", result)
	}

	failed := parseDSHFixture(t, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "call-2", "status": "failed",
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "denied"}}},
	}, true)
	if len(failed) != 1 || failed[0].Details["isError"] != true {
		t.Fatalf("failed tool result turns = %#v", failed)
	}
}

func TestParseDSHACPIgnoresUsageAndPlanUpdates(t *testing.T) {
	for _, kind := range []string{"usage_update", "plan"} {
		if got := parseDSHFixture(t, map[string]any{"sessionUpdate": kind}, true); len(got) != 0 {
			t.Fatalf("%s should not become transcript content: %#v", kind, got)
		}
	}
}

func TestParseDSHHeadlessJSONFixtures(t *testing.T) {
	created := time.Unix(100, 0)
	text := runtimeoutput.ParseRecordWithMeta(map[string]any{"type": "text", "text": "answer"}, runtimeoutput.RecordMeta{}, runtimeoutput.ParseOptions{}, created)
	if len(text) != 1 || text[0].Kind != runtimeoutput.KindText || text[0].Text != "answer" {
		t.Fatalf("headless text = %#v", text)
	}
	thinking := runtimeoutput.ParseRecordWithMeta(map[string]any{"type": "thinking", "text": "think"}, runtimeoutput.RecordMeta{}, runtimeoutput.ParseOptions{IncludeThinking: true}, created)
	if len(thinking) != 1 || thinking[0].Kind != runtimeoutput.KindReasoning || thinking[0].LifecyclePhase != runtimeoutput.ReasoningPhaseCompleted {
		t.Fatalf("headless thinking = %#v", thinking)
	}
	use := runtimeoutput.ParseRecordWithMeta(map[string]any{"type": "tool_call", "callId": "c1", "tool": "bash", "input": map[string]any{"command": "echo ok"}}, runtimeoutput.RecordMeta{}, runtimeoutput.ParseOptions{}, created)
	if len(use) != 1 || use[0].Kind != runtimeoutput.KindToolUse || use[0].Tool != "bash" || use[0].ToolCallID != "c1" || use[0].Input["command"] != "echo ok" {
		t.Fatalf("headless tool call = %#v", use)
	}
	result := runtimeoutput.ParseRecordWithMeta(map[string]any{"type": "tool_result", "callId": "c1", "status": "error", "result": "boom"}, runtimeoutput.RecordMeta{}, runtimeoutput.ParseOptions{}, created)
	if len(result) != 1 || result[0].Kind != runtimeoutput.KindToolResult || result[0].ToolCallID != "c1" || result[0].Output != "boom" {
		t.Fatalf("headless tool result = %#v", result)
	}
}
