package adapters_test

import (
	"encoding/json"
	"strings"
	"testing"

	"pentest/internal/adapters"
)

func TestRedactSecretsFromEventPayload(t *testing.T) {
	payload := map[string]any{
		"text":  "using key sk-1234567890abcdef for OPENAI_API_KEY",
		"token": "Bearer abcDEFghiJKL",
		"safe":  "model gpt-5",
		"args":  []string{"--api-key", "sk-1234567890abcdef"},
		"env":   map[string]string{"OPENAI_API_KEY": "sk-1234567890abcdef"},
	}

	redacted := adapters.Redact(payload)

	text, _ := redacted["text"].(string)
	if strings.Contains(text, "sk-1234567890abcdef") {
		t.Fatalf("expected api key redacted, got %q", text)
	}
	if !strings.Contains(text, "OPENAI_API_KEY") {
		t.Fatalf("expected env var name retained, got %q", text)
	}
	token, _ := redacted["token"].(string)
	if strings.Contains(token, "abcDEFghiJKL") {
		t.Fatalf("expected bearer token redacted, got %q", token)
	}
	safe, _ := redacted["safe"].(string)
	if safe != "model gpt-5" {
		t.Fatalf("expected safe content untouched, got %q", safe)
	}
	args, _ := redacted["args"].([]string)
	if len(args) != 2 || strings.Contains(args[1], "sk-1234567890abcdef") {
		t.Fatalf("expected string slice secret redacted, got %#v", args)
	}
	env, _ := redacted["env"].(map[string]string)
	if strings.Contains(env["OPENAI_API_KEY"], "sk-1234567890abcdef") {
		t.Fatalf("expected env map secret redacted, got %#v", env)
	}
}

func TestRedactorMasksKnownSecretWithoutRecognizedPrefix(t *testing.T) {
	const opaque = "correct-horse-battery-staple-42"
	payload := map[string]any{
		"text": "the token is " + opaque + " right now",
		"args": []string{"--token", opaque},
		"env":  map[string]string{"CUSTOM_TOKEN": opaque},
	}

	shapeOnly := adapters.Redact(payload)
	if shapeText, _ := shapeOnly["text"].(string); !strings.Contains(shapeText, opaque) {
		t.Fatalf("test premise broken: shape redaction already caught %q -> %q", opaque, shapeText)
	}

	redacted := adapters.NewRedactor([]string{opaque}).Redact(payload)

	text, _ := redacted["text"].(string)
	if strings.Contains(text, opaque) {
		t.Fatalf("expected opaque secret redacted by value, got %q", text)
	}
	args, _ := redacted["args"].([]string)
	if len(args) != 2 || strings.Contains(args[1], opaque) {
		t.Fatalf("expected slice secret redacted by value, got %#v", args)
	}
	env, _ := redacted["env"].(map[string]string)
	if strings.Contains(env["CUSTOM_TOKEN"], opaque) {
		t.Fatalf("expected env secret redacted by value, got %#v", env)
	}
}

func TestRedactorIgnoresTriviallyShortSecrets(t *testing.T) {
	redacted := adapters.NewRedactor([]string{"x"}).Redact(map[string]any{"text": "x marks the spot"})
	text, _ := redacted["text"].(string)
	if text != "x marks the spot" {
		t.Fatalf("expected trivially short secret ignored, got %q", text)
	}
}

func TestRedactStringMasksSecretShapesInPlainDiagnostics(t *testing.T) {
	redactor := adapters.NewRedactor([]string{"opaque-runtime-token-value"})

	redacted := redactor.RedactString("bridge failed: ANTHROPIC_API_KEY=sk-ant-api03-abcdef123456789012345678 and opaque-runtime-token-value rejected")

	if strings.Contains(redacted, "sk-ant-api03-abcdef123456789012345678") {
		t.Fatalf("expected API key shape redacted, got %q", redacted)
	}
	if strings.Contains(redacted, "opaque-runtime-token-value") {
		t.Fatalf("expected known opaque secret redacted, got %q", redacted)
	}
	if !strings.Contains(redacted, "ANTHROPIC_API_KEY=") {
		t.Fatalf("expected variable name retained for context, got %q", redacted)
	}
	if !strings.Contains(redacted, "bridge failed") {
		t.Fatalf("expected ordinary diagnostics retained, got %q", redacted)
	}
}
func TestRedactorMasksJSONEscapedKnownSecret(t *testing.T) {
	secret := "opaque-secret-<with>-and-quote-\""
	encoded, err := json.Marshal(secret)
	if err != nil {
		t.Fatal(err)
	}
	escaped := string(encoded[1 : len(encoded)-1])
	payload := map[string]any{"text": `{"nested":"` + escaped + `"}`}
	redacted := adapters.NewRedactor([]string{secret}).RedactKnownSecrets(payload)
	text, _ := redacted["text"].(string)
	if strings.Contains(text, escaped) || !strings.Contains(text, "[REDACTED]") {
		t.Fatalf("json escaped secret redaction = %q", text)
	}
}

func TestExactRedactorMasksShortKnownSecret(t *testing.T) {
	redacted := adapters.NewExactRedactor([]string{"x"}).RedactKnownSecrets(map[string]any{"text": "x marks the spot"})
	text, _ := redacted["text"].(string)
	if !strings.Contains(text, "[REDACTED]") {
		t.Fatalf("expected exact short secret redacted, got %q", text)
	}
}
