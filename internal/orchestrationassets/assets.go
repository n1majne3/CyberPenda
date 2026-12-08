// Package orchestrationassets owns the embedded Decide/Execute orchestration
// Skill. Hosted evaluation and any future general orchestration mode publish
// the same bytes from here, so the two cannot drift.
package orchestrationassets

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

// OrchestratorSkillID is the Skill identifier runtimes load.
const OrchestratorSkillID = "ctf-orchestrator"

//go:embed assets/ctf-orchestrator
var bundled embed.FS

const skillRoot = "assets/ctf-orchestrator"

// OrchestratorSkillFiles returns every embedded Skill file keyed by path
// relative to the Skill root.
func OrchestratorSkillFiles() (map[string]string, error) {
	files := make(map[string]string)
	err := fs.WalkDir(bundled, skillRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		content, err := bundled.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read embedded orchestration asset %s: %w", path, err)
		}
		files[strings.TrimPrefix(path, skillRoot+"/")] = string(content)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("embedded orchestration Skill is empty")
	}
	return files, nil
}
