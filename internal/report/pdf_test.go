package report

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDetectPDFRendererPrefersWeasyPrint(t *testing.T) {
	renderer, err := detectPDFRendererWith("", func(name string) (string, error) {
		return "/bin/" + name, nil
	})
	if err != nil {
		t.Fatalf("detectPDFRendererWith: %v", err)
	}
	external, ok := renderer.(*externalPDFRenderer)
	if !ok || external.kind != "weasyprint" {
		t.Fatalf("renderer = %#v", renderer)
	}
}

func TestDetectPDFRendererFallsBackToChromium(t *testing.T) {
	renderer, err := detectPDFRendererWith("", func(name string) (string, error) {
		if name == "chromium" {
			return "/bin/chromium", nil
		}
		return "", errors.New("missing")
	})
	if err != nil {
		t.Fatalf("detectPDFRendererWith: %v", err)
	}
	external := renderer.(*externalPDFRenderer)
	if external.kind != "chromium" || external.binary != "/bin/chromium" {
		t.Fatalf("renderer = %#v", external)
	}
}

func TestExternalPDFRendererUsesDirectArgv(t *testing.T) {
	var gotName string
	var gotArgs []string
	renderer := newExternalPDFRenderer("chromium", "/bin/chromium", func(_ context.Context, name string, args ...string) error {
		gotName = name
		gotArgs = append([]string(nil), args...)
		return nil
	})
	if err := renderer.Render(context.Background(), "/tmp/report.html", "/tmp/report.pdf"); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if gotName != "/bin/chromium" {
		t.Fatalf("command = %q", gotName)
	}
	for _, forbidden := range []string{"sh", "-c"} {
		if gotName == forbidden {
			t.Fatalf("shell command used: %q", gotName)
		}
	}
	if !reflect.DeepEqual(gotArgs[:2], []string{"--headless", "--disable-gpu"}) {
		t.Fatalf("args = %#v", gotArgs)
	}
	for _, arg := range gotArgs {
		if arg == "--no-sandbox" || arg == "--disable-setuid-sandbox" {
			t.Fatalf("browser sandbox disabled: %#v", gotArgs)
		}
	}
}

func TestExternalPDFRendererIntegrationWhenAvailable(t *testing.T) {
	renderer, err := DetectPDFRenderer()
	if err != nil {
		t.Skipf("no PDF renderer installed: %v", err)
	}
	dir := t.TempDir()
	input := dir + "/report.html"
	output := dir + "/report.pdf"
	if err := os.WriteFile(input, []byte("<!doctype html><html><body><h1>Report</h1></body></html>"), 0o600); err != nil {
		t.Fatalf("write html: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := renderer.Render(ctx, input, output); err != nil {
		if external, ok := renderer.(*externalPDFRenderer); ok && external.kind != "weasyprint" && strings.Contains(err.Error(), "No usable sandbox") {
			t.Skipf("browser sandbox unavailable in test environment: %v", err)
		}
		t.Fatalf("render PDF with %s: %v", renderer.Name(), err)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read PDF: %v", err)
	}
	if len(raw) < 100 || string(raw[:4]) != "%PDF" {
		t.Fatalf("invalid PDF bytes: %d %.20q", len(raw), raw)
	}
}
