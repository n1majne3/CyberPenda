package runner

import (
	"reflect"
	"testing"

	"pentest/internal/modelprovider"
)

func TestReasoningEffortsAreFixedInProviderSnapshot(t *testing.T) {
	levels := map[string][]string{"chat": {"low", "max"}, "plain": {}}
	catalog := modelprovider.Catalog{ReasoningEfforts: levels}
	snapshot := CloneGlobalModelProviderSnapshot([]modelprovider.Provider{{Catalog: catalog}})
	levels["chat"][0] = "medium"
	delete(levels, "plain")
	got := snapshot.Providers[0].Catalog.ReasoningEfforts
	if got["plain"] == nil || got["chat"][0] != "low" {
		t.Fatalf("snapshot changed with provider: %v", got)
	}
}

func TestDSHReasoningEffortsFollowEachCatalogModel(t *testing.T) {
	catalog := modelprovider.Catalog{ReasoningEfforts: map[string][]string{
		"chat": {"low", "max"}, "plain": {},
	}}
	entries := dshModelEntries([]string{"chat", "plain", "unknown"}, catalog, nil)
	if !reflect.DeepEqual(entries[0]["reasoningEfforts"], map[string]string{"low": "low", "max": "max"}) {
		t.Fatalf("wrong reasoning levels for chat: %v", entries[0])
	}
	if entries[1]["reasoningEfforts"] != false {
		t.Fatalf("plain model must disable reasoning: %v", entries[1])
	}
	if _, found := entries[2]["reasoningEfforts"]; found {
		t.Fatalf("undeclared capabilities must stay absent: %v", entries[2])
	}
}
