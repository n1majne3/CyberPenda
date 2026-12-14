package owner

import "time"

// SteeringState is the shared durable protocol state for one Accepted Steering
// request. Task and Session owners persist the same state vocabulary in one
// owner-neutral table; the Runtime Harness drives every transition.
type SteeringState string

const (
	// SteeringPending means the request is durably accepted and never reached
	// the irreversible provider delivery step. Recovery may dispatch it.
	SteeringPending SteeringState = "pending"
	// SteeringDispatchStarted means the durable send-start fence was recorded
	// immediately before provider control. A request in this state with no
	// terminal outcome is delivery-ambiguous and is never replayed.
	SteeringDispatchStarted SteeringState = "dispatch_started"
	SteeringApplied         SteeringState = "applied"
	// SteeringFailed is a terminal outcome with a stable reason; the request
	// was never delivered or the provider rejected it deterministically.
	SteeringFailed SteeringState = "failed"
	// SteeringActionRequired is a terminal operator-actionable outcome. It is
	// used when delivery is ambiguous (post-fence with no durable outcome) and
	// exposes only reason-specific safe actions, never a generic Retry.
	SteeringActionRequired SteeringState = "action_required"
)

func (state SteeringState) Terminal() bool {
	return state == SteeringApplied || state == SteeringFailed || state == SteeringActionRequired
}

type SteeringMode string

const (
	SteeringModeSendTurn             SteeringMode = "send_turn"
	SteeringModeInTurnSteer          SteeringMode = "in_turn_steer"
	SteeringModeInterruptThenReplace SteeringMode = "interrupt_then_replace"
)

