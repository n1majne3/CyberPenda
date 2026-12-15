package report

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pentest/internal/finding"
	"pentest/internal/project"
)

func (s *Service) renderNewSnapshot(ctx context.Context, found project.Project, origin finding.Origin, options RenderOptions, document Document, documentJSON []byte, hash string) (Snapshot, error) {
	generatedAt := s.now().UTC()
	html, err := RenderDocumentHTMLWithArtifactRoot(document, generatedAt, s.artifactRoot)
	if err != nil {
		return Snapshot{}, err
	}
	identityRaw := make([]byte, 16)
	if _, err := rand.Read(identityRaw); err != nil {
		return Snapshot{}, err
	}
	snapshotID := hex.EncodeToString(identityRaw)
	artifactDir := filepath.Join("reports", found.ID, snapshotID)
	absoluteDir := filepath.Join(s.artifactRoot, artifactDir)
	if err := os.MkdirAll(absoluteDir, 0o700); err != nil {
		return Snapshot{}, err
	}
	if err := writeArtifactFile(absoluteDir, "document.json", documentJSON); err != nil {
		return Snapshot{}, err
	}
	if err := writeArtifactFile(absoluteDir, "report.html", []byte(html)); err != nil {
		return Snapshot{}, err
	}
	status := SnapshotHTMLRendered
	rendererName := ""
	renderError := ""
	if options.PDF {
		if s.renderer == nil {
			status = SnapshotPDFUnavailable
			renderError = ErrPDFRendererUnavailable.Error() + ": install WeasyPrint and restart pentestd, or configure PENTEST_REPORT_PDF_RENDERER"
		} else {
			rendererName = s.renderer.Name()
			renderCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			err = s.renderer.Render(renderCtx, filepath.Join(absoluteDir, "report.html"), filepath.Join(absoluteDir, "report.pdf"))
			cancel()
			if err == nil {
				status = SnapshotPDFRendered
			} else if errors.Is(err, ErrPDFRendererUnavailable) {
				status = SnapshotPDFUnavailable
				renderError = err.Error()
			} else {
				status = SnapshotPDFFailed
				renderError = err.Error()
			}
		}
	}
	snapshot := Snapshot{
		ID: snapshotID, ProjectID: found.ID, DocumentSHA256: hash, Status: status, Renderer: rendererName,
		Error: renderError, ArtifactDir: artifactDir, CreatedByKind: string(origin.Kind), CreatedByActorID: origin.ActorID,
		CreatedTaskID: origin.TaskID, CreatedContinuationID: origin.ContinuationID, CreatedAt: generatedAt,
	}
	if err := s.insertSnapshot(ctx, &snapshot); err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}

func writeArtifactFile(dir, name string, raw []byte) error {
	temporary, err := os.CreateTemp(dir, ".write-*")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer func() { _ = os.Remove(temporaryName) }()
	if _, err := temporary.Write(raw); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Chmod(temporaryName, 0o600); err != nil {
		return err
	}
	return os.Rename(temporaryName, filepath.Join(dir, name))
}

func (s *Service) ReadSnapshotArtifact(ctx context.Context, projectID, snapshotID, name string) ([]byte, string, error) {
	if name != "document.json" && name != "report.html" && name != "report.pdf" {
		return nil, "", fmt.Errorf("unknown Report snapshot artifact")
	}
	snapshot, err := s.GetSnapshot(ctx, projectID, snapshotID)
	if err != nil {
		return nil, "", err
	}
	path := filepath.Join(s.artifactRoot, snapshot.ArtifactDir, name)
	cleanRoot := filepath.Clean(s.artifactRoot)
	cleanPath := filepath.Clean(path)
	relative, relErr := filepath.Rel(cleanRoot, cleanPath)
	if relErr != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return nil, "", fmt.Errorf("Report snapshot artifact escapes Artifact Root")
	}
	raw, err := os.ReadFile(cleanPath)
	return raw, snapshot.Status, err
}
