package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
	"pentest/internal/session"
	"pentest/internal/task"
)

// providerSessionRegistry is daemon-owned because a provider session belongs
// to one aggregate owner, while the concrete session and protocol remain
// provider-owned.
// It is intentionally in-memory: restart recovery must fail closed rather
// than reattach an orphaned stdio process.
type providerSessionRegistry struct {
	mu             sync.RWMutex
	sessions       map[string]runtime.ProviderSession
	generations    map[string]uint64
	nextGeneration uint64
	changed        chan struct{}
}

func newProviderSessionRegistry() *providerSessionRegistry {
	return &providerSessionRegistry{
		sessions: make(map[string]runtime.ProviderSession), generations: make(map[string]uint64),
		changed: make(chan struct{}),
	}
}

func (r *providerSessionRegistry) bind(taskID string, session runtime.ProviderSession) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || session == nil || strings.TrimSpace(session.SessionID()) == "" {
		return fmt.Errorf("provider session binding requires owner and session identity")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.sessions[taskID]; ok && existing.SessionID() != session.SessionID() {
		return fmt.Errorf("provider session already bound to owner")
	}
	r.sessions[taskID] = session
	r.nextGeneration++
	r.generations[taskID] = r.nextGeneration
	return nil
}

func (r *providerSessionRegistry) get(taskID string) (runtime.ProviderSession, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	session, ok := r.sessions[taskID]
	return session, ok
}

func (r *providerSessionRegistry) busyOwnerIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	owners := make([]string, 0)
	for ownerID, bound := range r.sessions {
		if sessionBusy(bound) {
			owners = append(owners, ownerID)
		}
	}
	sort.Strings(owners)
	return owners
}

func (r *providerSessionRegistry) remove(taskID string) runtime.ProviderSession {
	r.mu.Lock()
	defer r.mu.Unlock()
	session := r.sessions[taskID]
	delete(r.sessions, taskID)
	delete(r.generations, taskID)
	r.notifyReleaseLocked()
	return session
}

func (r *providerSessionRegistry) notifyReleaseLocked() {
	close(r.changed)
	r.changed = make(chan struct{})
}

func (r *providerSessionRegistry) waitAbsent(ctx context.Context, ownerID string) bool {
	for {
		r.mu.RLock()
		_, bound := r.sessions[ownerID]
		changed := r.changed
		r.mu.RUnlock()
		if !bound {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-changed:
		}
	}
}

func (r *providerSessionRegistry) closeTask(ctx context.Context, taskID string) error {
	r.mu.RLock()
	session := r.sessions[taskID]
	generation := r.generations[taskID]
	r.mu.RUnlock()
	if session == nil {
		return nil
	}
	closeErr := session.Close(ctx)
	if closeErr != nil && !errors.Is(closeErr, runtime.ErrProviderSessionClosed) {
		closed, ok := session.(interface{ SessionClosed() bool })
		if !ok || !closed.SessionClosed() {
			return closeErr
		}
	}
	r.mu.Lock()
	if current, ok := r.generations[taskID]; ok && current == generation {
		delete(r.sessions, taskID)
		delete(r.generations, taskID)
		r.notifyReleaseLocked()
	}
	r.mu.Unlock()
	if errors.Is(closeErr, runtime.ErrProviderSessionClosed) {
		return nil
	}
	return closeErr
}

