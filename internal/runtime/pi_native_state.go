package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const PiNativeRecoveryStateSchema = "pi-native-recovery/v1"

type PiCompactionCoordinate struct {
	EntryID          string `json:"entry_id,omitempty"`
	FirstKeptEntryID string `json:"first_kept_entry_id,omitempty"`
	TokensBefore     int    `json:"tokens_before,omitempty"`
}

type PiInterruptedToolCall struct {
	ToolCallID    string `json:"tool_call_id"`
	ToolName      string `json:"tool_name"`
	ActionPreview string `json:"action_preview,omitempty"`
	EntryID       string `json:"entry_id,omitempty"`
}

type PiNativeRecoveryState struct {
	Schema               string                  `json:"schema"`
	SessionID            string                  `json:"session_id,omitempty"`
	LeafEntryID          string                  `json:"leaf_entry_id,omitempty"`
	EntriesCursor        string                  `json:"entries_cursor,omitempty"`
	EntryCount           int                     `json:"entry_count"`
	TreeRootCount        int                     `json:"tree_root_count"`
	Compaction           *PiCompactionCoordinate `json:"compaction,omitempty"`
	InterruptedToolCalls []PiInterruptedToolCall `json:"interrupted_tool_calls,omitempty"`
	CapturedAt           time.Time               `json:"captured_at"`
}

type ProviderSessionNativeRecoveryReporter interface {
	NativeRecoveryState(context.Context) (PiNativeRecoveryState, error)
}

type providerSessionResponseDiscarder interface {
	DiscardResponse(string)
}

func discardProviderSessionResponse(transport ProviderSessionTransport, id string) {
	if discarder, ok := transport.(providerSessionResponseDiscarder); ok {
		discarder.DiscardResponse(id)
	}
}

type piNativeEntry struct {
	Type         string `json:"type"`
	ID           string `json:"id"`
	ParentID     string `json:"parentId"`
	FirstKept    string `json:"firstKeptEntryId"`
	TokensBefore int    `json:"tokensBefore"`
	Message      struct {
		Role       string          `json:"role"`
		ToolCallID string          `json:"toolCallId"`
		Content    json.RawMessage `json:"content"`
	} `json:"message"`
}

