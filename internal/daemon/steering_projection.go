package daemon

import (
	"pentest/internal/owner"
	"pentest/internal/session"
	"pentest/internal/task"
)

func steeringOutcomeFromRecord(record *owner.SteeringRecord) string {
	switch record.State {
	case owner.SteeringApplied:
		return "applied"
	case owner.SteeringFailed:
		return "failed"
	case owner.SteeringActionRequired:
		return "action_required"
	default:
		return "pending"
	}
}

func projectTaskSteeringSettlement(server *Server, record owner.SteeringRecord, state owner.SteeringState, reason owner.SteeringFailureReason, message string) {
	payload := task.EventPayload{
		"request_id": record.RequestID, "session_id": record.SessionID, "mode": string(record.Mode),
		"outcome": steeringOutcomeFromRecord(&record), "error_code": string(reason), "error": message,
		"model_provider_id": record.ModelProviderID, "model": record.Model,
		"requested_reasoning_effort": record.RequestedReasoningEffort,
	}
	phase := "steering_failed"
	if state == owner.SteeringActionRequired {
		phase = "steering_action_required"
	}
	payload["phase"] = phase
	_, _ = server.tasks.AppendEvent(record.OwnerID, task.EventKindSteering, payload)
}

func projectSessionSteeringSettlement(server *Server, record owner.SteeringRecord, state owner.SteeringState, reason owner.SteeringFailureReason, message string) {
	payload := session.EventPayload{
		"request_id": record.RequestID, "session_id": record.SessionID, "mode": string(record.Mode),
		"outcome": steeringOutcomeFromRecord(&record), "error_code": string(reason), "error": message,
		"model_provider_id": record.ModelProviderID, "model": record.Model,
		"requested_reasoning_effort": record.RequestedReasoningEffort,
	}
	phase := "steering_failed"
	if state == owner.SteeringActionRequired {
		phase = "steering_action_required"
	}
	payload["phase"] = phase
	_, _ = server.sessions.AppendEvent(record.OwnerID, session.EventKindSteering, payload)
}

func appliedSteeringPayload(record owner.SteeringRecord, result map[string]any, phase string) task.EventPayload {
	payload := make(task.EventPayload, len(result)+8)
	for key, value := range result {
		payload[key] = value
	}
	payload["request_id"] = record.RequestID
	payload["session_id"] = record.SessionID
	payload["mode"] = string(record.Mode)
	payload["outcome"] = "applied"
	payload["phase"] = phase
	payload["model_provider_id"] = record.ModelProviderID
	payload["model"] = record.Model
	payload["requested_reasoning_effort"] = record.RequestedReasoningEffort
	return payload
}

func projectTaskSteeringApplied(server *Server, record owner.SteeringRecord, continuationID string, result map[string]any) {
	payload := appliedSteeringPayload(record, result, taskSteerEventVocabulary.appliedPhase)
	payload["conversation_event_id"] = record.ConversationEventID
	if continuationID != "" {
		_, _ = server.tasks.AppendContinuationEvent(record.OwnerID, continuationID, taskSteerEventVocabulary.appliedKind, payload)
		return
	}
	_, _ = server.tasks.AppendEvent(record.OwnerID, taskSteerEventVocabulary.appliedKind, payload)
}

func projectSessionSteeringApplied(server *Server, record owner.SteeringRecord, continuationID string, result map[string]any) {
	payload := appliedSteeringPayload(record, result, sessionSteerEventVocabulary.appliedPhase)
	server.persistSessionProviderEventForContinuation(record.OwnerID, continuationID, sessionSteerEventVocabulary.appliedKind, payload)
}
