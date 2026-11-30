package hostedcontroller

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"pentest/internal/transcript"
)

const hostedChallengeSkillID = "ctf-orchestrator"

const hostedRuntimeRecoveryMaxAttempts = 2

const hostedIdleRecoveryDirective = "Hosted Runtime is idle while the evaluation is still active. Continue the Hosted Challenge Loop now: refresh machine state with pentest-tsecbench-client state, reconcile ledger.tsv, stop expired agents, abandon or close passes according to protocol, and continue scoring. Do not end the turn while unfinished agents remain."

const hostedNoProgressRecoveryDirective = "Hosted Runtime stayed busy but made no forward progress, so its turn was interrupted and replaced. Refresh machine state with pentest-tsecbench-client state, reconcile ledger.tsv and agent state, stop or abandon expired or stalled agents, and continue scoring. Do not end the turn while unfinished work remains."

type hostedControlConflictError struct {
	detail string
}

func (err hostedControlConflictError) Error() string {
	return "hosted Runtime control conflict: " + err.detail
}

//go:embed assets/ctf-orchestrator/SKILL.md
var hostedChallengeSkillInstruction string

//go:embed assets/ctf-orchestrator/references/graph-protocol.md
var hostedChallengeGraphProtocol string

//go:embed assets/ctf-orchestrator/references/execute-prompt.md
var hostedChallengeExecutePrompt string

// HTTPApp uses only the normal daemon HTTP surface for hosted bootstrap and
// observation. It does not add TSecBench routes to the daemon.
type HTTPApp struct {
	baseURL           string
	client            *http.Client
	runtimeBinary     string
	pollPeriod        time.Duration
	idleRecoveryAfter time.Duration
	noProgressAfter   time.Duration
	diagnostics       io.Writer
}

type HTTPAppConfig struct {
	BaseURL           string
	Client            *http.Client
	RuntimeBinary     string
	PollPeriod        time.Duration
	IdleRecoveryAfter time.Duration
	// NoProgressAfter is how long a live busy Runtime may go without forward
	// Transcript progress before the Hosted Controller interrupts it. The
	// parent Decide loop emits activity about every 90 seconds, so the
	// default is three minutes.
	NoProgressAfter time.Duration
	Diagnostics     io.Writer
}

func NewHTTPApp(config HTTPAppConfig) *HTTPApp {
	client := config.Client
	if client == nil {
		client = http.DefaultClient
	}
	period := config.PollPeriod
	if period <= 0 {
		period = 250 * time.Millisecond
	}
	idleRecoveryAfter := config.IdleRecoveryAfter
	if idleRecoveryAfter <= 0 {
		idleRecoveryAfter = 2 * time.Minute
	}
	noProgressAfter := config.NoProgressAfter
	if noProgressAfter <= 0 {
		noProgressAfter = 3 * time.Minute
	}
	diagnostics := config.Diagnostics
	if diagnostics == nil {
		diagnostics = io.Discard
	}
	return &HTTPApp{baseURL: strings.TrimRight(config.BaseURL, "/"), client: client, runtimeBinary: config.RuntimeBinary, pollPeriod: period, idleRecoveryAfter: idleRecoveryAfter, noProgressAfter: noProgressAfter, diagnostics: diagnostics}
}