type piToolCallBlock struct {
	Type      string         `json:"type"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

func (s *PiProviderSession) NativeRecoveryState(ctx context.Context) (PiNativeRecoveryState, error) {
	if s == nil || s.transport == nil {
		return PiNativeRecoveryState{}, fmt.Errorf("pi provider session transport is required")
	}
	s.nativeRecoveryMu.Lock()
	defer s.nativeRecoveryMu.Unlock()
	s.nativeRecoverySeq++
	sequence := s.nativeRecoverySeq
	entriesID := fmt.Sprintf("native-recovery:%d:entries", sequence)
	entriesResponse, err := s.transport.Send(ctx, SandboxBridgeRequest{ID: entriesID, Method: "pi/get_entries", Params: json.RawMessage(`{}`)})
	discardProviderSessionResponse(s.transport, entriesID)
	if err != nil {
		return PiNativeRecoveryState{}, err
	}
	if len(entriesResponse.Error) > 0 && string(entriesResponse.Error) != "null" {
		return PiNativeRecoveryState{}, fmt.Errorf("pi get_entries failed")
	}
	treeID := fmt.Sprintf("native-recovery:%d:tree", sequence)
	treeResponse, err := s.transport.Send(ctx, SandboxBridgeRequest{ID: treeID, Method: "pi/get_tree", Params: json.RawMessage(`{}`)})
	discardProviderSessionResponse(s.transport, treeID)
	if err != nil {
		return PiNativeRecoveryState{}, err
	}
	if len(treeResponse.Error) > 0 && string(treeResponse.Error) != "null" {
		return PiNativeRecoveryState{}, fmt.Errorf("pi get_tree failed")
	}

	var entriesEnvelope struct {
		Data struct {
			Entries []piNativeEntry `json:"entries"`
			LeafID  string          `json:"leafId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(entriesResponse.Result, &entriesEnvelope); err != nil {
		return PiNativeRecoveryState{}, fmt.Errorf("decode pi entries: %w", err)
	}
	var treeEnvelope struct {
		Data struct {
			Tree   []any  `json:"tree"`
			LeafID string `json:"leafId"`
		} `json:"data"`
	}
	if err := json.Unmarshal(treeResponse.Result, &treeEnvelope); err != nil {
		return PiNativeRecoveryState{}, fmt.Errorf("decode pi tree: %w", err)
	}

	entries := entriesEnvelope.Data.Entries
	state := PiNativeRecoveryState{
		Schema: PiNativeRecoveryStateSchema, SessionID: s.SessionID(),
		LeafEntryID: firstNonEmpty(entriesEnvelope.Data.LeafID, treeEnvelope.Data.LeafID),
		EntryCount:  len(entries), TreeRootCount: len(treeEnvelope.Data.Tree), CapturedAt: time.Now().UTC(),
	}
	if len(entries) > 0 {
		state.EntriesCursor = entries[len(entries)-1].ID
	}
	activeEntries := piActiveEntryIDs(entries, state.LeafEntryID)
	results := map[string]bool{}
	calls := map[string]PiInterruptedToolCall{}
	callOrder := []string{}
	for _, entry := range entries {
		if len(activeEntries) > 0 && !activeEntries[entry.ID] {
			continue
		}
		if entry.Type == "compaction" {
			state.Compaction = &PiCompactionCoordinate{EntryID: entry.ID, FirstKeptEntryID: entry.FirstKept, TokensBefore: entry.TokensBefore}
		}
		if entry.Type != "message" {
			continue
		}
		switch entry.Message.Role {
		case "toolResult":
			if entry.Message.ToolCallID != "" {
				results[entry.Message.ToolCallID] = true
			}
		case "assistant":
			var blocks []piToolCallBlock
			if err := json.Unmarshal(entry.Message.Content, &blocks); err != nil {
				continue
			}
			for _, block := range blocks {
				if block.Type != "toolCall" || strings.TrimSpace(block.ID) == "" {
					continue
				}
				if _, ok := calls[block.ID]; !ok {
					callOrder = append(callOrder, block.ID)
				}
				calls[block.ID] = PiInterruptedToolCall{
					ToolCallID: block.ID, ToolName: block.Name,
					ActionPreview: piToolActionPreview(block.Name, block.Arguments), EntryID: entry.ID,
				}
			}
		}
	}
	for _, id := range callOrder {
		if results[id] {
			continue
		}
		call := calls[id]
		if call.ToolCallID != "" {
			state.InterruptedToolCalls = append(state.InterruptedToolCalls, call)
		}
	}
	return state, nil
}

func piActiveEntryIDs(entries []piNativeEntry, leafID string) map[string]bool {
	byID := make(map[string]piNativeEntry, len(entries))
	for _, entry := range entries {
		if entry.ID != "" {
			byID[entry.ID] = entry
		}
	}
	var reversePath []piNativeEntry
	seen := map[string]bool{}
	for current := strings.TrimSpace(leafID); current != ""; {
		entry, ok := byID[current]
		if !ok || seen[current] {
			break
		}
		seen[current] = true
		reversePath = append(reversePath, entry)
		current = strings.TrimSpace(entry.ParentID)
	}
	path := make([]piNativeEntry, 0, len(reversePath))
	for index := len(reversePath) - 1; index >= 0; index-- {
		path = append(path, reversePath[index])
	}
	cut := 0
	for index, entry := range path {
		if entry.Type != "compaction" {
			continue
		}
		cut = index
		for keptIndex, kept := range path {
			if kept.ID == entry.FirstKept && keptIndex <= index {
				cut = keptIndex
				break
			}
		}
	}
	if len(path) < 2 {
		return nil
	}
	active := map[string]bool{}
	for index, entry := range path {
		if index >= cut && entry.ID != "" {
			active[entry.ID] = true
		}
	}
	return active
}

func piToolActionPreview(name string, arguments map[string]any) string {
	if len(arguments) == 0 {
		return ""
	}
	for _, key := range []string{"command", "path", "file_path", "filePath", "query", "url"} {
		if value, ok := arguments[key].(string); ok && strings.TrimSpace(value) != "" {
			return boundPiActionPreview(key + ": " + strings.TrimSpace(value))
		}
	}
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return ""
	}
	return boundPiActionPreview(string(encoded))
}

func boundPiActionPreview(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	const limit = 240
	if len(text) <= limit {
		return text
	}
	return text[:limit-1] + "…"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

var _ ProviderSessionNativeRecoveryReporter = (*PiProviderSession)(nil)
