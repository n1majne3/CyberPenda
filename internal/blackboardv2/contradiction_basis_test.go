package blackboardv2_test

import (
	"context"
	"testing"

	"pentest/internal/blackboardv2"
)

func applyOperator(t *testing.T, fixture evidenceV2Fixture, idempotencyKey string, changes ...blackboardv2.Change) error {
	t.Helper()
	_, err := fixture.service.Apply(context.Background(), fixture.projectID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: idempotencyKey, Changes: changes,
	})
	return err
}

func createFact(key, summary, confidence string) blackboardv2.Change {
	return blackboardv2.Change{Op: "create", Key: key, Type: "fact", Record: blackboardv2.FactRecord{
		Category: "authentication", Summary: summary, Confidence: confidence, ScopeStatus: "in_scope",
	}}
}

// A confirmed Fact that another Fact contradicts must stop backing a confirmed
// conclusion. The dependent conclusion must be demoted in the same batch that
// records the contradiction.
func TestContradictedSupportingFactForcesDependentRevalidation(t *testing.T) {
	fixture := newEvidenceV2Fixture(t, "Contradiction basis")
	if err := applyOperator(t, fixture, "seed-supported", []blackboardv2.Change{
		createFact("fact:base", "The service exposes an administrative API", "confirmed"),
		createFact("fact:downstream", "Administrative authentication is optional", "tentative"),
		{Op: "relate", From: "fact:base", Relation: "supports", To: "fact:downstream"},
		{Op: "transition", Key: "fact:downstream", Version: 1, Status: "confirmed"},
	}...); err != nil {
		t.Fatalf("seed supported Fact chain: %v", err)
	}

	contradiction := []blackboardv2.Change{
		createFact("fact:counter", "The administrative API refused every unauthenticated request", "confirmed"),
		{Op: "relate", From: "fact:counter", Relation: "contradicts", To: "fact:base", Reason: "The second endpoint did not reproduce the earlier behavior"},
	}
	if err := applyOperator(t, fixture, "contradict-base-without-demotion", contradiction...); !isSemanticCode(err, "semantic_validation") {
		t.Fatalf("contradiction without dependent demotion error = %#v, want semantic_validation", err)
	}

	demoteAndContradict := append([]blackboardv2.Change{
		{Op: "transition", Key: "fact:downstream", Version: 2, Status: "tentative"},
	}, contradiction...)
	if err := applyOperator(t, fixture, "contradict-base-with-demotion", demoteAndContradict...); err != nil {
		t.Fatalf("contradiction with dependent demotion: %v", err)
	}

	current, err := fixture.service.ReadCurrent(context.Background(), fixture.projectID, "fact:downstream")
	if err != nil {
		t.Fatalf("read demoted dependent Fact: %v", err)
	}
	if current.Record.Confidence != "tentative" || current.Version != 3 {
		t.Fatalf("demoted dependent Fact = %#v, want tentative at version 3", current)
	}
	history, err := fixture.service.ReadHistory(context.Background(), fixture.projectID, "fact:downstream", blackboardv2.HistoryOptions{})
	if err != nil {
		t.Fatalf("read demoted dependent history: %v", err)
	}
	if len(history.Items) == 0 {
		t.Fatalf("demotion must retain prior versions: %#v", history.Items)
	}
	confirmedRetained := false
	for _, item := range history.Items {
		if item.Record != nil && item.Record.Confidence == "confirmed" {
			confirmedRetained = true
		}
	}
	if !confirmedRetained {
		t.Fatalf("demotion must retain the confirmed version in history: %#v", history.Items)
	}
}

// A contradiction recorded from the disputed Fact (rather than toward it) must
// also invalidate its role as a supporting basis.
func TestFactIssuingContradictionLosesSupportBasis(t *testing.T) {
	fixture := newEvidenceV2Fixture(t, "Contradiction source side")
	if err := applyOperator(t, fixture, "seed-source-side", []blackboardv2.Change{
		createFact("fact:base", "The login form reflects user input", "confirmed"),
		createFact("fact:downstream", "The login form is vulnerable to reflected cross-site scripting", "tentative"),
		{Op: "relate", From: "fact:base", Relation: "supports", To: "fact:downstream"},
		{Op: "transition", Key: "fact:downstream", Version: 1, Status: "confirmed"},
	}...); err != nil {
		t.Fatalf("seed source-side Fact chain: %v", err)
	}
	if err := applyOperator(t, fixture, "base-disagrees-with-observation", []blackboardv2.Change{
		createFact("fact:counter", "A second observation showed the input was escaped", "tentative"),
		{Op: "relate", From: "fact:base", Relation: "contradicts", To: "fact:counter", Reason: "The observations disagree"},
	}...); !isSemanticCode(err, "semantic_validation") {
		t.Fatalf("source-side contradiction error = %#v, want semantic_validation", err)
	}
}

// Two confirmed Facts may disagree without any dependent conclusion. Health
// reports that conflict; the contradiction itself is not rejected.
func TestStandaloneContradictionBetweenConfirmedFactsIsAllowed(t *testing.T) {
	fixture := newEvidenceV2Fixture(t, "Standalone contradiction")
	if err := applyOperator(t, fixture, "seed-standalone-contradiction", []blackboardv2.Change{
		createFact("fact:left", "The endpoint accepts JSON", "confirmed"),
		createFact("fact:right", "The endpoint rejects JSON", "confirmed"),
		{Op: "relate", From: "fact:left", Relation: "contradicts", To: "fact:right", Reason: "The two observations disagree"},
	}...); err != nil {
		t.Fatalf("standalone contradiction: %v", err)
	}
}

// A contradicted Fact must not satisfy the Runtime confirmation basis check.
func TestContradictedFactIsNotARuntimeConfirmationBasis(t *testing.T) {
	fixture := newEvidenceV2Fixture(t, "Runtime contradiction basis")
	ctx := context.Background()
	if err := applyOperator(t, fixture, "seed-runtime-contradiction", []blackboardv2.Change{
		createFact("fact:base", "The API accepts unauthenticated reads", "confirmed"),
		createFact("fact:counter", "The API rejects unauthenticated reads", "tentative"),
		{Op: "relate", From: "fact:counter", Relation: "contradicts", To: "fact:base", Reason: "The later observation disagrees"},
		createFact("fact:runtime-target", "The API returns inventory data without authentication", "tentative"),
	}...); err != nil {
		t.Fatalf("seed Runtime contradiction basis: %v", err)
	}
	confirm := blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "confirm-from-contradicted-support",
		Changes: []blackboardv2.Change{
			{Op: "relate", From: "fact:base", Relation: "supports", To: "fact:runtime-target"},
			{Op: "transition", Key: "fact:runtime-target", Version: 1, Status: "confirmed"},
		},
	}
	if _, err := fixture.service.ApplyForContinuation(ctx, fixture.projectID, fixture.continuationID, confirm); !isSemanticCode(err, "semantic_validation") {
		t.Fatalf("Runtime confirmation from contested Fact error = %#v, want semantic_validation", err)
	}

	if err := applyOperator(t, fixture, "clear-contradiction", []blackboardv2.Change{
		{Op: "unrelate", From: "fact:counter", Relation: "contradicts", To: "fact:base", Version: 1},
	}...); err != nil {
		t.Fatalf("clear contradiction: %v", err)
	}
	if _, err := fixture.service.ApplyForContinuation(ctx, fixture.projectID, fixture.continuationID, confirm); err != nil {
		t.Fatalf("Runtime confirmation after clearing the contradiction: %v", err)
	}
}
