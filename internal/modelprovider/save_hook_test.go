package modelprovider_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"pentest/internal/modelprovider"
)

func TestSaveHookFailureRollsBackProviderSave(t *testing.T) {
	svc := modelprovider.NewService(newStore(t))
	failure := errors.New("hook failed")
	hook := func(context.Context, *sql.Tx, modelprovider.Provider) error { return failure }
	_, err := svc.CreateWithSaveHook(context.Background(), modelprovider.CreateRequest{
		Name: "Provider", BaseURL: "https://provider.example/v1", Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
	}, hook)
	if !errors.Is(err, failure) {
		t.Fatalf("create error = %v", err)
	}
	if _, err := svc.Get("provider"); !errors.Is(err, modelprovider.ErrNotFound) {
		t.Fatalf("create was not rolled back: %v", err)
	}
	created, err := svc.Create(modelprovider.CreateRequest{
		Name: "Provider", BaseURL: "https://provider.example/v1", Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	replacement := "https://replacement.example/v1"
	_, err = svc.UpdateWithSaveHook(context.Background(), created.ID, modelprovider.UpdateRequest{BaseURL: &replacement}, hook)
	if !errors.Is(err, failure) {
		t.Fatalf("update error = %v", err)
	}
	updated, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("get provider: %v", err)
	}
	if updated.BaseURL != "https://provider.example/v1" {
		t.Fatalf("update was not rolled back: %#v", updated)
	}
}
