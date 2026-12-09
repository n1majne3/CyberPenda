package runtime_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pentest/internal/runtime"
	"pentest/internal/task"
)

func TestPiSessionTailKeepsReasoningUnredacted(t *testing.T) {
	root := t.TempDir()
	sessionDir := filepath.Join(root, "sessions", "--task-workdir--")
	adapter := runtime.NewPiSessionTailAdapter(fakeInnerAdapter{}, runtime.PiSessionTailConfig{SessionDir: sessionDir})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	emitCalls, getEmits, _ := collectEmits(func(task.EventKind, task.EventPayload) {})
	go func() { _ = adapter.Run(ctx, "goal", emitCalls) }()

	sessionFile := filepath.Join(sessionDir, "2026-06-19T12-11-46-221Z_abc.jsonl")
	writeSessionLine(t, sessionFile, sessionHeaderLine(t, "sess-redaction", ""))
	writeSessionLine(t, sessionFile, `{"type":"message","message":{"role":"assistant","content":[{"type":"reasoning","reasoning":"use bearer secret-pi-token-123456"}]}}`)
	waitForCount(t, getEmits, 2, 2*time.Second)
	text, _ := getEmits()[1].payload["text"].(string)
	if !strings.Contains(text, "bearer secret-pi-token-123456") {
		t.Fatalf("Pi session tail rewrote LLM content: %q", text)
	}
}