type SteeringDelivery struct {
	ID              string                `json:"id"`
	RequestID       string                `json:"request_id"`
	Text            string                `json:"text"`
	ModelProviderID string                `json:"model_provider_id,omitempty"`
	Model           string                `json:"model,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
	PromoteMode     SteeringMode          `json:"promote_mode,omitempty"`
	TargetTurnID    string                `json:"target_turn_id,omitempty"`
	State           SteeringState         `json:"state"`
	Mode            SteeringMode          `json:"mode"`
	ErrorCode       SteeringFailureReason `json:"error_code,omitempty"`
	Error           string                `json:"error,omitempty"`
}

// SteeringFailureReason is the closed reason vocabulary for Steering failure
// and action-required outcomes. The owner boundary rejects arbitrary reason
// strings so the UI can present stable, bounded recovery actions.
type SteeringFailureReason string

const (
	// SteeringReasonProviderControlUnavailable means the provider control queue
	// was closed (for example during daemon shutdown) before dispatch.
	SteeringReasonProviderControlUnavailable SteeringFailureReason = "provider_control_unavailable"
	// SteeringReasonOwnerStateChanged means the owner left the active state
	// (stopped, failed, completed, archived) before the request could dispatch.
	SteeringReasonOwnerStateChanged           SteeringFailureReason = "owner_state_changed"
	SteeringReasonRecoveryPreconditionChanged SteeringFailureReason = "recovery_precondition_changed"
	// SteeringReasonContinuationUnavailable means no writable Runtime
	// Continuation could be resolved for delivery.
	SteeringReasonContinuationUnavailable SteeringFailureReason = "continuation_unavailable"
	// SteeringReasonProviderRejected means the provider deterministically
	// rejected the steer operation.
	SteeringReasonProviderRejected SteeringFailureReason = "provider_rejected"
	// SteeringReasonUnsupportedReasoningEffort means the provider rejected the
	// requested reasoning effort.
	SteeringReasonUnsupportedReasoningEffort SteeringFailureReason = "unsupported_reasoning_effort"
	// SteeringReasonSessionClosed means the provider session was closed before
	// delivery completed.
	SteeringReasonSessionClosed SteeringFailureReason = "session_closed"
	// SteeringReasonControlConflict means the provider session reported a
	// control conflict.
	SteeringReasonControlConflict SteeringFailureReason = "control_conflict"
	// SteeringReasonDeliveryTimedOut means provider delivery did not complete
	// within the bounded dispatch window.
	SteeringReasonDeliveryTimedOut SteeringFailureReason = "delivery_timed_out"
	// SteeringReasonDeliveryAmbiguous is the action-required reason for a
	// post-fence request with no durable outcome. It is never replayed.
	SteeringReasonDeliveryAmbiguous SteeringFailureReason = "delivery_ambiguous"
	// SteeringReasonTargetTurnCompleted means the accepted same-turn target
	// settled before the provider received the steering request.
	SteeringReasonTargetTurnCompleted SteeringFailureReason = "target_turn_completed"
	// SteeringReasonTargetTurnChanged means a different Runtime Turn replaced
	// the accepted same-turn target before provider delivery.
	SteeringReasonTargetTurnChanged SteeringFailureReason = "target_turn_changed"
	// SteeringReasonActiveTurnNotSteerable means the active review/compact-like
	// Runtime Turn explicitly rejects native same-turn input.
	SteeringReasonActiveTurnNotSteerable SteeringFailureReason = "active_turn_not_steerable"
	// SteeringReasonOwnerStopped means Stop settled the queued request before
	// delivery.
	SteeringReasonOwnerStopped     SteeringFailureReason = "owner_stopped"
	SteeringReasonOperatorCanceled SteeringFailureReason = "operator_canceled"
	// SteeringReasonOwnerFinished means Task Finish settled the queued request
	// before delivery.
	SteeringReasonOwnerFinished SteeringFailureReason = "owner_finished"
	// SteeringReasonOwnerRuntimeLost means permanent Runtime loss settled the
	// queued request before delivery.
	SteeringReasonOwnerRuntimeLost SteeringFailureReason = "owner_runtime_lost"
	// SteeringReasonOwnerArchived means the Session owner was archived with
	// queued requests still undelivered.
	SteeringReasonOwnerArchived SteeringFailureReason = "owner_archived"
)

// ValidSteeringFailureReason reports whether reason is a member of the closed
// Steering failure vocabulary.
func ValidSteeringFailureReason(reason SteeringFailureReason) bool {
	switch reason {
	case SteeringReasonProviderControlUnavailable, SteeringReasonOwnerStateChanged,
		SteeringReasonRecoveryPreconditionChanged,
		SteeringReasonContinuationUnavailable, SteeringReasonProviderRejected,
		SteeringReasonUnsupportedReasoningEffort, SteeringReasonSessionClosed,
		SteeringReasonControlConflict, SteeringReasonDeliveryTimedOut,
		SteeringReasonDeliveryAmbiguous, SteeringReasonTargetTurnCompleted,
		SteeringReasonTargetTurnChanged,
		SteeringReasonActiveTurnNotSteerable, SteeringReasonOwnerStopped,
		SteeringReasonOwnerFinished, SteeringReasonOwnerRuntimeLost,
		SteeringReasonOwnerArchived, SteeringReasonOperatorCanceled:
		return true
	default:
		return false
	}
}

func (record SteeringRecord) BlocksSteering() bool {
	return record.State == SteeringDispatchStarted || (record.State == SteeringPending && record.Mode != SteeringModeSendTurn)
}

// SteeringRecord is the owner-neutral durable record for one Accepted Steering
// request. Task and Session owners share this shape; owner identity is carried
// by OwnerKind and OwnerID. Conversation Events remain projections of the
// request and outcome, never the dispatch source of truth.
type SteeringRecord struct {
	ID        string `json:"id"`
	OwnerKind Kind   `json:"owner_kind"`
	OwnerID   string `json:"owner_id"`
	RequestID string `json:"request_id"`
	// ClientSelectionIdentity is the durable canonical identity of the raw
	// client-controlled Turn Selection fields. It stays internal because the
	// public response exposes the resolved selection fields separately.
	ClientSelectionIdentity  string                `json:"-"`
	OperatorMessage          string                `json:"operator_message"`
	Message                  string                `json:"message"`
	Mode                     SteeringMode          `json:"mode"`
	ModelProviderID          string                `json:"model_provider_id,omitempty"`
	Model                    string                `json:"model,omitempty"`
	RequestedReasoningEffort string                `json:"requested_reasoning_effort,omitempty"`
	State                    SteeringState         `json:"state"`
	QueueOrder               int                   `json:"queue_order"`
	ConversationEventID      string                `json:"conversation_event_id,omitempty"`
	ContinuationID           string                `json:"continuation_id,omitempty"`
	SessionID                string                `json:"session_id,omitempty"`
	ExpectedProviderTurnID   string                `json:"expected_provider_turn_id,omitempty"`
	SendStartedAt            *time.Time            `json:"send_started_at,omitempty"`
	Result                   map[string]any        `json:"result,omitempty"`
	ErrorCode                SteeringFailureReason `json:"error_code,omitempty"`
	ErrorMessage             string                `json:"error_message,omitempty"`
	CreatedAt                time.Time             `json:"created_at"`
	UpdatedAt                time.Time             `json:"updated_at"`
}