func (r *providerSessionRegistry) closeAll(ctx context.Context) error {
	r.mu.Lock()
	sessions := make([]runtime.ProviderSession, 0, len(r.sessions))
	for taskID, session := range r.sessions {
		sessions = append(sessions, session)
		delete(r.sessions, taskID)
		delete(r.generations, taskID)
	}
	r.notifyReleaseLocked()
	r.mu.Unlock()
	var errs []error
	for _, session := range sessions {
		if err := session.Close(ctx); err != nil && !errors.Is(err, runtime.ErrProviderSessionClosed) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// BindProviderSession attaches a provider-native session to a Task. Provider
// adapters call this during launch assembly; the web API never receives a
// session or bridge handle.
func (server *Server) BindProviderSession(taskID string, session runtime.ProviderSession) error {
	if _, err := server.tasks.Get(taskID); err != nil {
		return err
	}
	if err := server.providerSessions.bind(taskID, session); err != nil {
		return err
	}
	if sink, ok := session.(runtime.ProviderSessionEventSink); ok {
		sink.SetEventSink(func(kind task.EventKind, payload task.EventPayload) {
			server.persistProviderSessionEvent(taskID, kind, payload)
			if piTerminalRecoveryEvent(kind, payload) {
				go server.capturePiNativeRecoveryForOwner("task", taskID, session)
			}
		})
	}
	server.triggerAcceptedSteeringDispatch(taskSteeringAdapter(server, taskID, server.taskWorkingGraphSettlementForID(taskID)))
	return nil
}

// BindSessionProviderSession attaches a provider-native Runtime to a
// Non-Project Session. The same provider event contract is used, but the
// durable owner and current continuation are Session identities.
func (server *Server) BindSessionProviderSession(sessionID string, providerSession runtime.ProviderSession) error {
	if _, err := server.sessions.Get(sessionID); err != nil {
		return err
	}
	if err := server.sessionProviderSessions.bind(sessionID, providerSession); err != nil {
		return err
	}
	if sink, ok := providerSession.(runtime.ProviderSessionEventSink); ok {
		sink.SetEventSink(func(kind task.EventKind, payload task.EventPayload) {
			server.persistSessionProviderSessionEvent(sessionID, kind, payload)
			if piTerminalRecoveryEvent(kind, payload) {
				go server.capturePiNativeRecoveryForOwner("session", sessionID, providerSession)
			}
		})
	}
	server.triggerAcceptedSteeringDispatch(sessionSteeringAdapter(server, sessionID, server.sessionWorkingGraphSettlementForID(sessionID)))
	return nil
}

func (server *Server) persistSessionProviderSessionEvent(sessionID string, kind task.EventKind, payload task.EventPayload) {
	mappedKind, filtered := sessionProviderEventPayload(kind, payload, "")
	_, _ = server.sessions.AppendProviderEvent(sessionID, mappedKind, filtered)
}

func sessionProviderEventPayload(kind task.EventKind, payload task.EventPayload, continuationID string) (session.EventKind, session.EventPayload) {
	filtered := session.EventPayload{}
	for _, key := range []string{"provider", "provider_event", "request_id", "session_id", "provider_turn_id", "provider_item_id", "mode", "outcome", "permission_request_id", "permission_decision", "error_code", "error", "phase", "model_provider_id", "model", "requested_reasoning_effort"} {
		if value, ok := payload[key]; ok {
			filtered[key] = value
		}
	}
	if kind == task.EventKindRuntimeOutput {
		for _, key := range []string{"stream", "text"} {
			if value, ok := payload[key]; ok {
				filtered[key] = value
			}
		}
	}
	if filtered["mode"] == string(runtime.ProviderSessionModePermissionResponse) && filtered["outcome"] == "requested" {
		filtered["phase"] = "provider_permission_requested"
	}
	if strings.TrimSpace(continuationID) != "" {
		filtered["continuation_id"] = continuationID
	}
	var mappedKind session.EventKind
	switch kind {
	case task.EventKindRuntimeOutput:
		mappedKind = session.EventKindRuntimeOutput
	case task.EventKindSteering:
		mappedKind = session.EventKindSteering
	case task.EventKindLifecycle:
		if filtered["phase"] == "provider_permission_requested" {
			mappedKind = session.EventKindPermission
		} else {
			mappedKind = session.EventKindLifecycle
		}
	default:
		mappedKind = session.EventKindTurn
	}
	return mappedKind, filtered
}

func (server *Server) persistSessionProviderEventForContinuation(sessionID, continuationID string, kind task.EventKind, payload task.EventPayload) {
	if strings.TrimSpace(continuationID) == "" {
		if continuation, err := server.sessions.ActiveContinuation(sessionID); err == nil && continuation != nil {
			continuationID = continuation.ID
		}
	}
	if strings.TrimSpace(continuationID) == "" {
		return
	}
	mappedKind, filtered := sessionProviderEventPayload(kind, payload, continuationID)
	_, _ = server.sessions.AppendEvent(sessionID, mappedKind, filtered)
}

func (server *Server) persistProviderSessionEvent(taskID string, kind task.EventKind, payload task.EventPayload) {
	filtered := task.EventPayload{}
	for _, key := range []string{"provider", "provider_event", "request_id", "session_id", "provider_turn_id", "provider_item_id", "mode", "outcome", "permission_request_id", "error_code", "error", "phase"} {
		if value, ok := payload[key]; ok {
			filtered[key] = value
		}
	}
	if kind == task.EventKindRuntimeOutput {
		for _, key := range []string{"stream", "text"} {
			if value, ok := payload[key]; ok {
				filtered[key] = value
			}
		}
	}
	if filtered["mode"] == string(runtime.ProviderSessionModePermissionResponse) && filtered["outcome"] == "requested" {
		filtered["phase"] = "provider_permission_requested"
	}
	_, _ = server.tasks.AppendProviderEvent(taskID, kind, filtered)
}

func (server *Server) closeProviderSession(taskID string) error {
	return server.providerSessions.closeTask(context.Background(), taskID)
}

func (server *Server) closeSessionProviderSession(sessionID string) error {
	return server.sessionProviderSessions.closeTask(context.Background(), sessionID)
}

func (server *Server) closeSessionProviderSessionForStop(ctx context.Context, sessionID string) error {
	for {
		err := server.sessionProviderSessions.closeTask(ctx, sessionID)
		if err == nil || errors.Is(err, runtime.ErrProviderSessionClosed) {
			return server.closeHostBrowser(ctx, sessionID)
		}
		if !errors.Is(err, runtime.ErrProviderSessionControlConflict) {
			return err
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (server *Server) closeProviderSessionForStop(ctx context.Context, taskID string) error {
	for {
		err := server.providerSessions.closeTask(ctx, taskID)
		if err == nil || errors.Is(err, runtime.ErrProviderSessionClosed) {
			return server.closeHostBrowser(ctx, taskID)
		}
		if !errors.Is(err, runtime.ErrProviderSessionControlConflict) {
			return err
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

type nativeSteerRequest struct {
	RequestID    string `json:"request_id"`
	Message      string `json:"message"`
	Directive    string `json:"directive"` // backwards-compatible alias
	ForceReplace bool   `json:"force_replace,omitempty"`
	taskContinuationSelectionInput
}

func newNativeSteerRequestID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("steer-%d", time.Now().UnixNano())
	}
	return "steer-" + hex.EncodeToString(raw[:])
}

func providerSessionTurnState(session runtime.ProviderSession) runtime.ProviderSessionTurnState {
	if reporter, ok := session.(runtime.ProviderSessionTurnStateReporter); ok {
		return reporter.TurnState()
	}
	state := runtime.ProviderSessionTurnState{SessionID: session.SessionID()}
	if reporter, ok := session.(interface{ ControlBusy() bool }); ok {
		state.ControlBusy = reporter.ControlBusy()
	}
	return state
}

func sameProviderTurnSelection(left, right runtime.ProviderSessionRequest) bool {
	return strings.TrimSpace(left.ModelProviderID) == strings.TrimSpace(right.ModelProviderID) &&
		strings.TrimSpace(left.Model) == strings.TrimSpace(right.Model) &&
		strings.TrimSpace(left.RequestedReasoningEffort) == strings.TrimSpace(right.RequestedReasoningEffort)
}

func providerSelectionRequiresReplacement(provider runtimeprofile.Provider, current, requested runtime.ProviderSessionRequest) bool {
	if sameProviderTurnSelection(current, requested) {
		return false
	}
	// Codex and Pi apply Runtime Turn Selection only when a new Turn starts.
	// Pi uses set_model and set_thinking_level immediately before pi/prompt;
	// pi/steer cannot apply those fields to the active Turn.
	return provider == runtimeprofile.ProviderCodex || provider == runtimeprofile.ProviderPi
}

type nativeSteerPreparation struct {
	Mode                   runtime.ProviderSessionMode
	ExpectedProviderTurnID string
}

func canQueueNextTurn(provider runtime.ProviderSession) bool {
	_, reportsTurn := provider.(runtime.ProviderSessionTurnStateReporter)
	caps := provider.Capabilities()
	return reportsTurn && caps.PersistentSession && caps.SendTurn && !sessionOffline(provider) && !sessionHealthUnknown(provider)
}

func prepareOperatorSteer(ctx context.Context, providerSession runtime.ProviderSession, provider runtimeprofile.Provider, selectionChanged, forceReplace bool, settlement providerControlSettlement, nextTurn bool) (nativeSteerPreparation, error) {
	if !nextTurn {
		return prepareAcceptedNativeSteerForProvider(ctx, providerSession, provider, selectionChanged, forceReplace, settlement)
	}
	if forceReplace || !canQueueNextTurn(providerSession) {
		return nativeSteerPreparation{}, errors.New("cannot queue the next turn on this Runtime")
	}
	return nativeSteerPreparation{Mode: runtime.ProviderSessionModeSendTurn}, nil
}

// prepareNativeSteer chooses the provider operation and its durable target
// fence from one TurnState snapshot. Task and Session handlers must not read
// TurnState again while accepting the same Steering request.
func prepareAcceptedNativeSteer(ctx context.Context, session runtime.ProviderSession, selectionChanged, forceReplace bool, settlement providerControlSettlement) (nativeSteerPreparation, error) {
	return prepareAcceptedNativeSteerForProvider(ctx, session, runtimeprofile.ProviderCodex, selectionChanged, forceReplace, settlement)
}

func prepareAcceptedNativeSteerForProvider(ctx context.Context, session runtime.ProviderSession, provider runtimeprofile.Provider, selectionChanged, forceReplace bool, settlement providerControlSettlement) (nativeSteerPreparation, error) {
	if settlement != nil {
		settled, err := settlement(ctx, false)
		if err != nil {
			return nativeSteerPreparation{}, err
		}
		if !settled {
			capabilities := session.Capabilities()
			if !capabilities.PersistentSession || !capabilities.SendTurn {
				return nativeSteerPreparation{}, &runtime.UnsupportedProviderSessionCapabilityError{Capability: runtime.ProviderSessionCapabilityPersistentSession}
			}
			// The accepted request cannot target the current Turn because the
			// owner settlement gate will complete that Turn before dispatch.
			// Start one Work Turn after the gate instead of steering or
			// interrupting the Harness Control Turn.
			return nativeSteerPreparation{Mode: runtime.ProviderSessionModeSendTurn}, nil
		}
	}
	return prepareNativeSteerForProvider(session, provider, selectionChanged, forceReplace)
}

func prepareNativeSteer(session runtime.ProviderSession, selectionChanged, forceReplace bool) (nativeSteerPreparation, error) {
	return prepareNativeSteerForProvider(session, runtimeprofile.ProviderCodex, selectionChanged, forceReplace)
}

func prepareNativeSteerForProvider(session runtime.ProviderSession, provider runtimeprofile.Provider, selectionChanged, forceReplace bool) (nativeSteerPreparation, error) {
	capabilities := session.Capabilities()
	if !capabilities.PersistentSession || !capabilities.SendTurn {
		return nativeSteerPreparation{}, &runtime.UnsupportedProviderSessionCapabilityError{Capability: runtime.ProviderSessionCapabilityPersistentSession}
	}
	state := providerSessionTurnState(session)
	activeTurnID := strings.TrimSpace(state.ActiveTurnID)
	if activeTurnID == "" {
		return nativeSteerPreparation{Mode: runtime.ProviderSessionModeSendTurn}, nil
	}
	piSteerReplacesTurn := provider == runtimeprofile.ProviderPi
	if forceReplace || selectionChanged || piSteerReplacesTurn || state.ActiveTurnKind != runtime.RuntimeTurnKindWork {
		if !capabilities.InterruptThenReplace {
			if state.ActiveTurnKind != runtime.RuntimeTurnKindWork {
				return nativeSteerPreparation{}, &runtime.ProviderSessionOperationError{
					Mode: runtime.ProviderSessionModeInTurnSteer, Cause: runtime.ErrProviderTurnNotSteerable,
				}
			}
			return nativeSteerPreparation{}, &runtime.UnsupportedProviderSessionCapabilityError{Capability: runtime.ProviderSessionCapabilityInterruptThenReplace}
		}
		return nativeSteerPreparation{Mode: runtime.ProviderSessionModeInterruptThenReplace, ExpectedProviderTurnID: activeTurnID}, nil
	}
	if capabilities.InTurnSteer {
		return nativeSteerPreparation{Mode: runtime.ProviderSessionModeInTurnSteer, ExpectedProviderTurnID: activeTurnID}, nil
	}
	if capabilities.InterruptThenReplace {
		return nativeSteerPreparation{Mode: runtime.ProviderSessionModeInterruptThenReplace, ExpectedProviderTurnID: activeTurnID}, nil
	}
	return nativeSteerPreparation{}, &runtime.UnsupportedProviderSessionCapabilityError{Capability: runtime.ProviderSessionCapabilityInTurnSteer}
}

func nativeSteerModeForSession(session runtime.ProviderSession, provider runtimeprofile.Provider, selectionChanged bool) (runtime.ProviderSessionMode, error) {
	prepared, err := prepareNativeSteerForProvider(session, provider, selectionChanged, false)
	return prepared.Mode, err
}

func nativeSteerOperation(session runtime.ProviderSession, mode runtime.ProviderSessionMode) func(context.Context, runtime.ProviderSessionRequest, runtime.ProviderSessionEmit) (runtime.ProviderSessionResult, error) {
	switch mode {
	case runtime.ProviderSessionModeSendTurn:
		return session.SendTurn
	case runtime.ProviderSessionModeInTurnSteer:
		return session.SteerInTurn
	case runtime.ProviderSessionModeInterruptThenReplace:
		return session.InterruptThenReplace
	default:
		return nil
	}
}
