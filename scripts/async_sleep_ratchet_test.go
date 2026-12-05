package scripts_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const asyncSleepBaselineFile = "scripts/async-sleep-baseline.tsv"

func TestAsyncFixedSleepRatchet(t *testing.T) {
	root := repoRoot(t)
	current := map[string]int{}
	for _, path := range trackedFiles(t, root) {
		if !strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if count := strings.Count(string(data), "time.Sleep("); count > 0 {
			current[path] = count
		}
	}
	if os.Getenv("UPDATE_ASYNC_SLEEP_BASELINE") == "1" {
		writeAsyncSleepBaseline(t, filepath.Join(root, asyncSleepBaselineFile), current)
		return
	}
	baseline := readAsyncSleepBaseline(t, filepath.Join(root, asyncSleepBaselineFile))
	var failures []string
	for path, count := range current {
		allowed, ok := baseline[path]
		if !ok {
			failures = append(failures, fmt.Sprintf("%s: new fixed-sleep test file has no budget", path))
		} else if count > allowed {
			failures = append(failures, fmt.Sprintf("%s: %d fixed sleeps, budget allows %d", path, count, allowed))
		} else if count < allowed {
			failures = append(failures, fmt.Sprintf("%s: %d fixed sleeps, budget is stale at %d", path, count, allowed))
		}
	}
	for path := range baseline {
		if _, ok := current[path]; !ok {
			failures = append(failures, fmt.Sprintf("%s: fixed-sleep budget remains after removal", path))
		}
	}
	if len(failures) > 0 {
		sort.Strings(failures)
		t.Fatalf("fixed sleeps are not asynchronous synchronization. Use a bounded condition wait, or tighten the ratchet with UPDATE_ASYNC_SLEEP_BASELINE=1 go test ./scripts -run TestAsyncFixedSleepRatchet\n%s", strings.Join(failures, "\n"))
	}
}

func readAsyncSleepBaseline(t *testing.T, path string) map[string]int {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open fixed-sleep budget: %v", err)
	}
	defer file.Close()
	baseline := map[string]int{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) != 2 {
			t.Fatalf("fixed-sleep budget line %q: want path<TAB>count", scanner.Text())
		}
		count, err := strconv.Atoi(fields[1])
		if err != nil || count <= 0 {
			t.Fatalf("fixed-sleep budget line %q: want a positive count", scanner.Text())
		}
		baseline[fields[0]] = count
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read fixed-sleep budget: %v", err)
	}
	return baseline
}

func writeAsyncSleepBaseline(t *testing.T, path string, counts map[string]int) {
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
		t.Fatalf("write fixed-sleep budget: %v", err)
	}
}
