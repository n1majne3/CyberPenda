package runner

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"pentest/internal/runtimeprofile"
)

func BlackboardV2ProcessEnv(env map[string]string, layout Layout, sandbox bool) map[string]string {
	clean := make(map[string]string, len(env))
	for key, value := range env {
		switch key {
		case "PENTEST_MCP_URL", "PENTEST_AUTH_TOKEN",
			"PENTEST_DISABLE_TRUSTED_MCP":
			continue
		}
		if !sandbox && strings.HasPrefix(value, layout.TaskRoot+string(filepath.Separator)) {
			relative, err := filepath.Rel(layout.Workdir, value)
			if err == nil {
				value = filepath.ToSlash(relative)
			}
		}
		clean[key] = value
	}
	if !sandbox {
		clean["PWD"] = "."
	}
	return clean
}

func BlackboardV2SupportsProvider(provider runtimeprofile.Provider) bool {
	switch provider {
	case runtimeprofile.ProviderFake, runtimeprofile.ProviderCodex, runtimeprofile.ProviderClaudeCode, runtimeprofile.ProviderPi, runtimeprofile.ProviderDSH:
		return true
	default:
		return false
	}
}

func writeRootFileAtomically(root *os.Root, name string, data []byte) error {
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\\`) {
		return fmt.Errorf("unsafe task-local filename")
	}
	var token [16]byte
	if _, err := io.ReadFull(rand.Reader, token[:]); err != nil {
		return err
	}
	tempName := ".projection-" + hex.EncodeToString(token[:]) + ".tmp"
	temp, err := root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		_ = temp.Close()
		if cleanup {
			_ = root.Remove(tempName)
		}
	}()
	if _, err := temp.Write(data); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := root.Rename(tempName, name); err != nil {
		return err
	}
	cleanup = false
	directory, err := root.Open(".")
	if err != nil {
		return err
	}
	defer directory.Close()
	if runtime.GOOS == "windows" {
		return nil
	}
	return directory.Sync()
}
