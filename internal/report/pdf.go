package report

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
)

var ErrPDFRendererUnavailable = errors.New("Report PDF renderer unavailable")

type PDFRenderer interface {
	Name() string
	Render(ctx context.Context, inputHTML, outputPDF string) error
}

type pdfCommandRunner func(ctx context.Context, name string, args ...string) error

type externalPDFRenderer struct {
	kind   string
	binary string
	run    pdfCommandRunner
}

func (renderer *externalPDFRenderer) Name() string {
	return renderer.kind
}

func (renderer *externalPDFRenderer) Render(ctx context.Context, inputHTML, outputPDF string) error {
	if renderer.kind == "weasyprint" {
		return renderer.run(ctx, renderer.binary, inputHTML, outputPDF)
	}
	absolute, err := filepath.Abs(inputHTML)
	if err != nil {
		return err
	}
	target := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}
	args := []string{
		"--headless", "--disable-gpu", "--no-sandbox", "--disable-dev-shm-usage",
		"--no-pdf-header-footer", "--print-to-pdf=" + outputPDF, target.String(),
	}
	return renderer.run(ctx, renderer.binary, args...)
}

func newExternalPDFRenderer(kind, binary string, run pdfCommandRunner) *externalPDFRenderer {
	return &externalPDFRenderer{kind: kind, binary: binary, run: run}
}

func DetectPDFRenderer() (PDFRenderer, error) {
	return detectPDFRendererWith("", exec.LookPath)
}

func DetectPDFRendererWithBinary(configured string) (PDFRenderer, error) {
	return detectPDFRendererWith(configured, exec.LookPath)
}

func detectPDFRendererWith(configured string, lookPath func(string) (string, error)) (PDFRenderer, error) {
	runner := func(ctx context.Context, name string, args ...string) error {
		command := exec.CommandContext(ctx, name, args...)
		output, err := command.CombinedOutput()
		if err != nil {
			return fmt.Errorf("run Report PDF renderer: %w: %s", err, strings.TrimSpace(string(output)))
		}
		return nil
	}
	if strings.TrimSpace(configured) != "" {
		binary, err := lookPath(configured)
		if err != nil {
			return nil, fmt.Errorf("%w: configured renderer %q not found", ErrPDFRendererUnavailable, configured)
		}
		kind := "chromium"
		if strings.Contains(strings.ToLower(filepath.Base(binary)), "weasyprint") {
			kind = "weasyprint"
		}
		return newExternalPDFRenderer(kind, binary, runner), nil
	}
	if binary, err := lookPath("weasyprint"); err == nil {
		return newExternalPDFRenderer("weasyprint", binary, runner), nil
	}
	for _, candidate := range []string{"chromium", "chromium-browser", "google-chrome", "chrome", "msedge"} {
		if binary, err := lookPath(candidate); err == nil {
			return newExternalPDFRenderer("chromium", binary, runner), nil
		}
	}
	return nil, ErrPDFRendererUnavailable
}
