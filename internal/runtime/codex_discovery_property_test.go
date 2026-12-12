package runtime_test

import (
	"database/sql"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"testing/quick"

	_ "modernc.org/sqlite"
	"pentest/internal/runtime"
)

func TestDiscoverCodexSQLiteSessionSelectsNewestOrReportsCorruptionProperty(t *testing.T) {
	property := func(seed int64, countInput, schemaInput, corruptInput uint) bool {
		random := rand.New(rand.NewSource(seed))
		providerHome := filepath.Join(t.TempDir(), "codex")
		if err := os.MkdirAll(providerHome, 0o700); err != nil {
			t.Fatal(err)
		}
		count := 1 + int(countInput%5)
		columns := []string{"updated_at_ms", "updated_at", "created_at_ms", "created_at"}
		column := columns[schemaInput%uint(len(columns))]
		validPath := filepath.Join(providerHome, "state_1.sqlite")
		db, err := sql.Open("sqlite", validPath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TABLE threads (id TEXT PRIMARY KEY, rollout_path TEXT NOT NULL, ` + column + ` INTEGER NOT NULL)`); err != nil {
			t.Fatal(err)
		}
		ids := make([]string, count)
		updated := random.Perm(count)
		for index := range ids {
			ids[index] = "thread-" + string(rune('a'+index))
		}
		for _, index := range random.Perm(count) {
			if _, err := db.Exec(`INSERT INTO threads (id, rollout_path, `+column+`) VALUES (?, ?, ?)`, ids[index], "rollouts/"+ids[index]+".jsonl", int64(updated[index])); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		corrupt := corruptInput%3 != 0
		if corrupt {
			name := "state_0.sqlite"
			if corruptInput%2 == 0 {
				name = "state_2.sqlite"
			}
			if err := os.WriteFile(filepath.Join(providerHome, name), []byte("not sqlite"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		metadata, err := runtime.DiscoverCodexSession(providerHome)
		if corrupt {
			return err != nil
		}
		if err != nil {
			return false
		}
		best := 0
		for index := range ids {
			if updated[index] > updated[best] {
				best = index
			}
		}
		return metadata.NativeSessionID == ids[best] && metadata.NativeSessionPath == validPath
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 40, Rand: rand.New(rand.NewSource(6))}); err != nil {
		t.Fatal(err)
	}
}
