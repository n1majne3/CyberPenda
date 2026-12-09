package runtime

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pentest/internal/adapters"
	"pentest/internal/runtimeoutput"
	"pentest/internal/task"
)

// piSessionTailAdapter wraps a runtime Adapter and, in parallel with the
// runtime process, tails the Pi session jsonl file so the daemon sees Pi's
// real-time progress. Pi writes its activity to a session file rather than
// stdout, so without this tail the task timeline is empty until Pi exits.
//
// Each appended jsonl line is re-emitted as a runtime_output event carrying
// the raw JSON text and stream "pi_session". The existing transcript parser
// then converts those lines exactly like provider stdout output.
type PiSessionTailConfig struct {
	SessionDir   string
	SecretValues []string
	Retained     []string
}

type piSessionTailAdapter struct {
	inner      Adapter
	sessionDir string
	redactor   *adapters.Redactor
	mu         sync.Mutex
	record     func(NativeSessionMetadata) error
	retained   map[[sha256.Size]byte]int
}

// NewPiSessionTailAdapter tails Pi SessionDir records not retained by the daemon.
// Native-only records remain recoverable after a crash.
func NewPiSessionTailAdapter(inner Adapter, config PiSessionTailConfig) Adapter {
	seen := make(map[[sha256.Size]byte]int, len(config.Retained))
	for _, line := range config.Retained {
		key, _ := piSessionRecordKey(line)
		seen[key]++
	}
	return &piSessionTailAdapter{
		inner: inner, sessionDir: config.SessionDir, retained: seen,
		redactor: adapters.NewExactRedactor(config.SecretValues),
	}
}

func piSessionRecordKey(line string) ([sha256.Size]byte, bool) {
	var record struct {
		Type      string          `json:"type"`
		ID        string          `json:"id"`
		Timestamp json.RawMessage `json:"timestamp"`
	}
	if json.Unmarshal([]byte(line), &record) == nil && record.Type != "" && record.ID != "" {
		return sha256.Sum256([]byte("native\x00" + record.Type + "\x00" + record.ID + "\x00" + string(record.Timestamp))), true
	}
	return sha256.Sum256([]byte("raw\x00" + line)), false
}

func (a *piSessionTailAdapter) Name() string { return a.inner.Name() }

func (a *piSessionTailAdapter) SetMetadataRecorder(record func(NativeSessionMetadata) error) {
	a.mu.Lock()
	a.record = record
	a.mu.Unlock()
	if inner, ok := a.inner.(metadataRecordingAdapter); ok {
		inner.SetMetadataRecorder(record)
	}
}

func (a *piSessionTailAdapter) recordRuntimeLineMetadata(line string) {
	metadata := NativeSessionMetadataFromRuntimeLine(line)
	if metadata.NativeSessionID == "" && metadata.NativeSessionPath == "" && metadata.ContainerID == "" {
		return
	}
	a.mu.Lock()
	record := a.record
	a.mu.Unlock()
	if record != nil {
		_ = record(metadata)
	}
}

func (a *piSessionTailAdapter) Run(ctx context.Context, goal string, emit func(task.EventKind, task.EventPayload)) error {
	seen := make(map[[sha256.Size]byte]int, len(a.retained))
	for key, count := range a.retained {
		seen[key] = count
	}
	emitUnretained := func(kind task.EventKind, payload task.EventPayload) {
		redacted := a.redactor.RedactKnownSecrets(map[string]any(payload))
		redactedPayload := task.EventPayload(redacted)
		text, _ := redactedPayload["text"].(string)
		key, native := piSessionRecordKey(text)
		if seen[key] > 0 {
			if !native {
				seen[key]--
			}
			return
		}
		if native {
			seen[key] = 1
		}
		emit(kind, redactedPayload)
	}
	// Derive a child context so the tailer is always stopped when the inner
	// runtime exits, even on normal completion where the harness leaves the
	// parent context live. Without this the polling goroutine would leak for
	// the lifetime of the daemon on every finished Pi session.
	tailCtx, cancelTail := context.WithCancel(ctx)
	tailDone := make(chan struct{})
	go func() {
		defer close(tailDone)
		tailPiSession(tailCtx, a.sessionDir, a.recordRuntimeLineMetadata, emitUnretained)
	}()
	// The inner Run blocks until the runtime exits. Once it returns, stop the
	// tailer and wait for its final drain so the last session lines are emitted
	// before Run reports completion.
	err := a.inner.Run(ctx, goal, emit)
	cancelTail()
	<-tailDone
	return err
}

type piSessionTailFile struct {
	file    *os.File
	reader  *bufio.Reader
	offset  int64
	path    string
	pending string
}

