package session

import (
	"math/rand"
	"path/filepath"
	"reflect"
	"testing"
	"testing/quick"

	"pentest/internal/store"
)

type providerEventText string

func (providerEventText) Generate(random *rand.Rand, size int) reflect.Value {
	length := random.Intn(40)
	alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 .,;:_-"
	value := make([]byte, length)
	for index := range value {
		value[index] = alphabet[random.Intn(len(alphabet))]
	}
	return reflect.ValueOf(providerEventText(value))
}

func TestProviderEventContinuationAuthorityProperty(t *testing.T) {
	property := func(statusIndex uint, suppliedID, text providerEventText, includeOverride bool) bool {
		db, err := store.Open("")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		service := NewService(db, filepath.Join(t.TempDir(), "sessions"))
		owner, err := service.Create(CreateRequest{Input: "events"})
		if err != nil {
			t.Fatal(err)
		}
		other, err := service.Create(CreateRequest{Input: "other owner"})
		if err != nil {
			t.Fatal(err)
		}
		foreign, err := service.CreateContinuation(other.ID, "", "fake", RunnerSandbox)
		if err != nil {
			t.Fatal(err)
		}
		first, err := service.CreateContinuation(owner.ID, "", "fake", RunnerSandbox)
		if err != nil {
			t.Fatal(err)
		}
		terminal := []RuntimeStatus{RuntimeStatusCompleted, RuntimeStatusFailed, RuntimeStatusStopped, RuntimeStatusInterrupted}
		if _, err := service.UpdateContinuationStatus(first.ID, terminal[statusIndex%uint(len(terminal))]); err != nil {
			t.Fatal(err)
		}
		override := string(suppliedID)
		if override == "" {
			override = foreign.ID
		}
		input := EventPayload{"text": string(text), "foreign": foreign.ID}
		if includeOverride {
			input["continuation_id"] = override
		}
		before := make(EventPayload, len(input))
		for key, value := range input {
			before[key] = value
		}
		beforeEvents, err := service.Events(owner.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.AppendProviderEvent(owner.ID, EventKindRuntimeOutput, input); err == nil {
			t.Fatalf("provider event without an active continuation was accepted")
		}
		afterReject, err := service.Events(owner.ID)
		if err != nil || len(afterReject) != len(beforeEvents) {
			t.Fatalf("rejected provider event mutated the timeline: %d -> %d, %v", len(beforeEvents), len(afterReject), err)
		}
		second, err := service.CreateContinuation(owner.ID, "", "fake", RunnerSandbox)
		if err != nil {
			t.Fatal(err)
		}
		event, err := service.AppendProviderEvent(owner.ID, EventKindRuntimeOutput, input)
		if err != nil {
			t.Fatal(err)
		}
		if event.Payload["continuation_id"] != second.ID || event.Payload["text"] != string(text) || event.Payload["foreign"] != foreign.ID {
			return false
		}
		if len(input) != len(before) {
			return false
		}
		for key, value := range before {
			if input[key] != value {
				return false
			}
		}
		return true
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 40, Rand: rand.New(rand.NewSource(3))}); err != nil {
		t.Fatal(err)
	}
}
