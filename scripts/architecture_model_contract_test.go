package scripts_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchitectureModelCoversCurrentContainers(t *testing.T) {
	root := repoRoot(t)
	model, err := os.ReadFile(filepath.Join(root, "docs", "architecture", "system-model.dsl"))
	if err != nil {
		t.Fatal(err)
	}
	contextModel, err := os.ReadFile(filepath.Join(root, "docs", "architecture", "system-context.dsl"))
	if err != nil {
		t.Fatal(err)
	}
	combined := string(model) + "\n" + string(contextModel)
	for _, required := range []string{
		"spa = container",
		"pentestd = container",
		"db = container",
		"runtime = container",
		"bridges = container",
		"pentestctl = container",
		"hostedController = container",
		"hostedDaemon = container",
		"challengeClient = container",
		"hostedRuntime = container",
		"httpApi = component",
		"harness = component",
		"runnerProjection = component",
		"fgs = component",
		"blackboard = component",
		"domains = component",
		"store = component",
		"cyberpenda.runtime -> cyberpenda.pentestctl",
		"cyberpenda.pentestctl -> cyberpenda.pentestd",
		"hostedImage.hostedRuntime -> hostedImage.challengeClient",
		"hostedImage.challengeClient -> challengePlatform",
	} {
		if !strings.Contains(combined, required) {
			t.Fatalf("architecture model missing %q", required)
		}
	}
}