func (app *HTTPApp) Start(ctx context.Context, evaluation HostedEvaluationBootstrap) (HostedEvaluationReference, error) {
	// Direct bootstrap callers bypass ConfigFromEnv, so the pure model-plan
	// checks run again here, before the first HTTP write.
	groups, err := PlanHostedModelGroups(evaluation.Runtime)
	if err != nil {
		return HostedEvaluationReference{}, err
	}
	if err := app.request(ctx, http.MethodPut, "/api/skills/"+hostedChallengeSkillID, map[string]any{
		"name":        hostedChallengeSkillID,
		"description": "Orchestrates a TSecBench Hosted Evaluation Run with the tested Decide/Execute and FGS protocol.",
		"source_provenance": map[string]string{
			"kind": "hosted",
		},
		"files": map[string]string{
			"SKILL.md":                     hostedChallengeSkillInstruction,
			"references/graph-protocol.md": hostedChallengeGraphProtocol,
			"references/execute-prompt.md": hostedChallengeExecutePrompt,
		},
	}, nil); err != nil {
		return HostedEvaluationReference{}, fmt.Errorf("publish hosted ctf-orchestrator Skill: %w", err)
	}

	// One Model Provider per plan group. The parent group is always first and
	// the Runtime Profile keeps pointing at it, so the parent session model
	// does not change. Additional groups only widen the Pi model registry.
	type createdProvider struct {
		ID        string
		APIKeyEnv string
		APIKey    string
	}
	providers := make([]createdProvider, 0, len(groups))
	for _, group := range groups {
		catalog := map[string]any{"manual": append([]string(nil), group.Models...), "default_model": group.Models[0]}
		if evaluation.Runtime.ContextWindow > 0 || evaluation.Runtime.MaxOutputTokens > 0 {
			limits := map[string]any{}
			if evaluation.Runtime.ContextWindow > 0 {
				limits["context_window"] = evaluation.Runtime.ContextWindow
			}
			if evaluation.Runtime.MaxOutputTokens > 0 {
				limits["max_output_tokens"] = evaluation.Runtime.MaxOutputTokens
			}
			perModel := make(map[string]any, len(group.Models))
			for _, model := range group.Models {
				perModel[model] = limits
			}
			catalog["limits"] = perModel
		}
		var provider struct {
			ID        string `json:"id"`
			APIKeyEnv string `json:"api_key_env"`
		}
		if err := app.request(ctx, http.MethodPost, "/api/model-providers", map[string]any{
			"name":      group.Name,
			"endpoints": []map[string]string{{"protocol": group.Protocol, "base_url": group.BaseURL}},
			"catalog":   catalog,
		}, &provider); err != nil {
			return HostedEvaluationReference{}, fmt.Errorf("create hosted Model Provider: %w", err)
		}
		providers = append(providers, createdProvider{ID: provider.ID, APIKeyEnv: provider.APIKeyEnv, APIKey: group.APIKey})
	}

	var project struct {
		ID string `json:"id"`
	}
	if err := app.request(ctx, http.MethodPost, "/api/projects", map[string]any{
		"name": evaluation.Project.Name, "kind": evaluation.Project.Kind,
		"scope": map[string]any{"notes": evaluation.Project.ScopeNotes},
	}, &project); err != nil {
		return HostedEvaluationReference{}, fmt.Errorf("create hosted Project: %w", err)
	}

	fields := map[string]any{
		"model_provider_id": providers[0].ID, "model_provider_protocol": evaluation.Runtime.ModelProtocol,
		"model_override": evaluation.Runtime.Model, "env": evaluation.Runtime.Env,
		"credential_refs": []string{"BENCHMARK_TOKEN"},
	}
	if effort := strings.TrimSpace(evaluation.Runtime.ReasoningEffort); effort != "" {
		fields["reasoning_effort"] = effort
	}
	if evaluation.Runtime.Provider == RuntimePi {
		// Pi's --approve trusts only this run's projected project-local
		// resources. It does not change tool permissions or Project Scope.
		fields["custom_args"] = []string{"--approve"}
	}
	if strings.TrimSpace(app.runtimeBinary) != "" {
		fields["binary_path"] = app.runtimeBinary
	}
	if evaluation.Runtime.Provider == "codex" {
		fields["codex_multi_agent"] = map[string]any{"enabled": true}
	}
	var profile struct {
		ID string `json:"id"`
	}
	if err := app.request(ctx, http.MethodPost, "/api/runtime-profiles", map[string]any{
		"name": "TSecBench Hosted Runtime", "provider": evaluation.Runtime.Provider, "fields": fields,
	}, &profile); err != nil {
		return HostedEvaluationReference{}, fmt.Errorf("create hosted Runtime Profile: %w", err)
	}

	bindings := map[string]string{"BENCHMARK_TOKEN": evaluation.Runtime.Credentials["BENCHMARK_TOKEN"]}
	for _, provider := range providers {
		bindings[provider.APIKeyEnv] = provider.APIKey
	}
	for credentialRef, value := range bindings {
		if err := app.request(ctx, http.MethodPut, "/api/projects/"+project.ID+"/credential-bindings", map[string]any{
			"credential_ref": credentialRef,
			"source":         map[string]string{"kind": "literal", "value": value, "destination_env": credentialRef},
		}, nil); err != nil {
			return HostedEvaluationReference{}, fmt.Errorf("bind hosted credential: %w", err)
		}
	}

	var task struct {
		ID string `json:"id"`
	}
	if err := app.request(ctx, http.MethodPost, "/api/projects/"+project.ID+"/tasks", map[string]any{
		"type": evaluation.Task.Type, "goal": evaluation.Task.Goal,
		"runtime_profile_id": profile.ID, "runner": evaluation.Task.Runner,
		"run_controls": map[string]any{"host_activated": evaluation.Task.HostActivated, "blackboard_mode": "disabled"},
	}, &task); err != nil {
		return HostedEvaluationReference{}, fmt.Errorf("create hosted Task: %w", err)
	}
	return HostedEvaluationReference{ProjectID: project.ID, TaskID: task.ID}, nil
}

