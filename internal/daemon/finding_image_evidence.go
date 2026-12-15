package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"pentest/internal/finding"
)

const (
	maxFindingImageBytes        = 8 << 20
	maxFindingImageRequestBytes = maxFindingImageBytes + (1 << 20)
)

var errInvalidFindingImage = errors.New("invalid Finding image evidence")

type findingImageUpload struct {
	data        []byte
	mediaType   string
	extension   string
	summary     string
	evidenceID  string
	capturedAt  string
	contentHash string
}

func parseFindingImageUpload(response http.ResponseWriter, request *http.Request) (findingImageUpload, error) {
	request.Body = http.MaxBytesReader(response, request.Body, maxFindingImageRequestBytes)
	if err := request.ParseMultipartForm(8 << 20); err != nil {
		return findingImageUpload{}, fmt.Errorf("%w: multipart image upload is required", errInvalidFindingImage)
	}
	file, _, err := request.FormFile("file")
	if err != nil {
		return findingImageUpload{}, fmt.Errorf("%w: file part is required", errInvalidFindingImage)
	}
	defer func() { _ = file.Close() }()
	raw, err := io.ReadAll(io.LimitReader(file, maxFindingImageBytes+1))
	if err != nil {
		return findingImageUpload{}, err
	}
	if len(raw) == 0 || len(raw) > maxFindingImageBytes {
		return findingImageUpload{}, fmt.Errorf("%w: image must be between 1 byte and 8 MiB", errInvalidFindingImage)
	}
	mediaType, extension, ok := findingImageMediaType(raw)
	if !ok {
		return findingImageUpload{}, fmt.Errorf("%w: image must be PNG, JPEG, GIF, or WebP", errInvalidFindingImage)
	}
	sum := sha256.Sum256(raw)
	return findingImageUpload{
		data: raw, mediaType: mediaType, extension: extension,
		summary:     strings.TrimSpace(request.FormValue("summary")),
		evidenceID:  strings.TrimSpace(request.FormValue("evidence_id")),
		capturedAt:  strings.TrimSpace(request.FormValue("captured_at")),
		contentHash: hex.EncodeToString(sum[:]),
	}, nil
}

func findingImageMediaType(raw []byte) (string, string, bool) {
	switch http.DetectContentType(raw) {
	case "image/png":
		return "image/png", ".png", true
	case "image/jpeg":
		return "image/jpeg", ".jpg", true
	case "image/gif":
		return "image/gif", ".gif", true
	case "image/webp":
		return "image/webp", ".webp", true
	default:
		return "", "", false
	}
}

func (server *Server) attachFindingImageEvidence(ctx context.Context, projectID, findingID string, upload findingImageUpload, origin finding.Origin) (finding.Finding, error) {
	artifactRef, err := server.writeFindingImageArtifact(projectID, findingID, upload)
	if err != nil {
		return finding.Finding{}, err
	}
	summary := upload.summary
	if summary == "" {
		summary = "Browser screenshot"
	}
	evidenceID := upload.evidenceID
	if evidenceID == "" {
		evidenceID = "image-" + upload.contentHash[:16]
	}
	input := finding.EvidenceInput{
		ID: evidenceID, ArtifactType: "browser_screenshot", Summary: summary,
		MediaType: upload.mediaType, ArtifactRef: artifactRef, SHA256: upload.contentHash,
		Size: int64(len(upload.data)), CapturedAt: upload.capturedAt,
	}
	updated, err := server.findings.AppendEvidence(ctx, projectID, findingID, input, origin)
	if err != nil {
		return finding.Finding{}, err
	}
	return updated, nil
}

func (server *Server) writeFindingImageArtifact(projectID, findingID string, upload findingImageUpload) (string, error) {
	relative := path.Join("findings", projectID, findingID, upload.contentHash+upload.extension)
	absolute, err := finding.ManagedArtifactPath(server.artifactRoot, relative)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
		return "", err
	}
	if existing, err := os.ReadFile(absolute); err == nil {
		sum := sha256.Sum256(existing)
		if hex.EncodeToString(sum[:]) != upload.contentHash {
			return "", fmt.Errorf("managed Finding image artifact content mismatch")
		}
		return filepath.ToSlash(relative), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	temporary, err := os.CreateTemp(filepath.Dir(absolute), ".finding-image-*")
	if err != nil {
		return "", err
	}
	temporaryName := temporary.Name()
	defer func() { _ = os.Remove(temporaryName) }()
	if _, err := temporary.Write(upload.data); err != nil {
		_ = temporary.Close()
		return "", err
	}
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return "", err
	}
	if err := temporary.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(temporaryName, absolute); err != nil {
		return "", err
	}
	return filepath.ToSlash(relative), nil
}

