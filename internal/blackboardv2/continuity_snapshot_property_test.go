package blackboardv2

import (
	"bytes"
	"context"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/quick"
)

type snapshotByteString []byte

func (snapshotByteString) Generate(random *rand.Rand, size int) reflect.Value {
	length := random.Intn(80)
	value := make([]byte, length)
	alphabet := []byte("{}[]\",:abcdefghijklmnopqrstuvwxyz0123456789")
	for index := range value {
		value[index] = alphabet[random.Intn(len(alphabet))]
	}
	return reflect.ValueOf(snapshotByteString(value))
}

type snapshotRollbackCase struct {
	PriorExists bool
	Prior       snapshotByteString
}

func TestSnapshotRollbackRestoresTheExactPriorStateProperty(t *testing.T) {
	property := func(input snapshotRollbackCase) bool {
		db, continuity, request := newPublicationErrorFixture(t)
		prior := []byte(input.Prior)
		if input.PriorExists {
			if err := materializeWorkingSnapshot(continuity.runtimeRoot, request.TaskID, prior); err != nil {
				t.Fatal(err)
			}
		}
		workingPath := filepath.Join(continuity.runtimeRoot, request.TaskID, "workdir", ".pentest", "blackboard.json")
		publicationFailure := errors.New("generated publication failure")
		continuity.publishWorkingSnapshot = func(root, taskID string, data []byte) error {
			if err := materializeWorkingSnapshot(root, taskID, data); err != nil {
				return err
			}
			return publicationFailure
		}
		if _, err := continuity.CreateContinuation(context.Background(), request); !errors.Is(err, publicationFailure) {
			return false
		}
		got, err := os.ReadFile(workingPath)
		if input.PriorExists {
			if err != nil || !bytes.Equal(got, prior) {
				return false
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return false
		}
		for _, table := range []string{"task_continuations", "blackboard_v2_continuation_pins", "blackboard_v2_continuation_state"} {
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
				return false
			}
		}
		return true
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 30, Rand: rand.New(rand.NewSource(7))}); err != nil {
		t.Fatal(err)
	}
}
