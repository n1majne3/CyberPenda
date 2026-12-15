package finding

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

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