// tailPiSession polls sessionDir for *.jsonl session files and follows the
// root sessions among them, emitting each new line as a runtime_output event.
// A subagent writes its own session file with a parentSession header; those
// child files stay untailed because their lines carry no child attribution.
// Under a persistent provider session the same content arrives attributed
// through the bridge-forwarded pi-subagents task transcripts
// (pi/subagent_output). Following only roots also keeps parent settle records
// (subagents:record) observable no matter which file is newest. When ctx is
// cancelled it performs one final read pass across all files so lines written
// just before the runtime exited are drained rather than dropped, then
// returns.
func tailPiSession(ctx context.Context, sessionDir string, observe func(string), emit func(task.EventKind, task.EventPayload)) {
	tailed := map[string]*piSessionTailFile{}
	// headerParent caches each discovered file's parentSession so the root
	// classification happens once per file without re-reading complete headers
	// every pass. Keys use the same stable file identity as the tail state so
	// Windows path aliases cannot split one physical session into two tails.
	headerParent := map[string]string{}
	closeAll := func() {
		for _, tf := range tailed {
			_ = tf.file.Close()
		}
	}
	defer closeAll()

	for {
		stopping := false
		select {
		case <-ctx.Done():
			stopping = true
		case <-time.After(100 * time.Millisecond):
		}

		// Discover session files, opening any root session we have not tailed
		// yet. A non-empty parentSession marks a subagent's own session file;
		// it is classified once and never tailed (see the function comment).
		for _, path := range listSessionFiles(sessionDir) {
			key := piSessionFileIdentity(path)
			if _, ok := tailed[key]; ok {
				continue
			}
			parent, ok := headerParent[key]
			if !ok {
				var classified bool
				parent, classified = piSessionParent(path)
				if !classified {
					continue
				}
				headerParent[key] = parent
			}
			if parent != "" {
				continue
			}
			f, err := os.Open(path)
			if err != nil {
				continue
			}
			tailed[key] = &piSessionTailFile{file: f, reader: bufio.NewReader(f), path: path}
		}

		keys := make([]string, 0, len(tailed))
		for key := range tailed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			tf := tailed[key]
			for {
				line, err := tf.reader.ReadString('\n')
				tf.offset += int64(len(line))
				if err != nil && !stopping {
					tf.pending += line
					break
				}
				line, tf.pending = tf.pending+line, ""
				if trimmed := strings.TrimRight(line, "\n"); trimmed != "" {
					if observe != nil {
						observe(trimmed)
					}
					if !runtimeoutput.ShouldIgnoreForStorage(trimmed) {
						emit(task.EventKindRuntimeOutput, task.EventPayload{
							"stream": "pi_session",
							"text":   trimmed,
						})
					}
				}
				if err != nil {
					break
				}
			}
			// If a file shrank (truncated/rotated in place), restart it from
			// the beginning on the next pass. A Windows identity key is not a
			// path, so use the discovered path kept with the open tail state.
			if info, statErr := os.Stat(tf.path); statErr == nil && info.Size() < tf.offset {
				_ = tf.file.Close()
				f, err := os.Open(tf.path)
				if err == nil {
					tailed[key] = &piSessionTailFile{file: f, reader: bufio.NewReader(f), path: tf.path}
				} else {
					delete(tailed, key)
				}
			}
		}

		if stopping {
			return
		}
	}
}

// normalizePiSessionPath exposes path canonicalization for focused tests. The
// tailer uses piSessionFileIdentity for graph and tail-state keys; this helper
// still verifies symlink, separator, and missing-path behavior independently.
func normalizePiSessionPath(path string) string {
	return canonicalPathForCompare(path)
}

// piSessionParent returns the parentSession named by a session file's header,
// plus true when a complete session header was read. An empty parent with true
// identifies a root session. Missing, incomplete, unreadable, or invalid
// headers return false so discovery retries them instead of caching a root
// classification.
func piSessionParent(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil {
		return "", false
	}
	var header struct {
		Type          string `json:"type"`
		ParentSession string `json:"parentSession"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &header) != nil {
		return "", false
	}
	if header.Type != "session" {
		return "", false
	}
	return strings.TrimSpace(header.ParentSession), true
}

// listSessionFiles returns every *.jsonl file under dir, including
// cwd-specific child directories, sorted lexicographically. Pi names files
// with a leading ISO timestamp, so the order is also chronological.
func listSessionFiles(dir string) []string {
	var paths []string
	if err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			return nil
		}
		paths = append(paths, path)
		return nil
	}); err != nil {
		return nil
	}
	sort.Strings(paths)
	return paths
}
