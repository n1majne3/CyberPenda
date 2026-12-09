package daemon

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"pentest/internal/timeline"
	"pentest/internal/transcript"
)

const (
	historyWindowMaxItems    = 200
	historyWindowMaxBytes    = 256 << 10
	historyPreviewChars      = 4000
	historyPreviewMapEntries = 200
	historyPreviewKeyChars   = 512
	historyEventQueryLimit   = historyWindowMaxItems * 4
)

type historyRequest struct {
	afterSet  bool
	after     int
	beforeSet bool
	before    int
}

func parseHistoryRequest(request *http.Request) historyRequest {
	var req historyRequest
	if raw := strings.TrimSpace(request.URL.Query().Get("after")); raw != "" {
		if cursor, err := strconv.Atoi(raw); err == nil && cursor >= 0 {
			req.afterSet = true
			req.after = cursor
		}
	}
	if raw := strings.TrimSpace(request.URL.Query().Get("before")); raw != "" {
		if cursor, err := strconv.Atoi(raw); err == nil && cursor > 0 {
			req.beforeSet = true
			req.before = cursor
		}
	}
	return req
}

type historyPage[T any] struct {
	before   int
	items    []T
	cursor   int
	hasOlder bool
}

type timelineEventChunk struct {
	events     []timeline.Event
	cursor     int
	hasOlder   bool
	hasNewer   bool
	scanCursor int
}

func collectTimelineItems(req historyRequest, fetch func(historyRequest) (timelineEventChunk, error)) ([]timeline.Item, timelineEventChunk, error) {
	scanReq := req
	items := make([]timeline.Item, 0, historyWindowMaxItems)
	var result timelineEventChunk
	for {
		chunk, err := fetch(scanReq)
		if err != nil {
			return nil, timelineEventChunk{}, err
		}
		result = chunk
		projected := timeline.Build(chunk.events)
		if req.afterSet {
			items = append(items, projected...)
		} else {
			items = append(projected, items...)
		}

		if req.afterSet {
			if len(items) > 0 || !chunk.hasNewer || chunk.scanCursor <= scanReq.after {
				break
			}
			scanReq.afterSet = true
			scanReq.after = chunk.scanCursor
			continue
		}
		if len(items) >= historyWindowMaxItems || !chunk.hasOlder || len(chunk.events) == 0 {
			break
		}
		scanReq.beforeSet = true
		scanReq.before = chunk.events[0].Seq
		scanReq.afterSet = false
	}
	return items, result, nil
}

func initialHistoryPage[T any](items []T, seqOf func(T) int, bounded func(T) (T, int)) historyPage[T] {
	cursor := 0
	for _, item := range items {
		if itemSeq := seqOf(item); itemSeq > cursor {
			cursor = itemSeq
		}
	}
	if len(items) == 0 {
		return historyPage[T]{items: []T{}, cursor: cursor}
	}
	newest := boundedNewest(items, len(items), seqOf, bounded)
	return historyPage[T]{
		items:    reversed(newest),
		cursor:   cursor,
		hasOlder: len(newest) < len(items),
	}
}

func olderHistoryPage[T any](items []T, before int, seqOf func(T) int, bounded func(T) (T, int)) historyPage[T] {
	cursor := 0
	for _, item := range items {
		if itemSeq := seqOf(item); itemSeq > cursor {
			cursor = itemSeq
		}
	}
	limit := len(items)
	for limit > 0 && seqOf(items[limit-1]) >= before {
		limit--
	}
	newest := boundedNewest(items[:limit], limit, seqOf, bounded)
	return historyPage[T]{
		items:    reversed(newest),
		cursor:   cursor,
		hasOlder: len(newest) < limit,
	}
}

