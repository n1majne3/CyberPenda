package blackboardv2contract_test

import (
	"encoding/json"
	"testing"
)

func TestMigrationPlanClosesActionsByRemovedSourceType(t *testing.T) {
	harness := mustHarness(t)
	if err := harness.ValidateFixture("migration.plan"); err != nil {
		t.Fatalf("accepted migration plan fixture rejected: %v", err)
	}

	invalidDecisions := []string{
		`{"source":{"project":"p","type":"hypothesis","key":"hypothesis:a"},"allowed_actions":["objective"],"decision":"tentative_fact"}`,
		`{"source":{"project":"p","type":"project_directive","key":"directive:a"},"allowed_actions":["confirmed_fact"],"decision":"confirmed_fact"}`,
		`{"source":{"project":"p","type":"observation","key":"observation:a"},"allowed_actions":["objective"],"decision":"objective"}`,
	}
	for index, decision := range invalidDecisions {
		plan := `{"schema":"blackboard-v2-migration-plan/v1","source_digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","projects":[],"validation_blockers":[],"required_decisions":[` + decision + `]}`
		if err := harness.Validate("migrationPlan", []byte(plan)); err == nil {
			t.Errorf("invalid migration decision %d was accepted: %s", index, decision)
		}
	}
}

func TestSemanticHealthRejectsExecutableProposals(t *testing.T) {
	harness := mustHarness(t)
	raw, err := harness.Fixture("semantic_health.healthy_empty")
	if err != nil {
		t.Fatal(err)
	}
	var health map[string]json.RawMessage
	if err := json.Unmarshal(raw, &health); err != nil {
		t.Fatal(err)
	}
	health["proposals"] = json.RawMessage(`[{}]`)
	raw, err = json.Marshal(health)
	if err != nil {
		t.Fatal(err)
	}
	if err := harness.Validate("semanticHealth", raw); err == nil {
		t.Fatal("health schema accepted a non-empty proposal array")
	}
}
