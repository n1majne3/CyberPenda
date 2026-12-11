package daemon

import (
	"errors"
	"net/http"
	"strings"

	"pentest/internal/blackboardv2"
	"pentest/internal/blackboardv2input"
	"pentest/internal/task"
)

// handleDisabledTaskOutputEvidenceRetain is an operator-only promotion seam.
// It selects one Disabled Task Workdir file without granting or synchronizing
// Blackboard state to that Task's Runtime.
func (server *Server) handleDisabledTaskOutputEvidenceRetain(response http.ResponseWriter, request *http.Request) {
	principal, authErr := server.authenticateBlackboardV2(request)
	if authErr != nil {
		writeBlackboardV2Error(response, authErr)
		return
	}
	if !principal.operator {
		writeBlackboardV2Error(response, blackboardV2HTTPError("authority_denied", "authenticated operator authority is required", "authorization"))
		return
	}
	selectedTaskID := strings.TrimSpace(request.PathValue("task_id"))
	found, err := server.tasks.Get(selectedTaskID)
	if errors.Is(err, task.ErrNotFound) {
		writeBlackboardV2Error(response, blackboardV2HTTPError("not_found", "Task was not found in this Project", "path.task_id"))
		return
	}
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	if found.ProjectID != principal.projectID {
		writeBlackboardV2Error(response, blackboardV2HTTPError("not_found", "Task was not found in this Project", "path.task_id"))
		return
	}
	if found.RunControls.BlackboardMode != task.BlackboardModeDisabled {
		writeBlackboardV2Error(response, blackboardV2HTTPError("semantic_validation", "selected output retention requires a Disabled Task", "path.task_id"))
		return
	}
	continuation, err := server.tasks.LatestContinuation(found.ID)
	if err != nil {
		writeBlackboardV2Error(response, asBlackboardV2Error(err))
		return
	}
	if continuation == nil {
		writeBlackboardV2Error(response, blackboardV2HTTPError("not_found", "Disabled Task has no source Continuation", "path.task_id"))
		return
	}
	idempotencyKey, keyErr := requireBlackboardV2IdempotencyKey(request)
	if keyErr != nil {
		writeBlackboardV2Error(response, keyErr)
		return
	}
	contractRaw, decodeErr := prepareBlackboardV2HTTPContractJSON(request, map[string]string{"idempotency_key": idempotencyKey})
	if decodeErr != nil {
		writeBlackboardV2Error(response, decodeErr)
		return
	}
	var retain blackboardv2.RetainEvidenceRequest
	if contractErr := blackboardv2input.DecodeContractInput("retainEvidenceRequest", contractRaw, &retain); contractErr != nil {
		writeBlackboardV2Error(response, contractErr)
		return
	}
	result, retainErr := server.blackboardV2.RetainTaskEvidenceForOperator(
		request.Context(), principal.projectID, found.ID, continuation.ID, principal.actorID, retain,
	)
	if retainErr != nil {
		if server.logger != nil {
			server.logger.Printf("operator Disabled output retention failed project=%s task=%s: %v", principal.projectID, found.ID, retainErr)
		}
		writeBlackboardV2Error(response, asBlackboardV2Error(retainErr))
		return
	}
	writeBlackboardV2Success(response, result)
}