func (app *HTTPApp) Wait(ctx context.Context, run HostedEvaluationReference, stdout io.Writer, secrets []string) error {
	if stdout == nil {
		return errors.New("hosted Transcript stdout is unavailable")
	}
	masker := newExactMasker(secrets)
	cursor, err := app.streamInitialTranscript(ctx, run, stdout, masker)
	if err != nil {
		if contextEnded(err) {
			return nil
		}
		return err
	}
	ticker := time.NewTicker(app.pollPeriod)
	defer ticker.Stop()
	sawRunning := false
	recoveryAttempts := 0
	recoveryExhaustedLogged := false
	idleRecoveryAttempts := 0
	idleRecoveryExhaustedLogged := false
	var idleSince time.Time
	var nextRecoveryAttempt time.Time
	var nextIdleRecoveryAttempt time.Time
	// The no-progress watchdog measures forward Transcript progress, not
	// elapsed time. Only Runtime content rows reset it, so Harness Steering
	// caused by the watchdog itself cannot masquerade as recovered progress.
	// busySince tracks one continuous live-busy window: a Turn that leaves
	// and re-enters live-busy earns a fresh threshold before the watchdog
	// may interrupt it.
	lastProgress := time.Now()
	noProgressAttempts := 0
	noProgressExhaustedLogged := false
	watchdogRequestSeq := 0
	var busySince time.Time
	var nextNoProgressAttempt time.Time
	observeProgress := func(entry transcript.Entry) {
		if !transcriptEntryIsProgress(entry) {
			return
		}
		lastProgress = time.Now()
		noProgressAttempts = 0
		noProgressExhaustedLogged = false
	}
	for {
		var taskState struct {
			Status          string `json:"status"`
			RuntimeActivity struct {
				Liveness     string `json:"liveness"`
				TurnActivity string `json:"turn_activity"`
			} `json:"runtime_activity"`
		}
		if err := app.request(ctx, http.MethodGet, "/api/projects/"+run.ProjectID+"/tasks/"+run.TaskID, nil, &taskState); err != nil {
			if contextEnded(err) {
				return nil
			}
			if !sawRunning {
				return fmt.Errorf("observe hosted Task: %w", err)
			}
			app.logOperational("observe hosted Task: %v", err)
		} else if taskState.Status == "running" {
			sawRunning = true
		}
		next, drainErr := app.drainTranscript(ctx, run, stdout, masker, cursor, observeProgress)
		if drainErr != nil {
			if contextEnded(drainErr) {
				return nil
			}
			if !sawRunning {
				return drainErr
			}
			app.logOperational("hosted Transcript drain: %v", drainErr)
		} else {
			cursor = next
		}
		liveIdle := taskState.Status == "running" && taskState.RuntimeActivity.Liveness == "live" && taskState.RuntimeActivity.TurnActivity == "idle"
		if liveIdle {
			if idleSince.IsZero() {
				idleSince = time.Now()
			}
			if time.Since(idleSince) >= app.idleRecoveryAfter {
				if idleRecoveryAttempts >= hostedRuntimeRecoveryMaxAttempts {
					if !idleRecoveryExhaustedLogged {
						app.logOperational("hosted Runtime is live idle; recovery budget exhausted, wait for platform termination")
						idleRecoveryExhaustedLogged = true
					}
				} else if !time.Now().Before(nextIdleRecoveryAttempt) {
					nextIdleRecoveryAttempt = time.Now().Add(app.recoveryBackoff())
					if _, err := app.steerHostedTask(ctx, run, hostedIdleRecoveryDirective, hostedSteerOptions{}); err != nil {
						var conflict hostedControlConflictError
						if errors.As(err, &conflict) {
							app.logOperational("hosted Runtime idle recovery deferred: %v", err)
						} else {
							idleRecoveryAttempts++
							app.logOperational("hosted Runtime idle recovery attempt %d/%d failed: %v", idleRecoveryAttempts, hostedRuntimeRecoveryMaxAttempts, err)
						}
					} else {
						idleRecoveryAttempts++
						idleRecoveryExhaustedLogged = false
						idleSince = time.Now()
						app.logOperational("hosted Runtime idle recovery attempt %d/%d accepted", idleRecoveryAttempts, hostedRuntimeRecoveryMaxAttempts)
					}
				}
			}
		} else {
			idleSince = time.Time{}
		}
		// A live busy Runtime can wedge in flight while keeping its Task
		// running and its Turn busy. Interrupt-then-replace is the only steer
		// mode that can reach it; a queued or in-turn steer may never apply.
		liveBusy := taskState.Status == "running" &&
			taskState.RuntimeActivity.Liveness == "live" &&
			taskState.RuntimeActivity.TurnActivity != "" &&
			taskState.RuntimeActivity.TurnActivity != "idle"
		if liveBusy {
			if busySince.IsZero() {
				busySince = time.Now()
			}
		} else {
			busySince = time.Time{}
		}
		if liveBusy && time.Since(lastProgress) >= app.noProgressAfter && time.Since(busySince) >= app.noProgressAfter {
			if noProgressAttempts >= hostedRuntimeRecoveryMaxAttempts {
				if !noProgressExhaustedLogged {
					app.logOperational("hosted Runtime is live busy without forward progress; recovery budget exhausted, wait for platform termination")
					noProgressExhaustedLogged = true
				}
			} else if !time.Now().Before(nextNoProgressAttempt) {
				nextNoProgressAttempt = time.Now().Add(app.noProgressAfter)
				watchdogRequestSeq++
				requestID := fmt.Sprintf("hosted-watchdog-%d-%d", time.Now().UnixNano(), watchdogRequestSeq)
				var conflict hostedControlConflictError
				mode, err := app.steerHostedTask(ctx, run, hostedNoProgressRecoveryDirective, hostedSteerOptions{ForceReplace: true, RequestID: requestID})
				if err != nil && errors.As(err, &conflict) {
					app.logOperational("hosted Runtime interrupt-then-replace steer rejected: %v; try daemon-chosen steer mode", err)
					mode, err = app.steerHostedTask(ctx, run, hostedNoProgressRecoveryDirective, hostedSteerOptions{RequestID: requestID + "-queued"})
				}
				if err != nil {
					if errors.As(err, &conflict) {
						app.logOperational("hosted Runtime no-progress recovery deferred: %v", err)
					} else {
						noProgressAttempts++
						app.logOperational("hosted Runtime no-progress recovery attempt %d/%d failed: %v", noProgressAttempts, hostedRuntimeRecoveryMaxAttempts, err)
					}
				} else {
					noProgressAttempts++
					noProgressExhaustedLogged = false
					if mode == "" {
						app.logOperational("hosted Runtime no-progress recovery attempt %d/%d accepted", noProgressAttempts, hostedRuntimeRecoveryMaxAttempts)
					} else {
						app.logOperational("hosted Runtime no-progress recovery attempt %d/%d accepted (mode %s)", noProgressAttempts, hostedRuntimeRecoveryMaxAttempts, mode)
					}
				}
			}
		}
		if hostedRuntimeRecoverable(taskState.Status) {
			if !sawRunning {
				if _, drainErr := app.drainTranscript(ctx, run, stdout, masker, cursor, nil); drainErr != nil {
					if contextEnded(drainErr) {
						return nil
					}
					return fmt.Errorf("final hosted Transcript drain: %w", drainErr)
				}
				return errors.New("hosted Runtime failed")
			}
			if recoveryAttempts >= hostedRuntimeRecoveryMaxAttempts {
				if !recoveryExhaustedLogged {
					app.logOperational("hosted Runtime is %s; recovery budget exhausted, wait for platform termination", taskState.Status)
					recoveryExhaustedLogged = true
				}
			} else if !time.Now().Before(nextRecoveryAttempt) {
				nextRecoveryAttempt = time.Now().Add(app.recoveryBackoff())
				if err := app.resumeHostedTask(ctx, run); err != nil {
					var conflict hostedControlConflictError
					if errors.As(err, &conflict) {
						app.logOperational("hosted Runtime recovery deferred: %v", err)
					} else {
						recoveryAttempts++
						app.logOperational("hosted Runtime recovery attempt %d/%d failed: %v", recoveryAttempts, hostedRuntimeRecoveryMaxAttempts, err)
					}
				} else {
					recoveryAttempts++
					recoveryExhaustedLogged = false
					app.logOperational("hosted Runtime recovery attempt %d/%d accepted", recoveryAttempts, hostedRuntimeRecoveryMaxAttempts)
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func hostedRuntimeRecoverable(status string) bool {
	return status == "failed" || status == "interrupted" || status == "stopped"
}

func (app *HTTPApp) recoveryBackoff() time.Duration {
	return app.pollPeriod * 8
}

// hostedSteerOptions carries the Harness Steering controls the daemon /steer
// contract supports: force_replace selects interrupt-then-replace for a
// wedged busy Turn, and request_id keeps one recovery attempt idempotent.
type hostedSteerOptions struct {
	ForceReplace bool
	RequestID    string
}

func (app *HTTPApp) steerHostedTask(ctx context.Context, run HostedEvaluationReference, message string, options hostedSteerOptions) (string, error) {
	payload := map[string]any{"message": message, "submitted_by": "hosted-controller"}
	if options.ForceReplace {
		payload["force_replace"] = true
	}
	if options.RequestID != "" {
		payload["request_id"] = options.RequestID
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, app.baseURL+"/api/projects/"+run.ProjectID+"/tasks/"+run.TaskID+"/steer", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := app.client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	detail := strings.TrimSpace(string(body))
	if response.StatusCode == http.StatusConflict {
		if detail == "" {
			detail = http.StatusText(response.StatusCode)
		}
		return "", hostedControlConflictError{detail: detail}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if detail == "" {
			detail = http.StatusText(response.StatusCode)
		}
		return "", fmt.Errorf("steer hosted Runtime: daemon returned HTTP %d: %s", response.StatusCode, detail)
	}
	var accepted struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(body, &accepted)
	return accepted.Mode, nil
}

func (app *HTTPApp) resumeHostedTask(ctx context.Context, run HostedEvaluationReference) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, app.baseURL+"/api/projects/"+run.ProjectID+"/tasks/"+run.TaskID+"/resume", strings.NewReader(`{}`))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := app.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	detail := strings.TrimSpace(string(body))
	if response.StatusCode == http.StatusConflict {
		if detail == "" {
			detail = http.StatusText(response.StatusCode)
		}
		return hostedControlConflictError{detail: detail}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if detail == "" {
			detail = http.StatusText(response.StatusCode)
		}
		return fmt.Errorf("resume hosted Runtime: daemon returned HTTP %d: %s", response.StatusCode, detail)
	}
	return nil
}

func (app *HTTPApp) logOperational(format string, args ...any) {
	if app == nil || app.diagnostics == nil {
		return
	}
	_, _ = fmt.Fprintf(app.diagnostics, format+"\n", args...)
}

func contextEnded(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func (app *HTTPApp) request(ctx context.Context, method, path string, input, output any) error {
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, app.baseURL+path, body)
	if err != nil {
		return err
	}
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := app.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("daemon returned HTTP %d", response.StatusCode)
	}
	if output == nil || response.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(response.Body).Decode(output); err != nil {
		return fmt.Errorf("decode daemon response: %w", err)
	}
	return nil
}
