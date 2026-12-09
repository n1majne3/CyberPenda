package scripts_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type goImportBoundary struct {
	target     string
	prefix     bool
	allowed    []string
	exceptions map[string]string
}

func TestGoImportBoundaries(t *testing.T) {
	root := repoRoot(t)
	rules := []goImportBoundary{
		{
			target:  "pentest/internal/daemon",
			allowed: []string{"cmd/pentestd/", "internal/hostedcontroller/"},
		},
		{
			target:  "pentest/internal/runtime",
			allowed: []string{"cmd/pentestd/", "internal/daemon/", "internal/testsupport/fakeprovider/"},
			exceptions: map[string]string{
				"cmd/pentest-provider-bridge/main.go": "move secret collection helpers out of internal/runtime, then remove this exception",
			},
		},
		{
			target:  "pentest/internal/runner",
			allowed: []string{"internal/daemon/", "internal/preflight/"},
		},
		{
			target:  "pentest/internal/preflight",
			allowed: []string{"internal/daemon/"},
		},
		{
			target: "pentest/internal/testsupport",
			prefix: true,
		},
	}
	var failures []string
	usedExceptions := map[string]bool{}
	for _, rel := range trackedFiles(t, root) {
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			continue
		}
		if !strings.HasPrefix(rel, "cmd/") && !strings.HasPrefix(rel, "internal/") && !strings.HasPrefix(rel, "scripts/") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, rel), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		for _, imported := range parsed.Imports {
			path, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				t.Fatalf("import in %s: %v", rel, err)
			}
			for _, rule := range rules {
				if !goImportBoundaryMatches(path, rule) || goImportBoundaryAllowed(rel, rule) {
					continue
				}
				if _, ok := rule.exceptions[rel]; ok {
					usedExceptions[rel+"\x00"+path] = true
					continue
				}
				failures = append(failures, rel+" imports "+path)
			}
		}
	}
	for _, rule := range rules {
		for rel, reason := range rule.exceptions {
			if !usedExceptions[rel+"\x00"+rule.target] {
				failures = append(failures, rel+" no longer needs the "+rule.target+" exception: "+reason)
			}
		}
	}
	if len(failures) > 0 {
		sort.Strings(failures)
		t.Fatalf("Go architecture import boundary violated. Keep dependencies inside their owning layers; move shared helpers downward instead of importing upward or into test support.\n%s", strings.Join(failures, "\n"))
	}
}

func goImportBoundaryMatches(path string, rule goImportBoundary) bool {
	if path == rule.target {
		return true
	}
	return rule.prefix && strings.HasPrefix(path, rule.target+"/")
}

func goImportBoundaryAllowed(rel string, rule goImportBoundary) bool {
	for _, prefix := range rule.allowed {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}
