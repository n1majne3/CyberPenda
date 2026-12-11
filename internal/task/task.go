// Package task owns the task domain: a user-goal-driven project run executed by
// one runtime profile through one runner. A task captures an immutable scope
// snapshot at launch, plus run controls. Task events form the structured
// timeline; raw output stays in logs or evidence artifacts, never in events.
package task

import (
	"strings"
	"time"

	"pentest/internal/project"
)

// Runner names the execution boundary for a task. The sandbox runner is the
// default; the host runner requires explicit activation.
type Runner string

const (
	RunnerSandbox Runner = "sandbox"
	RunnerHost    Runner = "host"
)

type Status string

const (
	StatusPending     Status = "pending"
	StatusRunning     Status = "running"
	StatusPaused      Status = "paused"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
	StatusStopped     Status = "stopped"
	StatusInterrupted Status = "interrupted"
)

// RunControls are the structured task launch settings: runner is stored
// separately because it gates execution boundary visibility.
type RunControls struct {
	HostActivated  bool   `json:"host_activated,omitempty"`
	SandboxNetwork string `json:"sandbox_network,omitempty"`
	// SandboxVPNTun is an opt-in sandbox capability that mounts /dev/net/tun and
	// grants CAP_NET_ADMIN so OpenVPN (or other TUN clients) can create tun0.
	// It cannot combine with host_proxy_only, which drops NET_ADMIN after the
	// egress firewall is installed.
	SandboxVPNTun bool `json:"sandbox_vpn_tun,omitempty"`
	// ContainerCLI selects docker or podman for this Task's sandbox launch.
	// Empty means the daemon default (-container-cli / PENTEST_CONTAINER_CLI).
	ContainerCLI              string            `json:"container_cli,omitempty"`
	Notes                     string            `json:"notes,omitempty"`
	Extras                    map[string]string `json:"extras,omitempty"`
	BlackboardMode            BlackboardMode    `json:"blackboard_mode"`
	NoProgressRecoverySeconds int               `json:"no_progress_recovery_seconds,omitempty"`
	// Policy is the immutable Task Policy Snapshot captured at Task creation.
	// A zero value disables that limit.
	Policy TaskPolicy `json:"policy"`
}

func (controls RunControls) validate() error {
	recoveryDuration := time.Duration(controls.NoProgressRecoverySeconds) * time.Second
	if controls.NoProgressRecoverySeconds < 0 || recoveryDuration/time.Second != time.Duration(controls.NoProgressRecoverySeconds) {
		return ErrInvalidRunControls
	}
	if err := controls.Policy.validate(); err != nil {
		return err
	}
	if _, err := NormalizeContainerCLIChoice(controls.ContainerCLI); err != nil {
		return err
	}
	if controls.SandboxVPNTun && strings.TrimSpace(controls.SandboxNetwork) == "host_proxy_only" {
		return ErrSandboxVPNTunHostProxyConflict
	}
	if controls.SandboxVPNTun {
		if extras := controls.Extras; extras != nil {
			if strings.TrimSpace(extras["sandbox_network"]) == "host_proxy_only" {
				return ErrSandboxVPNTunHostProxyConflict
			}
		}
	}
	return nil
}

func NormalizeContainerCLIChoice(cli string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(cli)) {
	case "":
		return "", nil
	case "docker":
		return "docker", nil
	case "podman":
		return "podman", nil
	default:
		return "", ErrInvalidContainerCLI
	}
}

func ResolveContainerCLI(taskChoice, daemonDefault string) string {
	if normalized, err := NormalizeContainerCLIChoice(taskChoice); err == nil && normalized != "" {
		return normalized
	}
	return strings.TrimSpace(daemonDefault)
}

type TaskPolicy struct {
	MaxAttempts            int `json:"max_attempts,omitempty"`
	MaxWrongSubmissions    int `json:"max_wrong_submissions,omitempty"`
	MaxWallTimeSeconds     int `json:"max_wall_time_seconds,omitempty"`
	MaxConsecutiveFailures int `json:"max_consecutive_failures,omitempty"`
	MaxRatingDrawdown      int `json:"max_rating_drawdown,omitempty"`
	MaxNoProgressSeconds   int `json:"max_no_progress_seconds,omitempty"`
}

func (policy TaskPolicy) validate() error {
	if policy.MaxAttempts < 0 || policy.MaxWrongSubmissions < 0 ||
		policy.MaxWallTimeSeconds < 0 || policy.MaxConsecutiveFailures < 0 ||
		policy.MaxRatingDrawdown < 0 || policy.MaxNoProgressSeconds < 0 {
		return ErrInvalidTaskPolicy
	}
	return nil
}

type BlackboardMode string

const (
	BlackboardModeInteractive  BlackboardMode = "interactive"
	BlackboardModeWorkingGraph BlackboardMode = "working_graph"
	BlackboardModeDisabled     BlackboardMode = "disabled"
)

func normalizeBlackboardMode(mode BlackboardMode) (BlackboardMode, error) {
	switch mode {
	case "", BlackboardModeWorkingGraph:
		return BlackboardModeWorkingGraph, nil
	case BlackboardModeDisabled:
		return BlackboardModeDisabled, nil
	case BlackboardModeInteractive:
		return BlackboardModeInteractive, nil
	default:
		return "", ErrInvalidBlackboardMode
	}
}

// ScopeSnapshot is an immutable copy of the project scope captured when a task
// starts. It records historical authorization and does not change when the
// current scope later changes.
type ScopeSnapshot = project.Scope

// EventKind classifies a task event. Events are structured and small; raw output
// stays in logs or evidence artifacts.
type EventKind string

const (
	EventKindRuntimeOutput        EventKind = "runtime_output"
	EventKindStatus               EventKind = "status"
	EventKindSteering             EventKind = "steering"
	EventKindConversation         EventKind = "conversation"
	EventKindLifecycle            EventKind = "lifecycle"
	EventKindBlackboardConclusion EventKind = "blackboard_conclusion"
)

// EventPayload is the structured payload of a task event. Keep it compact.
type EventPayload map[string]any

type Event struct {
	ID             string       `json:"id"`
	TaskID         string       `json:"task_id"`
	ContinuationID string       `json:"continuation_id,omitempty"`
	AttemptNodeID  string       `json:"attempt_node_id,omitempty"`
	Seq            int          `json:"seq"`
	Kind           EventKind    `json:"kind"`
	Payload        EventPayload `json:"payload"`
	CreatedAt      time.Time    `json:"created_at"`
}
