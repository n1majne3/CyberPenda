package finding

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

const (
	MaxManagedImageBytes  = 5 << 20
	MaxManagedImagePixels = 25_000_000
)

func ManagedImageType(raw []byte) (string, string, bool) {
	if len(raw) == 0 || len(raw) > MaxManagedImageBytes {
		return "", "", false
	}
	mediaType, extension, format := "", "", ""
	switch http.DetectContentType(raw) {
	case "image/png":
		mediaType, extension, format = "image/png", ".png", "png"
	case "image/jpeg":
		mediaType, extension, format = "image/jpeg", ".jpg", "jpeg"
	case "image/gif":
		mediaType, extension, format = "image/gif", ".gif", "gif"
	default:
		return "", "", false
	}
	config, decodedFormat, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || decodedFormat != format || config.Width <= 0 || config.Height <= 0 || config.Width > MaxManagedImagePixels/config.Height {
		return "", "", false
	}
	return mediaType, extension, true
}

func ManagedFindingArtifactPath(root, projectID, findingID, artifactRef string) (string, error) {
	prefix := path.Join("findings", projectID, findingID) + "/"
	if !strings.HasPrefix(artifactRef, prefix) {
		return "", fmt.Errorf("Finding artifact is outside its owning Finding")
	}
	return ManagedArtifactPath(root, artifactRef)
}

func ManagedArtifactPath(root, artifactRef string) (string, error) {
	if strings.TrimSpace(root) == "" || !strings.HasPrefix(artifactRef, "findings/") || strings.Contains(artifactRef, "\\") || strings.ContainsRune(artifactRef, 0) {
		return "", fmt.Errorf("Finding artifact is not managed image evidence")
	}
	if path.Clean(artifactRef) != artifactRef || strings.HasPrefix(artifactRef, "/") {
		return "", fmt.Errorf("Finding artifact path is invalid")
	}
	cleanRoot := filepath.Clean(root)
	cleanPath := filepath.Clean(filepath.Join(cleanRoot, filepath.FromSlash(artifactRef)))
	relative, err := filepath.Rel(cleanRoot, cleanPath)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return "", fmt.Errorf("Finding artifact escapes Artifact Root")
	}
	return cleanPath, nil
}
