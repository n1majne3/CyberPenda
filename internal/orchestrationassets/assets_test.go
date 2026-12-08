package orchestrationassets

import "testing"

func TestOrchestratorSkillFilesContainRequiredAssets(t *testing.T) {
	files, err := OrchestratorSkillFiles()
	if err != nil {
		t.Fatalf("read orchestration assets: %v", err)
	}
	for _, name := range []string{
		"SKILL.md",
		"references/graph-protocol.md",
		"references/execute-prompt.md",
		"scripts/leader_lock.py",
	} {
		content, ok := files[name]
		if !ok || len(content) == 0 {
			t.Fatalf("missing orchestration asset %q (have %d files)", name, len(files))
		}
	}
}
