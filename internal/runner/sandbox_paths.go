package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func rejectSymlinksBelow(root, path string) error {
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil
	}
	current := root
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("inspect runtime workdir: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("runtime workdir contains a symbolic link below the task root: %q", current)
		}
	}
	return nil
}

func resolveExistingPathSymlinks(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

func namedVolumeSubpath(volumeRoot, candidate string) (string, bool) {
	relative, err := filepath.Rel(volumeRoot, candidate)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", false
	}
	return relative, true
}

func namedVolumeSubpathOption(program string) string {
	if kindFromCLIName(program) == EnginePodman {
		return "subpath"
	}
	return "volume-subpath"
}

func confinedReadOnlyTaskFile(taskRoot, relativePath string) (string, error) {
	clean := filepath.Clean(relativePath)
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || strings.Contains(relativePath, `\`) {
		return "", fmt.Errorf("read-only task file must stay under task root: %q", relativePath)
	}
	current := taskRoot
	for _, component := range strings.Split(clean, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return "", fmt.Errorf("inspect read-only task file %q: %w", relativePath, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("read-only task file contains a symbolic link: %q", relativePath)
		}
	}
	info, err := os.Stat(current)
	if err != nil {
		return "", fmt.Errorf("inspect read-only task file %q: %w", relativePath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("read-only task file is a directory: %q", relativePath)
	}
	return clean, nil
}

func confinedReadOnlyTaskDir(taskRoot, relativePath string) (string, string, error) {
	clean := filepath.Clean(relativePath)
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || strings.Contains(relativePath, `\`) {
		return "", "", fmt.Errorf("read-only task directory must stay under task root: %q", relativePath)
	}
	current := taskRoot
	for _, component := range strings.Split(clean, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return "", "", fmt.Errorf("inspect read-only task directory %q: %w", relativePath, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("read-only task directory contains a symbolic link: %q", relativePath)
		}
	}
	info, err := os.Stat(current)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("read-only task directory is not a directory: %q", relativePath)
	}
	return clean, current, nil
}

func appendUniquePath(paths []string, candidate string) []string {
	clean := filepath.Clean(candidate)
	for _, existing := range paths {
		if filepath.Clean(existing) == clean {
			return paths
		}
	}
	return append(paths, clean)
}
