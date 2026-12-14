package daemon

import (
	"sort"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeconfig"
	"pentest/internal/runtimeprofile"
	"pentest/internal/session"
	"pentest/internal/task"
)

func (server *Server) decorateSession(found session.Session) (session.Session, error) {
	decorated, err := server.decorateSessions([]session.Session{found})
	if err != nil {
		return session.Session{}, err
	}
	result := decorated[0]
	controls := &result.RuntimeControls
	controls.Deliveries, err = server.steering.Deliveries(owner.KindSession, found.ID)
	if provider, ok := server.sessionProviderSessions.get(found.ID); ok && controls.NextTurnAvailable && controls.TurnSelection != nil && len(controls.ProviderPermissions) == 0 {
		addQueueActions(controls.Deliveries, provider, runtimeprofile.Provider(controls.RuntimeProvider), task.TurnSelection(*controls.TurnSelection))
	}
	return result, err
}

func (server *Server) decorateSessionFromData(found session.Session, data session.DecorationData, steeringControl steeringControlProjection) (session.Session, error) {
	active, latest := data.Active, data.Latest
	if active != nil {
		active.NativeRecovery = server.continuationNativeRecoveryJSON(active.ID)
	}
	if latest != nil {
		latest.NativeRecovery = server.continuationNativeRecoveryJSON(latest.ID)
	}
	snapshot, snapshotErr := decodeRuntimeSnapshot(data.Config)
	found.ActiveContinuation, found.LatestContinuation = active, latest
	provider := ""
	if latest != nil {
		provider = latest.RuntimeProvider
	}
	bound, isBound := server.sessionProviderSessions.get(found.ID)
	harnessActive := server.sessionHarness != nil && server.sessionHarness.IsActive(found.ID)
	found.RuntimeActivity = computeSessionRuntimeActivityState(active, bound, isBound, harnessActive)

	controls := session.RuntimeControls{
		RuntimeProvider: provider,
		// An open Session without a live Runtime accepts a new message to start
		// its replacement Runtime. A bound Runtime overrides this with its
		// provider-native SendTurn capability below.
		QueueSteerAvailable: found.Lifecycle == session.LifecycleOpen,
	}
	_, runtimeSupported := server.runtimePlugins.Get(provider)
	controls.QueueSteerAvailable = controls.QueueSteerAvailable && runtimeSupported
	if latest != nil {
		controls.NativeSessionCaptured = latest.NativeSessionID != "" || latest.NativeSessionPath != ""
		selectionErr := snapshotErr
		profile := runtimeprofile.Profile{}
		if selectionErr == nil {
			profile, selectionErr = runtimeProfileFromDecodedSnapshot(snapshot)
		}
		selection := runtime.ProviderSessionRequest{}
		if selectionErr == nil {
			selection, selectionErr = sessionSelection(profile, data.Config, sessionRuntimeInput{})
		}
		if selectionErr == nil {
			controls.TurnSelection = &session.RuntimeTurnSelection{
				ModelProviderID: selection.ModelProviderID, Model: selection.Model,
				ReasoningEffort: selection.RequestedReasoningEffort,
			}
		}
		controls.NativeResumeAvailable = runtimeSupported && active == nil && controls.NativeSessionCaptured && provider != string(runtimeprofile.ProviderFake)
	}
	controls.NativeSteerRequestID = steeringControl.requestID
	controls.NativeSteerState = steeringControl.state
	controls.NativeSteerErrorCode = steeringControl.errorCode
	controls.NativeSteerError = steeringControl.error
	if isBound {
		capabilities := bound.Capabilities()
		controls.NextTurnAvailable = active != nil && harnessActive && found.Lifecycle == session.LifecycleOpen && canQueueNextTurn(bound)
		controls.QueueSteerAvailable = capabilities.SendTurn
		if mode, modeErr := nativeSteerModeForSession(bound, runtimeprofile.Provider(provider), false); modeErr == nil {
			controls.NativeSteerAvailable = true
			controls.NativeSteerMode = string(mode)
			controls.InterruptSteerAvailable = capabilities.InterruptThenReplace || capabilities.InTurnSteer
		}
		if steeringControl.nonTerminal {
			controls.NativeSteerAvailable = false
		}
	}
	if active != nil && !isBound && !harnessActive {
		controls.RecoveryState = string(session.RuntimeStatusInterrupted)
		controls.RecoveryReason = "runtime ownership must be recovered or retried"
	}
	if active == nil && latest != nil && latest.Status == session.RuntimeStatusInterrupted && !isBound {
		controls.RecoveryState = string(session.RuntimeStatusInterrupted)
		controls.RecoveryReason = "previous Runtime ownership ended at daemon restart; resume creates a fresh continuation"
	}
	if active == nil && latest != nil && latest.Status == session.RuntimeStatusFailed && !isBound {
		controls.RecoveryState = string(session.RuntimeStatusFailed)
		controls.RecoveryReason = "previous Runtime launch failed; send a new message to retry with the saved profile"
	}
	controls.ProviderPermissions = sessionProviderPermissionsFromEvents(data.PermissionEvents)
	found.RuntimeControls = controls
	if snapshotErr == nil {
		summary := runtimeconfig.Summarize(snapshot)
		found.RuntimeConfiguration = &summary
	}
	return found, nil
}

