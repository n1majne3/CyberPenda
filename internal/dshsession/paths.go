package dshsession

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

func EncodeSegment(raw string) string {
	if raw == "" {
		return ""
	}
	if raw == "." {
		return "~002E"
	}
	if raw == ".." {
		return "~002E~002E"
	}
	var out strings.Builder
	for _, unit := range utf16.Encode([]rune(raw)) {
		if isSafeUnit(unit) {
			out.WriteByte(byte(unit))
			continue
		}
		fmt.Fprintf(&out, "~%04X", unit)
	}
	return out.String()
}

func ProjectKey(cwd string) string {
	if cwd == "" {
		return "_no-cwd"
	}
	var readable strings.Builder
	separatorRun := false
	for _, unit := range utf16.Encode([]rune(cwd)) {
		ch := byte(unit)
		if unit < utf8.RuneSelf && (ch == '/' || ch == '\\' || ch == ':') {
			if !separatorRun {
				readable.WriteByte('-')
			}
			separatorRun = true
			continue
		}
		if isSafeUnit(unit) {
			readable.WriteByte(byte(unit))
		} else {
			fmt.Fprintf(&readable, "~%04X", unit)
		}
		separatorRun = false
	}
	slug := strings.TrimLeft(readable.String(), "-")
	if slug == "" {
		slug = "root"
	}
	if len(slug) > 251 {
		slug = slug[:251]
	}
	return "--" + slug + "--"
}

func isSafeUnit(unit uint16) bool {
	if unit >= utf8.RuneSelf {
		return false
	}
	ch := byte(unit)
	return ch != '~' && (ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '.' || ch == '_' || ch == '-')
}

func SessionDir(home, cwd, sessionID string) string {
	if strings.TrimSpace(home) == "" || strings.TrimSpace(sessionID) == "" {
		return ""
	}
	if strings.TrimSpace(cwd) == "" {
		return filepath.Join(home, "_no-cwd", EncodeSegment(sessionID))
	}
	return filepath.Join(home, ProjectKey(cwd), EncodeSegment(sessionID))
}

func SessionLogPath(home, cwd, sessionID string) string {
	dir := SessionDir(home, cwd, sessionID)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "session.v4.jsonl.zstd")
}
