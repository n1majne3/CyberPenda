package scripts_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const agentTextBaselineFile = "scripts/agent-text-baseline.tsv"

func TestAgentTextRatchet(t *testing.T) {
	root := repoRoot(t)
	current := agentTextBytes(t, root)
	if os.Getenv("UPDATE_AGENT_TEXT_BASELINE") == "1" {
		writeAgentTextBaseline(t, filepath.Join(root, agentTextBaselineFile), current)
		return
	}
	baseline := readAgentTextBaseline(t, filepath.Join(root, agentTextBaselineFile))
	var failures []string
	for path, bytes := range current {
		allowed, ok := baseline[path]
		if !ok {
			failures = append(failures, fmt.Sprintf("%s: new agent-facing text file has no byte budget", path))
		} else if bytes > allowed {
			failures = append(failures, fmt.Sprintf("%s: %d bytes, budget allows %d", path, bytes, allowed))
		} else if bytes < allowed {
			failures = append(failures, fmt.Sprintf("%s: %d bytes, budget is stale at %d", path, bytes, allowed))
		}
	}
	for path := range baseline {
		if _, ok := current[path]; !ok {
			failures = append(failures, fmt.Sprintf("%s: budget remains for a deleted file", path))
		}
	}
	if len(failures) > 0 {
		sort.Strings(failures)
		t.Fatalf("agent-facing text ratchet failed. Convert enforceable prose to code or tighten the budget with UPDATE_AGENT_TEXT_BASELINE=1 go test ./scripts -run TestAgentTextRatchet\n%s", strings.Join(failures, "\n"))
	}
}

func TestDomainDocumentationLayout(t *testing.T) {
	root := repoRoot(t)
	if _, err := os.Stat(filepath.Join(root, "GLOSSARY.md")); err != nil {
		t.Fatalf("root GLOSSARY.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "GLOSSARY-MAP.md")); !os.IsNotExist(err) {
		t.Fatal("single-context repository must not gain GLOSSARY-MAP.md")
	}
	for _, path := range trackedFiles(t, root) {
		base := filepath.Base(path)
		if base == "GLOSSARY.md" && path != "GLOSSARY.md" {
			t.Fatalf("nested glossary in single-context repository: %s", path)
		}
		if strings.Contains(path, "docs/adr/") && !strings.HasPrefix(path, "docs/adr/") {
			t.Fatalf("nested ADR directory in single-context repository: %s", path)
		}
	}
}

func TestVerificationLayerDocumentationCoversDecisionOrder(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "agents", "verification-layers.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(data)), " ")
	for _, required := range []string{
		"Codebase shape",
		"Static analysis",
		"Testing",
		"Formal methods",
		"Runtime evidence",
		"Feedback loop",
		"Agent judgment",
		"When a tool can decide a rule, put the rule in that tool",
		"exact ratchet",
		"mutation sensitivity",
		"cmd/pentest-provider-bridge/main.go",
	} {
		if !strings.Contains(text, required) {
			t.Fatalf("verification layer documentation missing %q", required)
		}
	}
}

func TestGlossaryStructure(t *testing.T) {
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "GLOSSARY.md"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	terms := 0
	for i, line := range lines {
		if !strings.HasPrefix(line, "**") || !strings.HasSuffix(line, "**:") {
			continue
		}
		terms++
		definition := false
		avoid := false
		for j := i + 1; j < len(lines) && j < i+8; j++ {
			next := strings.TrimSpace(lines[j])
			if next == "" {
				continue
			}
			if strings.HasPrefix(next, "**") && strings.HasSuffix(next, "**:") {
				break
			}
			if strings.HasPrefix(next, "_Avoid_:") {
				avoid = true
			} else {
				definition = true
			}
		}
		if !definition || !avoid {
			t.Fatalf("glossary term at line %d needs one definition and one _Avoid_ line", i+1)
		}
	}
	if terms == 0 {
		t.Fatal("GLOSSARY.md contains no terms")
	}
}

func TestADRNumberingRatchet(t *testing.T) {
	root := repoRoot(t)
	seen := map[string][]string{}
	for _, path := range trackedFiles(t, root) {
		if !strings.HasPrefix(path, "docs/adr/") || !strings.HasSuffix(path, ".md") {
			continue
		}
		base := filepath.Base(path)
		if len(base) < 4 || !digits(base[:4]) {
			t.Fatalf("ADR path does not start with four digits: %s", path)
		}
		seen[base[:4]] = append(seen[base[:4]], path)
	}
	allowedDuplicates := map[string]bool{"0026": true, "0027": true, "0032": true}
	for number, paths := range seen {
		if len(paths) > 1 && !allowedDuplicates[number] {
			t.Fatalf("ADR number %s is duplicated: %s", number, strings.Join(paths, ", "))
		}
	}
}

func TestTriageLabelsAreMachineReadable(t *testing.T) {
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "docs", "agents", "triage-labels.json"))
	if err != nil {
		t.Fatal(err)
	}
	var labels map[string]string
	if err := json.Unmarshal(data, &labels); err != nil {
		t.Fatalf("triage labels JSON: %v", err)
	}
	for _, key := range []string{"needs-triage", "needs-info", "ready-for-agent", "ready-for-human", "wontfix"} {
		if labels[key] != key {
			t.Fatalf("triage label %q maps to %q", key, labels[key])
		}
	}
	if len(labels) != 5 {
		t.Fatalf("triage labels contain %d entries, want 5", len(labels))
	}
}

