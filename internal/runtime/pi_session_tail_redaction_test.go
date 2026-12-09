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

func TestPiSessionTailRedactsConfiguredExactSecrets(t *testing.T) {
	root := t.TempDir()
	sessionDir := filepath.Join(root, "sessions", "--task-workdir--")
	secret := "opaque-custom-credential-value"
	adapter := runtime.NewPiSessionTailAdapter(fakeInnerAdapter{}, runtime.PiSessionTailConfig{
		SessionDir: sessionDir, SecretValues: []string{secret},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	emitCalls, getEmits, _ := collectEmits(func(task.EventKind, task.EventPayload) {})
	go func() { _ = adapter.Run(ctx, "goal", emitCalls) }()

	sessionFile := filepath.Join(sessionDir, "2026-06-19T12-11-46-221Z_abc.jsonl")
	writeSessionLine(t, sessionFile, sessionHeaderLine(t, "sess-secret", ""))
	writeSessionLine(t, sessionFile, `{"type":"message","message":{"role":"toolResult","content":"token `+secret+`"}}`)
	waitForCount(t, getEmits, 2, 2*time.Second)

	for _, event := range getEmits() {
		text, _ := event.payload["text"].(string)
		if strings.Contains(text, secret) {
			t.Fatalf("pi_session event leaked configured exact secret: %s", text)
		}
	}
}
