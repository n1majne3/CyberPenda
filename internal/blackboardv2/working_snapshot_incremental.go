package blackboardv2

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
)

type workingSnapshotProjection struct {
	revision int
	bytes    []byte
}

// Reuse only a snapshot that exactly matches the transaction's batch base.
// Other writers can advance the Project between this Continuation's batches;
// that case must use a full projection. Encoding the complete document remains
// O(snapshot size), but unchanged full record payloads are not loaded/decoded.
func (s *Service) projectWorkingSnapshotTx(ctx context.Context, tx *sql.Tx, projectID string, previousRevision int, previousBytes []byte, changes []workingSnapshotChanges) (workingSnapshotProjection, error) {
	if len(changes) != 1 || changes[0].baseRevision != previousRevision || len(changes[0].records) > 500 {
		return s.fullWorkingSnapshotProjectionTx(ctx, tx, projectID)
	}
	keys := make([]string, 0, len(changes[0].records))
	for key := range changes[0].records {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	revision := changes[0].revision
	if revision == 0 {
		var err error
		revision, err = currentRevisionOrZero(ctx, tx, projectID)
		if err != nil {
			return workingSnapshotProjection{}, err
		}
	}
	patch, err := s.runtimeSnapshotForKeysAtRevisionTx(ctx, tx, projectID, keys, revision, changes[0].relationsMayChange)
	if err != nil {
		return workingSnapshotProjection{}, err
	}
	if data, ok := spliceWorkingSnapshotBytes(previousBytes, previousRevision, keys, patch, changes[0].relationsMayChange); ok {
		return workingSnapshotProjection{revision: patch.Revision, bytes: data}, nil
	}
	var previous RuntimeSnapshot
	if json.Unmarshal(previousBytes, &previous) != nil || previous.Schema != snapshotSchema || previous.Semantics != snapshotSemantics || previous.Revision != previousRevision {
		return s.fullWorkingSnapshotProjectionTx(ctx, tx, projectID)
	}
	previous.Revision = patch.Revision
	previous.Work.Objectives = mergeWorkingSnapshotRecords(previous.Work.Objectives, patch.Work.Objectives, keys)
	previous.Work.Attempts = mergeWorkingSnapshotRecords(previous.Work.Attempts, patch.Work.Attempts, keys)
	previous.Knowledge.Entities = mergeWorkingSnapshotRecords(previous.Knowledge.Entities, patch.Knowledge.Entities, keys)
	previous.Knowledge.Facts = mergeWorkingSnapshotRecords(previous.Knowledge.Facts, patch.Knowledge.Facts, keys)
	previous.Knowledge.Findings = mergeWorkingSnapshotRecords(previous.Knowledge.Findings, patch.Knowledge.Findings, keys)
	previous.Knowledge.Solutions = mergeWorkingSnapshotRecords(previous.Knowledge.Solutions, patch.Knowledge.Solutions, keys)
	previous.Knowledge.Evidence = mergeWorkingSnapshotRecords(previous.Knowledge.Evidence, patch.Knowledge.Evidence, keys)
	if changes[0].relationsMayChange {
		previous.Relations = patch.Relations
	}
	projection, err := projectRuntimeSnapshot(previous)
	if err != nil {
		return workingSnapshotProjection{}, err
	}
	return workingSnapshotProjection{revision: projection.Snapshot.Revision, bytes: projection.Bytes}, nil
}

func (s *Service) fullWorkingSnapshotProjectionTx(ctx context.Context, tx *sql.Tx, projectID string) (workingSnapshotProjection, error) {
	projection, err := s.ProjectRuntimeSnapshotTx(ctx, tx, projectID)
	if err != nil {
		return workingSnapshotProjection{}, err
	}
	return workingSnapshotProjection{revision: projection.Snapshot.Revision, bytes: projection.Bytes}, nil
}

func mergeWorkingSnapshotRecords[T any](previous, patch map[string]T, keys []string) map[string]T {
	for _, key := range keys {
		delete(previous, key)
	}
	if previous == nil && len(patch) > 0 {
		previous = make(map[string]T, len(patch))
	}
	for key, value := range patch {
		previous[key] = value
	}
	return previous
}