func TestSkillMetadataContract(t *testing.T) {
	root := repoRoot(t)
	for _, path := range trackedFiles(t, root) {
		if filepath.Base(path) != "SKILL.md" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.HasPrefix(text, "---\n") {
			t.Fatalf("%s: missing frontmatter", path)
		}
		end := strings.Index(text[4:], "\n---\n")
		if end < 0 {
			t.Fatalf("%s: unterminated frontmatter", path)
		}
		frontmatter := text[4 : 4+end]
		fields := map[string]string{}
		for _, line := range strings.Split(frontmatter, "\n") {
			key, value, ok := strings.Cut(line, ":")
			if ok {
				fields[strings.TrimSpace(key)] = strings.TrimSpace(value)
			}
		}
		if fields["name"] == "" || fields["description"] == "" {
			t.Fatalf("%s: frontmatter requires name and description", path)
		}
		if fields["name"] != filepath.Base(filepath.Dir(path)) {
			t.Fatalf("%s: skill name %q does not match directory %q", path, fields["name"], filepath.Base(filepath.Dir(path)))
		}
	}
}

func agentTextBytes(t *testing.T, root string) map[string]int {
	t.Helper()
	files := map[string]int{}
	for _, path := range trackedFiles(t, root) {
		if !agentFacingText(path) {
			continue
		}
		info, err := os.Stat(filepath.Join(root, path))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		files[path] = int(info.Size())
	}
	return files
}

func agentFacingText(path string) bool {
	return strings.HasSuffix(path, ".md") && !strings.HasPrefix(path, "internal/runtime/testdata/")
}

func trackedFiles(t *testing.T, root string) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", root, "ls-files").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	return strings.Fields(string(out))
}

func readAgentTextBaseline(t *testing.T, path string) map[string]int {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open agent text budget: %v", err)
	}
	defer file.Close()
	baseline := map[string]int{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) != 2 {
			t.Fatalf("agent text budget line %q: want path<TAB>bytes", scanner.Text())
		}
		bytes, err := strconv.Atoi(fields[1])
		if err != nil || bytes <= 0 {
			t.Fatalf("agent text budget line %q: want positive bytes", scanner.Text())
		}
		baseline[fields[0]] = bytes
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read agent text budget: %v", err)
	}
	return baseline
}

func writeAgentTextBaseline(t *testing.T, path string, counts map[string]int) {
	t.Helper()
	paths := make([]string, 0, len(counts))
	for p := range counts {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var b strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&b, "%s\t%d\n", p, counts[p])
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write agent text budget: %v", err)
	}
}

func digits(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(value) > 0
}
