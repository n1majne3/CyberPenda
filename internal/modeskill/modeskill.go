package modeskill

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"pentest/internal/skill"
)

type Mode string

const (
	ModeWorkingGraph Mode = "working_graph"
	ModeDisabled     Mode = "disabled"
)

var domainModes = map[Mode]bool{
	ModeWorkingGraph: true,
	ModeDisabled:     true,
}

func Valid(mode Mode) bool {
	return domainModes[mode]
}

func Canonical(value string) Mode {
	if value == "interactive" {
		return ModeWorkingGraph
	}
	return Mode(value)
}

var retiredModeSkillSHA256 = map[string][]string{
	"cyberpenda-blackboard-working-graph": {
		"212a6c146c156d9b9855be9c3885fcf8bc8499a65dccf97084fb35a1ba043d3a",
		"c31e31e3441775e84a409538fce39f8d1e4698f4869e60e7479ad15b2bc70fe0",
	},
	"cyberpenda-blackboard-interactive": {
		"640e22cc52dbbd5d10439b34f36012fc82048d3d2a51f96754fe15af9f736b10",
	},
}

func RetireGenerated(skillsRoot string) error {
	for id, digests := range retiredModeSkillSHA256 {
		dir := filepath.Join(skillsRoot, id)
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("Mode Skill root must be a directory: %s", dir)
		}
		path := filepath.Join(dir, "SKILL.md")
		info, err = os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("Mode Skill must be a regular file: %s", path)
		}
		actual, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(actual)
		matched := false
		for _, expected := range digests {
			if hex.EncodeToString(digest[:]) == expected {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("modified Mode Skill blocks FGS upgrade: %s", path)
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func ValidateBundleCompatibility(mode Mode, bundle skill.Bundle) error {
	if !Valid(mode) {
		return fmt.Errorf("invalid Blackboard Mode %q", mode)
	}
	for id := range retiredModeSkillSHA256 {
		if skill.DisplayID(bundle.ID, bundle.Source) == id {
			return fmt.Errorf("%w: user Skill %q conflicts with a retired system Mode Skill", skill.ErrInvalidSkill, bundle.ID)
		}
	}
	body, err := os.ReadFile(filepath.Join(bundle.Path, "SKILL.md"))
	if err != nil {
		return fmt.Errorf("%w: read Skill compatibility metadata for %q: %v", skill.ErrInvalidSkill, bundle.ID, err)
	}
	allowed, present, err := parseBlackboardModes(string(body))
	if err != nil {
		return fmt.Errorf("%w: Skill %q blackboard_modes: %v", skill.ErrInvalidSkill, bundle.ID, err)
	}
	if !present {
		return nil
	}
	for _, candidate := range allowed {
		if candidate == mode {
			return nil
		}
	}
	values := make([]string, 0, len(allowed))
	for _, candidate := range allowed {
		values = append(values, string(candidate))
	}
	sort.Strings(values)
	return fmt.Errorf("%w: Skill %q is incompatible with Blackboard Mode %q; allowed modes: %s", skill.ErrInvalidSkill, bundle.ID, mode, strings.Join(values, ", "))
}

func parseBlackboardModes(document string) ([]Mode, bool, error) {
	lines := strings.Split(document, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, false, nil
	}
	var values []string
	found := false
	list := false
	for _, raw := range lines[1:] {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "---" {
			break
		}
		if strings.HasPrefix(trimmed, "blackboard_modes:") {
			found = true
			list = true
			inline := strings.TrimSpace(strings.TrimPrefix(trimmed, "blackboard_modes:"))
			if inline != "" {
				list = false
				inline = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(inline, "["), "]"))
				if inline != "" {
					values = append(values, strings.Split(inline, ",")...)
				}
			}
			continue
		}
		if list && strings.HasPrefix(trimmed, "-") {
			values = append(values, strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
			continue
		}
		if list && trimmed != "" && !strings.HasPrefix(raw, " ") {
			list = false
		}
	}
	if !found {
		return nil, false, nil
	}
	if len(values) == 0 {
		return nil, true, errors.New("must list at least one mode")
	}
	allowed := make([]Mode, 0, len(values))
	seen := map[Mode]bool{}
	for _, raw := range values {
		mode := Canonical(strings.Trim(strings.TrimSpace(raw), "'\""))
		if !Valid(mode) {
			return nil, true, fmt.Errorf("unknown Blackboard Mode %q", mode)
		}
		if !seen[mode] {
			seen[mode] = true
			allowed = append(allowed, mode)
		}
	}
	return allowed, true, nil
}
