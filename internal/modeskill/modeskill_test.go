package modeskill_test

import (
	"os"
	"path/filepath"
	"testing"

	"pentest/internal/modeskill"
	"pentest/internal/skill"
)

func TestBlackboardModesAreWorkingGraphAndDisabled(t *testing.T) {
	for _, mode := range []modeskill.Mode{modeskill.ModeWorkingGraph, modeskill.ModeDisabled} {
		if !modeskill.Valid(mode) {
			t.Fatalf("valid mode %q rejected", mode)
		}
	}
	if modeskill.Valid(modeskill.Mode("interactive")) {
		t.Fatal("retired interactive mode passed validation")
	}
}

func TestRetireGeneratedRemovesExactLegacyModeSkills(t *testing.T) {
	root := t.TempDir()
	for _, fixture := range []struct {
		id       string
		testdata string
	}{
		{id: "cyberpenda-blackboard-working-graph", testdata: "legacy-working-graph-skill.md"},
		{id: "cyberpenda-blackboard-interactive", testdata: "legacy-interactive-skill.md"},
	} {
		dir := filepath.Join(root, fixture.id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join("testdata", fixture.testdata))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := modeskill.RetireGenerated(root); err != nil {
		t.Fatalf("retire generated Mode Skills: %v", err)
	}
	for _, id := range []string{"cyberpenda-blackboard-working-graph", "cyberpenda-blackboard-interactive"} {
		if _, err := os.Stat(filepath.Join(root, id, "SKILL.md")); !os.IsNotExist(err) {
			t.Fatalf("legacy Mode Skill %s remains discoverable: %v", id, err)
		}
	}
}

func TestRetireGeneratedBlocksModifiedLegacyModeSkill(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "cyberpenda-blackboard-working-graph")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("operator modified legacy instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := modeskill.RetireGenerated(root); err == nil {
		t.Fatal("modified legacy Mode Skill was silently removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatalf("modified Mode Skill was changed: %v", err)
	}
}

func TestLegacyInteractiveSkillMetadataCanonicalizesToWorkingGraph(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: legacy-enabled\nblackboard_modes: [interactive]\n---\n# Legacy enabled\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bundle := skill.Bundle{ID: "legacy-enabled", Name: "Legacy enabled", Path: dir}
	if err := modeskill.ValidateBundleCompatibility(modeskill.ModeWorkingGraph, bundle); err != nil {
		t.Fatalf("legacy interactive compatibility rejected working_graph: %v", err)
	}
	if err := modeskill.ValidateBundleCompatibility(modeskill.ModeDisabled, bundle); err == nil {
		t.Fatal("legacy interactive compatibility unexpectedly allowed disabled")
	}
}
