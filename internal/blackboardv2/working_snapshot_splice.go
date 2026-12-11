package blackboardv2

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
)

type snapshotByteReplacement struct {
	start int
	end   int
	value []byte
}

type workingSnapshotSplicePatch struct {
	key   string
	value []byte
}

type workingSnapshotLayout struct {
	revisionStart  int
	revisionEnd    int
	relationsStart int
	relationsEnd   int
}

func spliceWorkingSnapshotBytes(previousBytes []byte, previousRevision int, keys []string, patch RuntimeSnapshot, relationsMayChange bool) ([]byte, bool) {
	layout, ok := scanWorkingSnapshotLayout(previousBytes, relationsMayChange)
	if !ok {
		return nil, false
	}
	revision, err := strconv.Atoi(string(previousBytes[layout.revisionStart:layout.revisionEnd]))
	if err != nil || revision != previousRevision {
		return nil, false
	}
	patches, ok := collectWorkingSnapshotSplicePatches(patch, keys)
	if !ok {
		return nil, false
	}
	replacements := make([]snapshotByteReplacement, 0, len(patches)+2)
	replacements = append(replacements, snapshotByteReplacement{
		start: layout.revisionStart,
		end:   layout.revisionEnd,
		value: []byte(strconv.Itoa(patch.Revision)),
	})
	if relationsMayChange {
		relations, err := json.Marshal(patch.Relations)
		if err != nil {
			return nil, false
		}
		replacements = append(replacements, snapshotByteReplacement{start: layout.relationsStart, end: layout.relationsEnd, value: relations})
	}
	for _, item := range patches {
		valueStart, valueEnd, found := findSnapshotRecordValue(previousBytes, item.key)
		if !found {
			return nil, false
		}
		replacements = append(replacements, snapshotByteReplacement{start: valueStart, end: valueEnd, value: item.value})
	}
	sort.Slice(replacements, func(i, j int) bool { return replacements[i].start < replacements[j].start })
	size := len(previousBytes)
	position := 0
	for _, replacement := range replacements {
		if replacement.start < position {
			return nil, false
		}
		size += len(replacement.value) - (replacement.end - replacement.start)
		position = replacement.end
	}
	out := make([]byte, 0, size)
	position = 0
	for _, replacement := range replacements {
		out = append(out, previousBytes[position:replacement.start]...)
		out = append(out, replacement.value...)
		position = replacement.end
	}
	out = append(out, previousBytes[position:]...)
	return out, true
}

func collectWorkingSnapshotSplicePatches(patch RuntimeSnapshot, keys []string) ([]workingSnapshotSplicePatch, bool) {
	patches := make([]workingSnapshotSplicePatch, 0, len(keys))
	for _, key := range keys {
		value, found := findWorkingSnapshotPatchValue(patch, key)
		if !found {
			return nil, false
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, false
		}
		patches = append(patches, workingSnapshotSplicePatch{key: key, value: raw})
	}
	return patches, true
}

func findWorkingSnapshotPatchValue(patch RuntimeSnapshot, key string) (any, bool) {
	if value, ok := patch.Work.Objectives[key]; ok {
		return value, true
	}
	if value, ok := patch.Work.Attempts[key]; ok {
		return value, true
	}
	if value, ok := patch.Knowledge.Entities[key]; ok {
		return value, true
	}
	if value, ok := patch.Knowledge.Facts[key]; ok {
		return value, true
	}
	if value, ok := patch.Knowledge.Findings[key]; ok {
		return value, true
	}
	if value, ok := patch.Knowledge.Solutions[key]; ok {
		return value, true
	}
	if value, ok := patch.Knowledge.Evidence[key]; ok {
		return value, true
	}
	return nil, false
}

func scanWorkingSnapshotLayout(data []byte, needRelations bool) (workingSnapshotLayout, bool) {
	layout := workingSnapshotLayout{}
	prefix := `{"schema":` + strconv.Quote(snapshotSchema) + `,"semantics":` + strconv.Quote(snapshotSemantics) + `,"revision":`
	if !bytes.HasPrefix(data, []byte(prefix)) {
		return layout, false
	}
	relativeWork := bytes.Index(data[len(prefix):], []byte(`,"work":`))
	if relativeWork < 0 {
		return layout, false
	}
	layout.revisionStart = len(prefix)
	layout.revisionEnd = len(prefix) + relativeWork
	if needRelations {
		relations := bytes.Index(data, []byte(`"relations":[`))
		if relations < 0 {
			return layout, false
		}
		layout.relationsStart = relations + len(`"relations":[`) - 1
		layout.relationsEnd = len(data) - 1
		if layout.relationsEnd <= layout.relationsStart || data[layout.relationsEnd] != '}' {
			return workingSnapshotLayout{}, false
		}
	}
	return layout, true
}

func findSnapshotRecordValue(data []byte, key string) (int, int, bool) {
	if isSnapshotSectionKey(key) {
		return 0, 0, false
	}
	encodedKey, err := json.Marshal(key)
	if err != nil {
		return 0, 0, false
	}
	needle := make([]byte, 0, len(encodedKey)+1)
	needle = append(needle, encodedKey...)
	needle = append(needle, ':')
	index := bytes.Index(data, needle)
	if index < 1 || (data[index-1] != ',' && data[index-1] != '{') {
		return 0, 0, false
	}
	valueStart := index + len(needle)
	if valueStart >= len(data) || data[valueStart] != '{' {
		return 0, 0, false
	}
	valueEnd, ok := scanJSONComposite(data, valueStart)
	return valueStart, valueEnd, ok
}

func isSnapshotSectionKey(key string) bool {
	switch key {
	case "work", "knowledge", "objectives", "attempts", "entities", "facts", "findings", "solutions", "evidence":
		return true
	default:
		return false
	}
}

func scanJSONComposite(data []byte, start int) (int, bool) {
	depth := 0
	for position := start; position < len(data); position++ {
		switch data[position] {
		case '"':
			end, ok := scanJSONString(data, position)
			if !ok {
				return 0, false
			}
			position = end - 1
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return position + 1, true
			}
			if depth < 0 {
				return 0, false
			}
		}
	}
	return 0, false
}

func scanJSONString(data []byte, start int) (int, bool) {
	if start >= len(data) || data[start] != '"' {
		return 0, false
	}
	for position := start + 1; position < len(data); position++ {
		switch data[position] {
		case '"':
			return position + 1, true
		case '\\':
			position++
		}
	}
	return 0, false
}
