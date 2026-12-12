package blackboardv2_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyBlackboardV2WritePathIsRetired(t *testing.T) {
	root := repositoryRoot(t)
	forbiddenMethods := []string{
		"func (s *Service) Apply(",
		"func (s *Service) ApplyForContinuation",
		"func (s *Service) ApplyForOperator(",
		"func (s *Service) ApplyForOwner",
		"func (s *Service) ApplyForSession",
		"func (s *Service) Checkpoint",
		"func (s *Service) FinishContinuation(",
		"func (s *Service) FinishSessionContinuation(",
		"func (s *Service) ReconcileTerminalContinuation(",
		"func (s *Service) ReconcileContinuationAttempts(",
		"func (s *Service) InterruptedAttemptCheckpoints(",
		"func (s *Service) SynchronizeContinuation(",
		"func (s *Service) ClaimTrustedSynchronization(",
		"func (s *Service) CaptureTrustedSynchronization(",
	}
	forbiddenTypes := []string{
		"type ChangeBatch struct",
		"type Change struct",
		"type ChangeResult struct",
		"type CheckpointAttemptRequest struct",
		"type FinishContinuationRequest struct",
	}
	err := filepath.WalkDir(filepath.Join(root, "internal/blackboardv2"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(body)
		for _, forbidden := range append(forbiddenMethods, forbiddenTypes...) {
			if strings.Contains(text, forbidden) {
				t.Errorf("legacy semantic write symbol %q remains in %s", forbidden, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan blackboardv2 production files: %v", err)
	}

	forbiddenRoutes := []string{
		"POST /api/v2/projects/{id}/blackboard/changes",
		"POST /api/v2/projects/{id}/blackboard/evidence:retain",
		"POST /api/v2/projects/{id}/blackboard/attempts/{attempt_action}",
		"POST /api/v2/projects/{id}/continuation:finish",
		"POST /api/v2/sessions/{id}/blackboard/changes",
		"POST /api/v2/sessions/{id}/blackboard/attempts/{attempt_action}",
		"POST /api/v2/sessions/{id}/continuation:finish",
	}
	err = filepath.WalkDir(filepath.Join(root, "internal/daemon"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, forbidden := range forbiddenRoutes {
			if strings.Contains(string(body), forbidden) {
				t.Errorf("legacy semantic write route %q remains in %s", forbidden, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan daemon production files: %v", err)
	}

	var tools struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	raw, err := os.ReadFile(filepath.Join(root, "internal/blackboardv2contract/contractdata/trusted-tools.json"))
	if err != nil {
		t.Fatalf("read trusted tool catalog: %v", err)
	}
	if err := json.Unmarshal(raw, &tools); err != nil {
		t.Fatalf("decode trusted tool catalog: %v", err)
	}
	for _, tool := range tools.Tools {
		switch tool.Name {
		case "blackboard_change", "blackboard_record_attempt_result", "blackboard_retain_evidence", "blackboard_checkpoint_attempt", "blackboard_finish":
			t.Errorf("legacy trusted write tool %q remains", tool.Name)
		}
	}
	forbiddenRuntimeSymbols := []string{
		"ProviderSessionAttemptResult",
		"SetAttemptResultSink",
		"SetAttemptResultValidationFailureSink",
		"pentest/internal/blackboardconclusion",
		"runtime-attempt-result/v1",
	}
	for _, directory := range []string{"internal/runtime", "internal/testsupport/fakeprovider"} {
		err = filepath.WalkDir(filepath.Join(root, directory), func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, forbidden := range forbiddenRuntimeSymbols {
				if strings.Contains(string(body), forbidden) {
					t.Errorf("legacy Runtime semantic write symbol %q remains in %s", forbidden, path)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s production files: %v", directory, err)
		}
	}

	forbiddenBridgeSymbols := []string{
		"claude/attempt_result",
		"attempt_result:",
		"extractAttemptResultJSON",
	}
	for _, relative := range []string{
		"cmd/pentest-claude-sdk-bridge/bridge.mjs",
		"cmd/pentest-claude-sdk-bridge/main.mjs",
	} {
		body, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		for _, forbidden := range forbiddenBridgeSymbols {
			if strings.Contains(string(body), forbidden) {
				t.Errorf("legacy Runtime semantic write bridge symbol %q remains in %s", forbidden, relative)
			}
		}
	}

	forbiddenSchemaSymbols := []string{
		"blackboard_v2_continuation_finishes",
		"blackboard_v2_sync_delivery_receipts",
		"blackboard_v2_session_finish_receipts",
		"blackboard_v2_session_idempotency_receipts",
		"blackboard_v2_attempt_origins",
		"blackboard_v2_operator_attempt_origins",
	}
	for _, relative := range []string{
		"internal/store/schema_blackboard.go",
		"internal/store/schema_constraints.go",
	} {
		body, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		for _, forbidden := range forbiddenSchemaSymbols {
			if strings.Contains(string(body), forbidden) {
				t.Errorf("legacy write schema symbol %q remains in %s", forbidden, relative)
			}
		}
	}

	forbiddenGrantSymbols := []string{
		"func (s *GrantStore) Finish(",
		"ErrGrantAlreadyFinished",
		"ErrCodeContinuationOpenAttempts",
		"ErrCodeContinuationFinishConflict",
	}
	for _, relative := range []string{
		"internal/projectinterface/grant.go",
		"internal/projectinterface/grant_queries.go",
		"internal/projectinterface/errors.go",
	} {
		body, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		for _, forbidden := range forbiddenGrantSymbols {
			if strings.Contains(string(body), forbidden) {
				t.Errorf("legacy Finish symbol %q remains in %s", forbidden, relative)
			}
		}
	}

	forbiddenContinuitySymbols := []string{
		"blackboard_reconciliation_status",
		"blackboard_reconciliation_mutation_id",
		"blackboard_reconciled_at",
		"BlackboardReconciliationStatus",
		"ContinuationReconciler",
		"MarkContinuationReconciliation",
		"ReconciliationStatus",
	}
	for _, relative := range []string{
		"internal/store/schema_core.go",
		"internal/task/task.go",
		"internal/task/task_runtime_model.go",
		"internal/task/task_continuation_launch.go",
		"internal/task/task_continuation_store.go",
		"internal/task/task_restart_recovery.go",
	} {
		body, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		for _, forbidden := range forbiddenContinuitySymbols {
			if strings.Contains(string(body), forbidden) {
				t.Errorf("legacy reconciliation symbol %q remains in %s", forbidden, relative)
			}
		}
	}

}
