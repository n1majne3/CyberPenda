package daemon

import (
	"context"

	"pentest/internal/owner"
	"pentest/internal/session"
	"pentest/internal/task"
)

func (server *Server) triggerAcceptedSteeringDispatch(adapter *steeringAdapter) {
	pending, err := server.steering.OldestPending(adapter.kind, adapter.id)
	if err != nil || pending == nil {
		return
	}
	server.enqueueAcceptedSteeringDispatch(adapter)
}
func (server *Server) recoverAcceptedSteering(ctx context.Context) {
	records, err := server.steering.NonTerminal()
	if err != nil {
		server.logger.Printf("Accepted Steering recovery: %v", err)
		return
	}
	for _, record := range records {
		if record.State == owner.SteeringDispatchStarted {
			server.settleOwnerSteeringRecord(ctx, record, owner.SteeringActionRequired, owner.SteeringReasonDeliveryAmbiguous, "provider delivery outcome is unknown after daemon restart")
			continue
		}
		if record.OwnerKind == owner.KindTask {
			server.recoverTaskPendingSteering(ctx, record)
			continue
		}
		server.recoverSessionPendingSteering(ctx, record)
	}
}

func (server *Server) recoverTaskPendingSteering(ctx context.Context, record owner.SteeringRecord) {
	found, err := server.tasks.Get(record.OwnerID)
	if err != nil {
		server.settleOwnerSteeringRecord(ctx, record, owner.SteeringFailed, owner.SteeringReasonOwnerStateChanged, "Task is no longer available for accepted steering")
		return
	}
	switch {
	case found.Status == task.StatusRunning || found.Status == task.StatusPaused:
		if _, bound := server.providerSessions.get(record.OwnerID); bound {
			server.enqueueAcceptedSteeringDispatch(taskSteeringAdapter(server, record.OwnerID, server.taskWorkingGraphSettlementForID(record.OwnerID)))
		} else {
			server.settleUnboundSteering(ctx, record)
		}
	case found.Status == task.StatusStopped:
		server.settleOwnerSteeringRecord(ctx, record, owner.SteeringFailed, owner.SteeringReasonOwnerStopped, "Task was stopped before the accepted steering dispatched")
	case found.Status == task.StatusFailed:
		server.settleOwnerSteeringRecord(ctx, record, owner.SteeringFailed, owner.SteeringReasonOwnerRuntimeLost, "Task Runtime was lost before the accepted steering dispatched")
	case found.Status == task.StatusCompleted:
		server.settleOwnerSteeringRecord(ctx, record, owner.SteeringFailed, owner.SteeringReasonOwnerFinished, "Task finished before the accepted steering dispatched")
	default:
		server.settleUnboundSteering(ctx, record)
	}
}

func (server *Server) settleUnboundSteering(ctx context.Context, record owner.SteeringRecord) {
	server.settleOwnerSteeringRecord(ctx, record, owner.SteeringFailed, owner.SteeringReasonOwnerRuntimeLost,
		"The original Runtime could not be recovered after restart. The message was not sent.")
}

func (server *Server) recoverSessionPendingSteering(ctx context.Context, record owner.SteeringRecord) {
	found, err := server.sessions.Get(record.OwnerID)
	if err != nil {
		server.settleOwnerSteeringRecord(ctx, record, owner.SteeringFailed, owner.SteeringReasonOwnerStateChanged, "Session is no longer available for accepted steering")
		return
	}
	switch {
	case found.Lifecycle == session.LifecycleOpen:
		if _, bound := server.sessionProviderSessions.get(record.OwnerID); bound {
			server.enqueueAcceptedSteeringDispatch(sessionSteeringAdapter(server, record.OwnerID, server.sessionWorkingGraphSettlementForID(record.OwnerID)))
		} else {
			server.settleUnboundSteering(ctx, record)
		}
	default:
		server.settleOwnerSteeringRecord(ctx, record, owner.SteeringFailed, owner.SteeringReasonOwnerArchived, "Session was archived before the accepted steering dispatched")
	}
}
func (server *Server) settleOwnerSteeringRecord(ctx context.Context, record owner.SteeringRecord, state owner.SteeringState, reason owner.SteeringFailureReason, message string) {
	adapter := server.steeringAdapterFor(record)
	server.settleSteeringRecord(ctx, adapter, record, state, reason, message)
}
func (server *Server) taskWorkingGraphSettlementForID(taskID string) providerControlSettlement {
	return func(ctx context.Context, wait bool) (bool, error) {
		found, err := server.tasks.Get(taskID)
		if err != nil {
			return false, err
		}
		if found.RunControls.BlackboardMode != task.BlackboardModeWorkingGraph {
			return true, nil
		}
		return server.taskWorkingGraphSettlement(found)(ctx, wait)
	}
}

func (server *Server) sessionWorkingGraphSettlementForID(sessionID string) providerControlSettlement {
	return server.sessionWorkingGraphSettlement(sessionID, true)
}

func (server *Server) steeringAdapterFor(record owner.SteeringRecord) *steeringAdapter {
	if record.OwnerKind == owner.KindTask {
		return taskSteeringAdapter(server, record.OwnerID, server.taskWorkingGraphSettlementForID(record.OwnerID))
	}
	return sessionSteeringAdapter(server, record.OwnerID, server.sessionWorkingGraphSettlementForID(record.OwnerID))
}