func (server *Server) readFindingImageArtifact(ctx context.Context, projectID, findingID, evidenceID string) ([]byte, string, error) {
	item, err := server.findings.Get(ctx, projectID, findingID)
	if err != nil {
		return nil, "", err
	}
	for _, evidence := range item.Evidence {
		if evidence.ID != evidenceID {
			continue
		}
		if evidence.MediaType != "image/png" && evidence.MediaType != "image/jpeg" && evidence.MediaType != "image/gif" && evidence.MediaType != "image/webp" {
			return nil, "", fmt.Errorf("Finding artifact is not image evidence")
		}
		artifactPath, err := finding.ManagedArtifactPath(server.artifactRoot, evidence.ArtifactRef)
		if err != nil {
			return nil, "", err
		}
		raw, err := os.ReadFile(artifactPath)
		if err != nil {
			return nil, "", err
		}
		mediaType, _, ok := findingImageMediaType(raw)
		if !ok || mediaType != evidence.MediaType {
			return nil, "", fmt.Errorf("Finding image artifact media type mismatch")
		}
		sum := sha256.Sum256(raw)
		if evidence.SHA256 == "" || hex.EncodeToString(sum[:]) != evidence.SHA256 {
			return nil, "", fmt.Errorf("Finding image artifact digest mismatch")
		}
		return raw, mediaType, nil
	}
	return nil, "", finding.ErrNotFound
}

func writeFindingImageError(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errInvalidFindingImage):
		writeError(response, http.StatusBadRequest, err.Error())
	case errors.Is(err, finding.ErrNotFound):
		writeError(response, http.StatusNotFound, err.Error())
	case errors.Is(err, finding.ErrInvalidInput), errors.Is(err, finding.ErrTrustedOrigin), errors.Is(err, finding.ErrImmutableEvidence), errors.Is(err, finding.ErrInvalidProjectKind):
		writeError(response, http.StatusBadRequest, err.Error())
	case errors.Is(err, os.ErrNotExist):
		writeError(response, http.StatusNotFound, "Finding image artifact is missing")
	default:
		writeError(response, http.StatusInternalServerError, "Finding image evidence operation failed")
	}
}

func (server *Server) attachFindingImageHTTP(response http.ResponseWriter, request *http.Request, projectID, findingID string, origin finding.Origin) {
	upload, err := parseFindingImageUpload(response, request)
	if err == nil {
		var updated finding.Finding
		updated, err = server.attachFindingImageEvidence(request.Context(), projectID, findingID, upload, origin)
		if err == nil {
			writeJSON(response, http.StatusCreated, updated)
			return
		}
	}
	writeFindingImageError(response, err)
}

func (server *Server) serveFindingImageHTTP(response http.ResponseWriter, request *http.Request, projectID, findingID, evidenceID string) {
	raw, mediaType, err := server.readFindingImageArtifact(request.Context(), projectID, findingID, evidenceID)
	if err != nil {
		writeFindingImageError(response, err)
		return
	}
	response.Header().Set("Content-Type", mediaType)
	response.Header().Set("X-Content-Type-Options", "nosniff")
	response.Header().Set("Cache-Control", "private, max-age=3600")
	response.WriteHeader(http.StatusOK)
	_, _ = response.Write(raw)
}

func (server *Server) handleOperatorAttachFindingImage(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	server.attachFindingImageHTTP(response, request, projectID, request.PathValue("finding_id"), operatorFindingOrigin(request))
}

func (server *Server) handleOperatorGetFindingImageArtifact(response http.ResponseWriter, request *http.Request) {
	projectID := request.PathValue("id")
	if !server.requireProject(response, projectID) {
		return
	}
	server.serveFindingImageHTTP(response, request, projectID, request.PathValue("finding_id"), request.PathValue("evidence_id"))
}

func (server *Server) handleAttachFindingImageV2(response http.ResponseWriter, request *http.Request) {
	principal, origin, ok := server.authenticateFindingV2(response, request)
	if !ok || !requireFindingV2WriteAccess(response, principal) {
		return
	}
	server.attachFindingImageHTTP(response, request, principal.projectID, request.PathValue("finding_id"), origin)
}

func (server *Server) handleGetFindingImageArtifactV2(response http.ResponseWriter, request *http.Request) {
	principal, _, ok := server.authenticateFindingV2(response, request)
	if !ok {
		return
	}
	server.serveFindingImageHTTP(response, request, principal.projectID, request.PathValue("finding_id"), request.PathValue("evidence_id"))
}
