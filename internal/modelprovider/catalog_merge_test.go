package modelprovider_test

import (
	"errors"
	"slices"
	"testing"

	"pentest/internal/modelprovider"
)

func TestCatalogReasoningEfforts(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	p, err := svc.Create(modelprovider.CreateRequest{
		Name: "Gateway", BaseURL: "https://example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog: modelprovider.Catalog{
			Manual:           []string{"chat", "plain", "legacy"},
			ReasoningEfforts: map[string][]string{"chat": {"low", "max"}, "plain": {}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Update(p.ID, modelprovider.UpdateRequest{Catalog: &modelprovider.Catalog{Manual: p.Catalog.Manual}})
	if err != nil {
		t.Fatal(err)
	}
	levels := got.Catalog.ReasoningEfforts
	if !slices.Equal(levels["chat"], []string{"low", "max"}) || levels["plain"] == nil || len(levels) != 2 {
		t.Fatalf("saved efforts = %#v", levels)
	}
	for _, invalid := range []map[string][]string{{"chat": {"bogus"}}, {"missing": {"low"}}, {"chat": nil}} {
		_, err := svc.Update(p.ID, modelprovider.UpdateRequest{Catalog: &modelprovider.Catalog{Manual: p.Catalog.Manual, ReasoningEfforts: invalid}})
		if !errors.Is(err, modelprovider.ErrInvalidReasoningEfforts) {
			t.Fatalf("expected rejection for %v, got %v", invalid, err)
		}
	}
	got, err = svc.Update(p.ID, modelprovider.UpdateRequest{Catalog: &modelprovider.Catalog{Manual: p.Catalog.Manual, ReasoningEfforts: map[string][]string{}}})
	if err != nil || len(got.Catalog.ReasoningEfforts) != 0 {
		t.Fatalf("clear efforts = %#v, %v", got.Catalog, err)
	}
}

func TestUpdateCanClearRefreshedCatalogAndLimits(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	created, err := svc.Create(modelprovider.CreateRequest{
		Name:      "Gateway",
		BaseURL:   "https://api.example.test/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog: modelprovider.Catalog{
			Refreshed: []string{"old-model"},
			Limits: map[string]modelprovider.CatalogLimits{
				"old-model": {ContextWindow: 1000},
			},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	updated, err := svc.Update(created.ID, modelprovider.UpdateRequest{
		Catalog: &modelprovider.Catalog{
			Refreshed: []string{},
			Limits:    map[string]modelprovider.CatalogLimits{},
		},
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(updated.Catalog.Refreshed) != 0 {
		t.Fatalf("refreshed catalog = %#v", updated.Catalog.Refreshed)
	}
	if len(updated.Catalog.Limits) != 0 {
		t.Fatalf("limits = %#v", updated.Catalog.Limits)
	}
}
