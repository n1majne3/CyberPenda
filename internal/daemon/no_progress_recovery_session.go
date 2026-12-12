package daemon

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
	"pentest/internal/session"
	"pentest/internal/steering"
)

func (server *Server) latestAppliedSessionTurnSelectionTimed(sessionID string, provider runtimeprofile.Provider) (runtime.ProviderSessionRequest, time.Time, bool) {
	latest, err := server.sessions.LatestAppliedTurnSelectionEvent(sessionID)
	if err != nil || latest == nil {
		return runtime.ProviderSessionRequest{}, time.Time{}, false
	}
	providerID, _ := latest.Payload["model_provider_id"].(string)
	model, _ := latest.Payload["model"].(string)
	effort, _ := latest.Payload["requested_reasoning_effort"].(string)
	if effort == "" {
		effort, _ = latest.Payload["reasoning_effort"].(string)
	}
	if strings.TrimSpace(providerID) == "" && strings.TrimSpace(model) == "" && strings.TrimSpace(effort) == "" {
		return runtime.ProviderSessionRequest{}, time.Time{}, false
	}
	requested, err := runtimeprofile.ResolveRequestedReasoningEffortForProvider(provider, effort, "", "")
	if err != nil {
		return runtime.ProviderSessionRequest{}, time.Time{}, false
	}
	return runtime.ProviderSessionRequest{
		ModelProviderID:          strings.TrimSpace(providerID),
		Model:                    strings.TrimSpace(model),
		RequestedReasoningEffort: string(requested),
	}, latest.CreatedAt, true
}

func (server *Server) activeSessionTurnSelectionForRecovery(found session.Session) (runtime.ProviderSessionRequest, error) {
	convSelection, convAt, convOK := server.latestAppliedSessionTurnSelectionTimed(found.ID, runtimeprofile.Provider(found.RuntimeControls.RuntimeProvider))
	var version *session.RuntimeConfigVersion
	active, err := server.sessions.ActiveContinuation(found.ID)
	if err != nil {
		return runtime.ProviderSessionRequest{}, err
	}
	if active != nil && active.RuntimeConfigID != "" {
		version, err = server.sessions.RuntimeConfigVersion(found.ID, active.RuntimeConfigID)
	} else {
		version, err = server.sessions.LatestRuntimeConfig(found.ID)
	}
	if err != nil {
		return runtime.ProviderSessionRequest{}, err
	}
	if version == nil {
		if convOK {
			return convSelection, nil
		}
		return runtime.ProviderSessionRequest{}, fmt.Errorf("runtime configuration snapshot is missing")
	}
	configSelection, configAt, err := selectionFromRuntimeConfigSnapshot(version.Config, version.CreatedAt)
	if err != nil {
		if convOK {
			return convSelection, nil
		}
		return runtime.ProviderSessionRequest{}, err
	}
	if convOK && !convAt.IsZero() && (configAt.IsZero() || convAt.After(configAt)) {
		return convSelection, nil
	}
	return configSelection, nil
}

func (server *Server) acceptSessionNoProgressRecoverySteering(ctx context.Context, found session.Session, state *noProgressRecoveryState) error {
	boundSession, bound := server.sessionProviderSessions.get(found.ID)
	if !bound || boundSession == nil {
		return fmt.Errorf("provider session is unavailable")
	}
	active, err := server.sessions.ActiveContinuation(found.ID)
	if err != nil {
		return err
	}
	if active == nil {
		return fmt.Errorf("Session continuation is unavailable")
	}
	selection, err := server.activeSessionTurnSelectionForRecovery(found)
	if err != nil {
		return err
	}
	provider := runtimeprofile.Provider(active.RuntimeProvider)
	settlement := server.sessionWorkingGraphSettlementForID(found.ID)
	prepared, err := prepareNoProgressRecoverySteer(ctx, boundSession, provider, settlement)
	if err != nil {
		return err
	}
	requestID := fmt.Sprintf("%s%d-%d-%d", noProgressRecoveryRequestPrefix, time.Now().UnixNano(), state.requestSeq, state.cursor)
	conversationPayload := session.EventPayload{
		"role": "user", "text": noProgressRecoveryMessage, "request_id": requestID,
		"delivery": "native_steer", "outcome": "pending", "mode": string(prepared.Mode),
		"session_id": boundSession.SessionID(), "submitted_by": "runtime-no-progress-watchdog",
		"continuation_id":   active.ID,
		"model_provider_id": selection.ModelProviderID, "model": selection.Model,
		"requested_reasoning_effort": selection.RequestedReasoningEffort,
	}
	if prepared.ExpectedProviderTurnID != "" {
		conversationPayload["provider_turn_id"] = prepared.ExpectedProviderTurnID
	}
	release := server.steering.AcquireRequest(owner.KindSession, found.ID, requestID)
	defer release()
	_, _, err = server.acceptSteeringOrReplay(ctx, sessionSteeringAdapter(server, found.ID, settlement), steering.AcceptRequest{
		RequestID:                requestID,
		ClientSelectionIdentity:  canonicalSteeringClientSelectionIdentity(selection.ModelProviderID, selection.Model, selection.RequestedReasoningEffort),
		OperatorMessage:          noProgressRecoveryMessage,
		Message:                  noProgressRecoveryMessage,
		Mode:                     owner.SteeringMode(prepared.Mode),
		ModelProviderID:          selection.ModelProviderID,
		Model:                    selection.Model,
		RequestedReasoningEffort: selection.RequestedReasoningEffort,
		SessionID:                boundSession.SessionID(),
		ExpectedProviderTurnID:   prepared.ExpectedProviderTurnID,
	}, func(tx *sql.Tx) (string, error) {
		event, eventErr := server.sessions.AppendEventTx(tx, found.ID, session.EventKindConversation, conversationPayload)
		if eventErr != nil {
			return "", eventErr
		}
		return event.ID, nil
	})
	return err
}
