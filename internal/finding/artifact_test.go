package finding

import (
	"path/filepath"
	"testing"
)

func TestManagedArtifactPathAcceptsOnlyCanonicalManagedRef(t *testing.T) {
	root := t.TempDir()
	got, err := ManagedArtifactPath(root, "findings/project-1/finding-1/hash.png")
	if err != nil {
		t.Fatalf("ManagedArtifactPath valid: %v", err)
	}
	want := filepath.Join(root, "findings", "project-1", "finding-1", "hash.png")
	if got != want {
		t.Fatalf("ManagedArtifactPath = %q, want %q", got, want)
	}
	for _, ref := range []string{
		"", "x", "/findings/a.png", "findings/../x.png", "findings//x.png", `findings\project\x.png`, "findings/\x00x.png",
	} {
		if got, err := ManagedArtifactPath(root, ref); err == nil {
			t.Fatalf("ManagedArtifactPath(%q) accepted %q", ref, got)
		}
	}
	if _, err := ManagedArtifactPath("", "findings/project-1/finding-1/hash.png"); err == nil {
		t.Fatal("empty artifact root accepted")
	}
}