func boundedNewest[T any](items []T, limit int, seqOf func(T) int, bounded func(T) (T, int)) []T {
	if limit == 0 {
		return nil
	}
	selected := make([]T, 0, min(limit, historyWindowMaxItems)+1)
	totalBytes := 0
	for index := limit - 1; index >= 0; index-- {
		if len(selected) >= historyWindowMaxItems {
			break
		}
		item, size := bounded(items[index])
		if totalBytes+size > historyWindowMaxBytes && len(selected) > 0 {
			break
		}
		selected = append(selected, item)
		totalBytes += size
	}
	if len(selected) > 0 {
		groupSeq := seqOf(selected[len(selected)-1])
		for index := limit - 1 - len(selected); index >= 0; index-- {
			if seqOf(items[index]) != groupSeq {
				break
			}
			item, _ := bounded(items[index])
			selected = append(selected, item)
		}
	}
	return selected
}

func reversed[T any](items []T) []T {
	out := make([]T, len(items))
	for index := range items {
		out[len(items)-1-index] = items[index]
	}
	return out
}

func historyResponseFor[T any](items []T, req historyRequest, seqOf func(T) int, bounded func(T) (T, int)) historyPage[T] {
	if req.beforeSet {
		return olderHistoryPage(items, req.before, seqOf, bounded)
	}
	if req.afterSet {
		delta, cursor := projectionDelta(items, req.after, seqOf)
		return historyPage[T]{items: delta, cursor: cursor}
	}
	return initialHistoryPage(items, seqOf, bounded)
}

func projectionDelta[T any](items []T, after int, seq func(T) int) ([]T, int) {
	cursor := after
	delta := make([]T, 0, len(items))
	for _, item := range items {
		if itemSeq := seq(item); itemSeq > cursor {
			cursor = itemSeq
		}
		if seq(item) > after {
			delta = append(delta, item)
		}
	}
	return delta, cursor
}

func boundedTimelineItem(item timeline.Item, detailBase string) (timeline.Item, int) {
	raw, err := json.Marshal(item)
	if err != nil || len(raw) <= historyWindowMaxBytes {
		return item, len(raw)
	}
	preview := item
	preview.Content = truncateField(preview.Content)
	preview.Output = truncateField(preview.Output)
	preview.Input = truncateMap(preview.Input)
	preview.Truncated = true
	detailID := item.ID
	if detailID == "" {
		detailID = strconv.Itoa(item.Seq)
	}
	preview.Detail = fmt.Sprintf("%s/%s", detailBase, url.PathEscape(detailID))
	sized, _ := json.Marshal(preview)
	return preview, len(sized)
}

func boundedTranscriptEntry(entry transcript.Entry, detailBase string) (transcript.Entry, int) {
	raw, err := json.Marshal(entry)
	if err != nil || len(raw) <= historyWindowMaxBytes {
		return entry, len(raw)
	}
	preview := entry
	preview.Text = truncateField(preview.Text)
	preview.Details = truncateMap(preview.Details)
	preview.Truncated = true
	preview.Detail = fmt.Sprintf("%s/%s", detailBase, entry.ID)
	sized, _ := json.Marshal(preview)
	return preview, len(sized)
}

func truncateField(text string) string {
	if len(text) <= historyPreviewChars {
		return text
	}
	return text[:historyPreviewChars] + "\n… (truncated)"
}

func truncateKey(key string) string {
	if len(key) <= historyPreviewKeyChars {
		return key
	}
	return key[:historyPreviewKeyChars] + "…"
}

func truncateMap(values map[string]any) map[string]any {
	if len(values) == 0 {
		return values
	}
	out := make(map[string]any, min(len(values), historyPreviewMapEntries))
	kept := 0
	for key, value := range values {
		if kept >= historyPreviewMapEntries {
			break
		}
		out[truncateKey(key)] = truncateValue(value)
		kept++
	}
	return out
}

func truncateSlice(values []any) []any {
	out := make([]any, 0, min(len(values), historyPreviewMapEntries))
	for _, value := range values {
		if len(out) >= historyPreviewMapEntries {
			break
		}
		out = append(out, truncateValue(value))
	}
	return out
}

func truncateValue(value any) any {
	switch typed := value.(type) {
	case string:
		return truncateField(typed)
	case map[string]any:
		return truncateMap(typed)
	case []any:
		return truncateSlice(typed)
	default:
		return typed
	}
}