func (server *Server) computeSessionRuntimeActivity(sessionID string, active *session.Continuation) session.RuntimeActivity {
	bound, isBound := server.sessionProviderSessions.get(sessionID)
	harnessActive := server.sessionHarness != nil && server.sessionHarness.IsActive(sessionID)
	return computeSessionRuntimeActivityState(active, bound, isBound, harnessActive)
}

func computeSessionRuntimeActivityState(active *session.Continuation, bound runtime.ProviderSession, isBound, harnessActive bool) session.RuntimeActivity {
	activity := session.RuntimeActivity{Liveness: runtimeLivenessOffline}
	if isBound {
		if sessionHealthUnknown(bound) {
			return session.RuntimeActivity{Liveness: runtimeLivenessUnknown, Warning: "runtime health cannot currently be determined"}
		}
		if sessionOffline(bound) {
			return session.RuntimeActivity{Liveness: runtimeLivenessOffline}
		}
		activity = session.RuntimeActivity{Liveness: runtimeLivenessLive, TurnActivity: runtimeTurnIdle}
		if sessionBusy(bound) {
			activity.TurnActivity = runtimeTurnBusy
		}
		return activity
	}
	if active != nil {
		if harnessActive {
			return session.RuntimeActivity{Liveness: runtimeLivenessLive, TurnActivity: runtimeTurnIdle}
		}
		return session.RuntimeActivity{Liveness: runtimeLivenessOrphaned, Warning: "Session Runtime ownership is not currently bound"}
	}
	if harnessActive {
		return session.RuntimeActivity{Liveness: runtimeLivenessLive, TurnActivity: runtimeTurnIdle}
	}
	return activity
}

func (server *Server) sessionCurrentSelection(continuation session.Continuation) (runtime.ProviderSessionRequest, error) {
	versions, err := server.sessions.RuntimeConfigVersions(continuation.SessionID)
	if err != nil {
		return runtime.ProviderSessionRequest{}, err
	}
	var config map[string]any
	if len(versions) > 0 {
		config = versions[len(versions)-1].Config
	}
	profile, err := runtimeProfileFromSnapshot(config)
	if err != nil {
		return runtime.ProviderSessionRequest{}, err
	}
	return sessionSelection(profile, config, sessionRuntimeInput{})
}

func sessionProviderPermissionsFromEvents(events []session.Event) []session.ProviderPermission {
	pending := map[string]session.ProviderPermission{}
	for _, event := range events {
		permissionID, _ := event.Payload["permission_request_id"].(string)
		if permissionID == "" {
			continue
		}
		phase, _ := event.Payload["phase"].(string)
		switch phase {
		case "provider_permission_requested":
			request := session.ProviderPermission{PermissionRequestID: permissionID, CreatedAt: event.CreatedAt}
			request.RequestID, _ = event.Payload["request_id"].(string)
			request.SessionID, _ = event.Payload["session_id"].(string)
			request.ProviderTurnID, _ = event.Payload["provider_turn_id"].(string)
			request.Provider, _ = event.Payload["provider"].(string)
			pending[permissionID] = request
		case "provider_permission_response_applied":
			delete(pending, permissionID)
		}
	}
	result := make([]session.ProviderPermission, 0, len(pending))
	for _, request := range pending {
		result = append(result, request)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].CreatedAt.Before(result[j].CreatedAt) })
	return result
}
