package modelprovider_test

import (
	"testing"

	"pentest/internal/modelprovider"
)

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
