package runtime_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"pentest/internal/runtime"
)

func TestDSHMCPSecretValuesReadsOnlyEnvironmentAndHeaderValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	raw := `{"mcpServers":[
		{"name":"stdio","command":"/bin/tool","env":[{"name":"A","value":"stdio-nonsecret-value"},{"name":"TOOL_API_KEY","value":"stdio-secret"}]},
		{"name":"http","type":"http","url":"https://example.test","headers":[{"name":"Authorization","value":"header-secret"}]}
	]}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	values := runtime.DSHMCPSecretValues(path)
	if !slices.Contains(values, "stdio-secret") || !slices.Contains(values, "header-secret") {
		t.Fatalf("values = %#v", values)
	}
	if slices.Contains(values, "/bin/tool") || slices.Contains(values, "https://example.test") || slices.Contains(values, "stdio-nonsecret-value") {
		t.Fatalf("non-secret fields collected: %#v", values)
	}
}
