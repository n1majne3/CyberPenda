package blackboardv2

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestSpliceWorkingSnapshotBytesMatchesCanonicalProjection(t *testing.T) {
	target := SnapshotFact{Version: 2, Category: "test", Summary: "updated", Confidence: "confirmed", ScopeStatus: "in_scope"}
	previous := RuntimeSnapshot{
		Schema:    snapshotSchema,
		Semantics: snapshotSemantics,
		Revision:  7,
		Knowledge: SnapshotKnowledge{Facts: map[string]SnapshotFact{
			"fact:a": {Version: 1, Category: "test", Summary: `contains ,"fact:b":{"version": as text`, Confidence: "tentative"},
			"fact:b": {Version: 1, Category: "test", Summary: "old", Confidence: "tentative"},
		}},
		Relations: []RelationshipTuple{},
	}
	patch := RuntimeSnapshot{
		Revision:  8,
		Knowledge: SnapshotKnowledge{Facts: map[string]SnapshotFact{"fact:b": target}},
		Relations: []RelationshipTuple{},
	}
	previousBytes := mustSpliceJSON(t, previous)
	got, ok := spliceWorkingSnapshotBytes(previousBytes, 7, []string{"fact:b"}, patch, false)
	if !ok {
		t.Fatal("splice rejected an existing record update")
	}
	want := previous
	want.Revision = 8
	want.Knowledge.Facts["fact:b"] = target
	if !bytes.Equal(got, mustSpliceJSON(t, want)) {
		t.Fatalf("splice bytes differ from canonical projection\ngot=%s\nwant=%s", got, mustSpliceJSON(t, want))
	}
}

func TestSpliceWorkingSnapshotBytesReplacesRelations(t *testing.T) {
	previous := RuntimeSnapshot{Schema: snapshotSchema, Semantics: snapshotSemantics, Revision: 3, Relations: []RelationshipTuple{}}
	patch := RuntimeSnapshot{Revision: 4, Relations: []RelationshipTuple{{"entity:a", "part_of", "entity:b"}}}
	got, ok := spliceWorkingSnapshotBytes(mustSpliceJSON(t, previous), 3, nil, patch, true)
	if !ok {
		t.Fatal("splice rejected a relation-only change")
	}
	want := previous
	want.Revision = 4
	want.Relations = patch.Relations
	if !bytes.Equal(got, mustSpliceJSON(t, want)) {
		t.Fatalf("relation splice bytes differ from canonical projection\ngot=%s\nwant=%s", got, mustSpliceJSON(t, want))
	}
}

func TestSpliceWorkingSnapshotBytesRejectsMissingRecord(t *testing.T) {
	previous := RuntimeSnapshot{Schema: snapshotSchema, Semantics: snapshotSemantics, Revision: 3, Relations: []RelationshipTuple{}}
	patch := RuntimeSnapshot{
		Revision:  4,
		Knowledge: SnapshotKnowledge{Facts: map[string]SnapshotFact{"fact:new": {Version: 1, Category: "test", Summary: "new", Confidence: "tentative"}}},
		Relations: []RelationshipTuple{},
	}
	if _, ok := spliceWorkingSnapshotBytes(mustSpliceJSON(t, previous), 3, []string{"fact:new"}, patch, false); ok {
		t.Fatal("splice accepted a record absent from the previous snapshot")
	}
}

func TestSpliceWorkingSnapshotBytesIgnoresRecordNamedRelations(t *testing.T) {
	previous := RuntimeSnapshot{
		Schema:    snapshotSchema,
		Semantics: snapshotSemantics,
		Revision:  3,
		Knowledge: SnapshotKnowledge{Facts: map[string]SnapshotFact{
			"fact:a":    {Version: 1, Category: "test", Summary: "old", Confidence: "tentative"},
			"relations": {Version: 1, Category: "test", Summary: "record", Confidence: "tentative"},
		}},
		Relations: []RelationshipTuple{},
	}
	patch := RuntimeSnapshot{Revision: 4, Relations: []RelationshipTuple{{"entity:a", "part_of", "entity:b"}}}
	got, ok := spliceWorkingSnapshotBytes(mustSpliceJSON(t, previous), 3, nil, patch, true)
	if !ok {
		t.Fatal("splice rejected a relation-only change beside a record named relations")
	}
	want := previous
	want.Revision = 4
	want.Relations = patch.Relations
	if !bytes.Equal(got, mustSpliceJSON(t, want)) {
		t.Fatalf("relation splice bytes differ from canonical projection\ngot=%s\nwant=%s", got, mustSpliceJSON(t, want))
	}
}

func TestSpliceWorkingSnapshotBytesRejectsRecordNamedWork(t *testing.T) {
	previous := RuntimeSnapshot{Schema: snapshotSchema, Semantics: snapshotSemantics, Revision: 3, Relations: []RelationshipTuple{}}
	patch := RuntimeSnapshot{
		Revision:  4,
		Knowledge: SnapshotKnowledge{Entities: map[string]SnapshotEntity{"work": {Version: 1, Status: "active", Kind: "host", Name: "work"}}},
		Relations: []RelationshipTuple{},
	}
	if _, ok := spliceWorkingSnapshotBytes(mustSpliceJSON(t, previous), 3, []string{"work"}, patch, false); ok {
		t.Fatal("splice accepted a record key that collides with a snapshot section")
	}
}

func mustSpliceJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
