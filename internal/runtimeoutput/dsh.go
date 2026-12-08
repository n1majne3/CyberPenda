package runtimeoutput

import (
	"strings"
	"time"
)

func parseDSHACPUpdate(record map[string]any, opts ParseOptions, createdAt time.Time) []Turn {
	update, ok := mapValue(record, "update")
	if !ok {
		return nil
	}
	switch strings.TrimSpace(stringValue(update, "sessionUpdate")) {
	case "agent_message_chunk":
		text := dshACPContentText(update["content"])
		if text == "" {
			return nil
		}
		return []Turn{{Kind: KindText, Role: roleAssistant, Text: text, ContentIndex: -1, CreatedAt: createdAt}}
	case "agent_thought_chunk":
		if !opts.IncludeThinking {
			return nil
		}
		text := dshACPContentText(update["content"])
		if text == "" {
			return nil
		}
		return []Turn{{
			Kind: KindReasoning, Role: roleAssistant, Text: stripANSI(text),
			ProviderItemID: firstText(update, "messageId", "message_id"), LifecyclePhase: ReasoningPhaseCompleted,
			ContentIndex: -1, CreatedAt: createdAt,
		}}
	case "tool_call":
		input := map[string]any{}
		details := map[string]any{}
		if raw, ok := update["rawInput"]; ok {
			details["rawInput"] = raw
			if typed, ok := raw.(map[string]any); ok {
				for key, value := range typed {
					input[key] = value
				}
			} else if text, ok := raw.(string); ok && text != "" {
				input["input"] = text
			}
		}
		if status := stringValue(update, "status"); status != "" {
			details["status"] = status
		}
		return []Turn{{
			Kind: KindToolUse, Role: roleAssistant, Tool: firstText(update, "title", "name"),
			ToolCallID: firstText(update, "toolCallId", "tool_call_id"), Input: nilIfEmpty(input), Details: nilIfEmpty(details),
			ContentIndex: -1, CreatedAt: createdAt,
		}}
	case "tool_call_update":
		output := dshACPToolResultText(update["content"])
		details := map[string]any{}
		if status := stringValue(update, "status"); status != "" {
			details["status"] = status
			if status == "failed" {
				details["isError"] = true
			}
		}
		return []Turn{{
			Kind: KindToolResult, Role: roleTool, Output: output,
			ToolCallID: firstText(update, "toolCallId", "tool_call_id"), Details: nilIfEmpty(details),
			ContentIndex: -1, CreatedAt: createdAt,
		}}
	default:
		return nil
	}
}

func dshACPContentText(value any) string {
	block, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	return firstText(block, "text", "content")
}

func dshACPToolResultText(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		wrapper, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if text := firstText(wrapper, "text"); text != "" {
			parts = append(parts, text)
			continue
		}
		if content, ok := wrapper["content"].(map[string]any); ok {
			if text := firstText(content, "text", "content"); text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, "\n")
}
