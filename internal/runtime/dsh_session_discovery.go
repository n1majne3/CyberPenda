package runtime

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"pentest/internal/dshsession"
)

func DiscoverDSHSession(providerHome, workdir string) (NativeSessionMetadata, error) {
	return DiscoverDSHSessionForCWDs(providerHome, workdir)
}

func DiscoverDSHSessionForCWDs(providerHome string, workdirs ...string) (NativeSessionMetadata, error) {
	providerHome = strings.TrimSpace(providerHome)
	if providerHome == "" {
		return NativeSessionMetadata{}, nil
	}
	var newest NativeSessionMetadata
	var newestMod int64
	seen := map[string]bool{}
	for _, workdir := range workdirs {
		projectDir := filepath.Join(providerHome, dshsession.ProjectKey(workdir))
		if seen[projectDir] {
			continue
		}
		seen[projectDir] = true
		entries, err := os.ReadDir(projectDir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return NativeSessionMetadata{}, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			for _, name := range []string{"session.v4.jsonl.zstd", "session.v4.jsonl"} {
				path := filepath.Join(projectDir, entry.Name(), name)
				info, err := os.Stat(path)
				if err != nil || info.IsDir() {
					continue
				}
				if newest.NativeSessionID == "" || info.ModTime().UnixNano() > newestMod {
					newest = NativeSessionMetadata{NativeSessionID: decodeDSHPathSegment(entry.Name()), NativeSessionPath: path}
					newestMod = info.ModTime().UnixNano()
				}
			}
		}
	}
	return newest, nil
}

func decodeDSHPathSegment(value string) string {
	if !strings.Contains(value, "~") {
		return value
	}
	units := make([]uint16, 0, len(value))
	for index := 0; index < len(value); {
		if value[index] == '~' && index+5 <= len(value) {
			raw, err := hex.DecodeString(value[index+1 : index+5])
			if err == nil && len(raw) == 2 {
				units = append(units, uint16(raw[0])<<8|uint16(raw[1]))
				index += 5
				continue
			}
		}
		units = append(units, uint16(value[index]))
		index++
	}
	runes := utf16.Decode(units)
	if !utf8.ValidString(string(runes)) {
		return value
	}
	return string(runes)
}
