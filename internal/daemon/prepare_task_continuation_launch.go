package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"pentest/internal/adapters"
	"pentest/internal/blackboardv2"

	"pentest/internal/project"
	"pentest/internal/projectinterface"
	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/workinggraph"
)

func (server *Server) prepareTaskContinuationLaunch(created task.Task, plan taskLaunchPlan, goal string) (task.TaskContinuation, taskLaunchPlan, error) {
	if plan.BlackboardProjection != runner.BlackboardProjectionOmitted {
		if created.BlackboardProtocol == "fgs" {
			return server.prepareFGSContinuationLaunch(created, plan, goal)
		}
		return server.prepareBlackboardV2ContinuationLaunch(created, plan, goal)
	}
	_, continuation, err := server.tasks.CreateContinuationLaunchWithoutBlackboard(context.Background(), task.ContinuationLaunchRequest{
		ProjectID: created.ProjectID, TaskID: created.ID, RuntimeProfileID: created.RuntimeProfileID,
		RuntimeProvider: string(plan.ResolvedProfile.Provider), Runner: created.Runner,
		RuntimeConfig: plan.CapturedRuntimeConfig, SteeringEventIDs: plan.BlackboardV2SteeringEventIDs,
		NativeSessionID: plan.NativeResumeSessionID, NativeSessionPath: plan.NativeResumeSessionPath,
	})
	if err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, err
	}
	return continuation, plan, nil
}

func (server *Server) failProviderSessionLaunch(taskID, continuationID string, cause error) {
	// The durable Continuation already exists at this point. Marking both
	// records terminal prevents an unbound pending Continuation from looking
	// resumable after a factory crash or setup rejection.
	// Backend log carries the full unredacted cause chain (server-only
	// diagnostics) so operators see the real docker/bridge failure; the
	// persisted lifecycle event and HTTP error carry the redacted detail.
	if server.logger != nil && cause != nil {
		underlying := errors.Unwrap(cause)
		if underlying == nil {
			underlying = cause
		}
		server.logger.Printf("provider session setup failed task=%s continuation=%s cause=%v", taskID, continuationID, underlying)
	}
	lifecycleError := "provider session setup failed"
	if cause != nil {
		lifecycleError = cause.Error()
	}
	_, _ = server.tasks.AppendContinuationEvent(taskID, continuationID, task.EventKindLifecycle, task.EventPayload{
		"phase": "provider_session_setup_failed", "error": lifecycleError,
	})
	_, _ = server.tasks.UpdateContinuationStatus(continuationID, task.StatusFailed)
	_, _ = server.tasks.UpdateStatus(taskID, task.StatusFailed)
}

// newProviderSessionFactoryError wraps a setup failure with the stable phase
// label and a redacted, human-readable detail for the frontend. Credential
// values from the launch snapshot are masked in addition to shape-based
// redaction so the cause can be shown without leaking secrets.
func newProviderSessionFactoryError(cause error, credentials map[string]string) *providerSessionFactoryError {
	return &providerSessionFactoryError{cause: cause, detail: redactProviderSessionCause(cause, credentials)}
}

func redactProviderSessionCause(cause error, credentials map[string]string) string {
	if cause == nil {
		return ""
	}
	secrets := make([]string, 0, len(credentials))
	for _, value := range credentials {
		secrets = append(secrets, value)
	}
	redacted := adapters.NewRedactor(secrets).Redact(map[string]any{"detail": cause.Error()})
	detail, _ := redacted["detail"].(string)
	return strings.TrimSpace(detail)
}

func (server *Server) prepareFGSContinuationLaunch(created task.Task, plan taskLaunchPlan, goal string) (task.TaskContinuation, taskLaunchPlan, error) {
	var boundPlan taskLaunchPlan
	boundPlanHandoff := false
	defer func() {
		if !boundPlanHandoff {
			boundPlan.ControlPlaneLease.Release()
		}
	}()
	if plan.ValidatedLayout == nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, fmt.Errorf("Blackboard layout was not validated")
	}
	provider := plan.ResolvedProfile.Provider
	if provider == "" {
		profile, err := server.resolveTaskRuntimeProfile(created)
		if err != nil {
			return task.TaskContinuation{}, taskLaunchPlan{}, err
		}
		provider = profile.Provider
		plan.ResolvedProfile = profile
	}
	if !runner.BlackboardV2SupportsProvider(provider) {
		return task.TaskContinuation{}, taskLaunchPlan{}, fmt.Errorf("Blackboard launch projection is unsupported for provider %q", provider)
	}
	if plan.PreparedProjection == nil {
		prepared, err := server.prepareTaskConfigProjection(created, plan.ResolvedProfile, *plan.ValidatedLayout,
			plan.LaunchModelOverride, plan.LaunchReasoningEffort, plan.BlackboardProjection, true)
		if err != nil {
			return task.TaskContinuation{}, taskLaunchPlan{}, err
		}
		plan.PreparedProjection = prepared
	}
	layout, err := runner.PrepareBlackboardV2TaskLayout(server.runtimeRoot, created.ID, provider)
	if err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, err
	}
	plan.ValidatedLayout = &layout

	precommitPlan, err := server.buildTaskLaunchPlanWithBinding(
		created, goal, plan.LaunchModelOverride, plan.NativeResumeSessionID, plan.LaunchReasoningEffort,
		&continuationLaunchBinding{ConfinedProjection: true}, &plan,
	)
	if err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, err
	}
	precommitPlan.ControlPlaneLease.Release()
	mergeFixedAtLaunchRuntimeConfig(plan.CapturedRuntimeConfig, precommitPlan.CapturedRuntimeConfig)

	ctx := context.Background()
	tx, err := server.db.BeginTx(ctx, nil)
	if err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, fmt.Errorf("begin FGS Continuation launch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	config, continuation, err := server.tasks.CreateContinuationLaunchTx(ctx, tx, task.ContinuationLaunchRequest{
		ProjectID: created.ProjectID, TaskID: created.ID, RuntimeProfileID: created.RuntimeProfileID,
		RuntimeProvider: string(provider), Runner: created.Runner, RuntimeConfig: plan.CapturedRuntimeConfig,
		SteeringEventIDs: plan.BlackboardV2SteeringEventIDs,
		NativeSessionID:  plan.NativeResumeSessionID, NativeSessionPath: plan.NativeResumeSessionPath,
	})
	if err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, err
	}
	plaintextGrant := ""
	if server.projectInterfaceGrants != nil {
		plaintextGrant, _, err = server.projectInterfaceGrants.IssueInTx(ctx, tx, projectinterface.IssueGrantRequest{
			ProjectID: created.ProjectID, TaskID: created.ID, ContinuationID: continuation.ID,
			RuntimeConfigVersionID: config.ID, RuntimeProfileID: created.RuntimeProfileID,
			RuntimePluginID: string(provider), Runner: string(created.Runner),
			Access: blackboardGrantAccessForMode(created.RunControls.BlackboardMode),
		})
		if err != nil {
			return task.TaskContinuation{}, taskLaunchPlan{}, fmt.Errorf("issue Continuation Interface capability: %w", err)
		}
	}
	binding := &continuationLaunchBinding{
		ConfinedProjection: true, InterfaceToken: plaintextGrant, ContinuationID: continuation.ID,
	}
	if created.RunControls.BlackboardMode != task.BlackboardModeDisabled {
		projection, prepareErr := workinggraph.NewService().Prepare(ctx, workinggraph.OwnerContext{
			Owner: created.OwnerContract(layout.Workdir), ContinuationID: continuation.ID, Workdir: layout.Workdir,
		})
		if prepareErr != nil {
			return task.TaskContinuation{}, taskLaunchPlan{}, prepareErr
		}
		binding.WorkingGraph = &projection
	}
	boundPlan, err = server.buildTaskLaunchPlanWithBinding(
		created, goal, plan.LaunchModelOverride, plan.NativeResumeSessionID, plan.LaunchReasoningEffort,
		binding, &plan,
	)
	if err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, err
	}
	mergeFixedAtLaunchRuntimeConfig(plan.CapturedRuntimeConfig, boundPlan.CapturedRuntimeConfig)
	if err := tx.Commit(); err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, fmt.Errorf("commit FGS Continuation launch: %w", err)
	}
	boundPlanHandoff = true
	return continuation, boundPlan, nil
}

func (server *Server) recoverActiveFGSContinuationFiles(ctx context.Context) error {
	rows, err := server.db.QueryContext(ctx, `
		SELECT c.task_id, c.runtime_provider, c.runner
		  FROM task_continuations c
		  JOIN tasks t ON t.id = c.task_id
		  JOIN projects p ON p.id = t.project_id
		 WHERE c.status IN ('pending', 'running')
		   AND p.blackboard_protocol = 'fgs'
		   AND COALESCE(json_extract(t.run_controls_json, '$.blackboard_mode'), 'working_graph') <> 'disabled'`)
	if err != nil {
		return fmt.Errorf("query active FGS continuations: %w", err)
	}
	type activeContinuation struct {
		taskID   string
		provider string
		runner   string
	}
	var items []activeContinuation
	for rows.Next() {
		var item activeContinuation
		if scanErr := rows.Scan(&item.taskID, &item.provider, &item.runner); scanErr != nil {
			rows.Close()
			return fmt.Errorf("scan active FGS continuation: %w", scanErr)
		}
		items = append(items, item)
	}
	rowErr := rows.Err()
	rows.Close()
	if rowErr != nil {
		return fmt.Errorf("iterate active FGS continuations: %w", rowErr)
	}
	for _, item := range items {
		provider := runtimeprofile.Provider(item.provider)
		if !runner.BlackboardV2SupportsProvider(provider) {
			continue
		}
		created, getErr := server.tasks.Get(item.taskID)
		if getErr != nil {
			return fmt.Errorf("recover FGS Continuation Task: %w", getErr)
		}
		layout, layoutErr := runner.PrepareBlackboardV2TaskLayout(server.runtimeRoot, item.taskID, provider)
		if layoutErr != nil {
			return fmt.Errorf("recover FGS layout: %w", layoutErr)
		}
		if projErr := runner.ProjectFGSFiles(layout, runner.RuntimeOwnerContext{
			Owner: created.OwnerContract(layout.Workdir), TaskType: created.Type, BlackboardProtocol: created.BlackboardProtocol,
			ScopeSnapshot: created.ScopeSnapshot, Provider: provider, Sandbox: task.Runner(item.runner) == task.RunnerSandbox,
		}); projErr != nil {
			return fmt.Errorf("recover FGS context: %w", projErr)
		}
	}
	return nil
}

func (server *Server) prepareBlackboardV2ContinuationLaunch(created task.Task, plan taskLaunchPlan, goal string) (task.TaskContinuation, taskLaunchPlan, error) {
	var boundPlan taskLaunchPlan
	boundPlanHandoff := false
	defer func() {
		if !boundPlanHandoff {
			boundPlan.ControlPlaneLease.Release()
		}
	}()
	if plan.ValidatedLayout == nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, fmt.Errorf("Blackboard v2 layout was not validated")
	}
	provider := plan.ResolvedProfile.Provider
	if provider == "" {
		profile, err := server.resolveTaskRuntimeProfile(created)
		if err != nil {
			return task.TaskContinuation{}, taskLaunchPlan{}, err
		}
		provider = profile.Provider
		plan.ResolvedProfile = profile
	}
	if !runner.BlackboardV2SupportsProvider(provider) {
		return task.TaskContinuation{}, taskLaunchPlan{}, fmt.Errorf("Blackboard v2 launch projection is unsupported for provider %q", provider)
	}
	if plan.PreparedProjection == nil {
		prepared, err := server.prepareTaskConfigProjection(created, plan.ResolvedProfile, *plan.ValidatedLayout,
			plan.LaunchModelOverride, plan.LaunchReasoningEffort, plan.BlackboardProjection, true)
		if err != nil {
			return task.TaskContinuation{}, taskLaunchPlan{}, err
		}
		plan.PreparedProjection = prepared
	}
	layout, err := runner.PrepareBlackboardV2TaskLayout(server.runtimeRoot, created.ID, provider)
	if err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, err
	}
	plan.ValidatedLayout = &layout
	var launchHeader blackboardv2.LaunchHeader
	launch, err := server.blackboardV2Continuity.CreateContinuation(context.Background(), blackboardv2.ContinuationLaunchRequest{
		ProjectID: created.ProjectID, TaskID: created.ID, RuntimeProfileID: created.RuntimeProfileID,
		RuntimeProvider: string(provider), Runner: created.Runner, RuntimeConfig: plan.CapturedRuntimeConfig,
		GrantAccess:      blackboardGrantAccessForMode(created.RunControls.BlackboardMode),
		SteeringEventIDs: plan.BlackboardV2SteeringEventIDs,
		NativeSessionID:  plan.NativeResumeSessionID, NativeSessionPath: plan.NativeResumeSessionPath,
		Precommit: func(projection blackboardv2.ContinuationLaunchProjection) error {
			launchHeader = blackboardv2.LaunchHeader{
				Runner: string(created.Runner), ScopePath: ".pentest/scope.json", BlackboardPath: ".pentest/blackboard.json",
				Schema: projection.Schema, Revision: projection.Revision,
			}
			// Codex completes projection here (networkless). Claude/Pi project
			// grant-less layout/config first; BindGrant re-projects with the
			// Continuation grant before the launch transaction commits.
			binding := &continuationLaunchBinding{V2Header: &launchHeader}
			var err error
			boundPlan, err = server.buildTaskLaunchPlanWithBinding(created, goal, plan.LaunchModelOverride, plan.NativeResumeSessionID, plan.LaunchReasoningEffort, binding, &plan)
			if err != nil {
				return err
			}
			// Precommit runs before CreateContinuationLaunchTx stores RuntimeConfig.
			// Copy only non-secret fixed-at-launch fields (Pi projected set) into
			// the map CreateContinuation will persist so native turn selection
			// can fail closed against the real projected set. Never copy auth,
			// env, or credential material from projection previews.
			mergeFixedAtLaunchRuntimeConfig(plan.CapturedRuntimeConfig, boundPlan.CapturedRuntimeConfig)
			return nil
		},
		BindGrant: func(plaintextGrant string, continuation task.TaskContinuation) error {
			if strings.TrimSpace(plaintextGrant) == "" {
				return nil
			}
			binding := &continuationLaunchBinding{V2Header: &launchHeader, InterfaceToken: plaintextGrant, ContinuationID: continuation.ID}
			if created.BlackboardProtocol == "fgs" && created.RunControls.BlackboardMode != task.BlackboardModeDisabled {
				projection, prepareErr := workinggraph.NewService().Prepare(context.Background(), workinggraph.OwnerContext{
					Owner: created.OwnerContract(layout.Workdir), ContinuationID: continuation.ID, Workdir: layout.Workdir,
				})
				if prepareErr != nil {
					return prepareErr
				}
				binding.WorkingGraph = &projection
			}
			var err error
			boundPlan, err = server.buildTaskLaunchPlanWithBinding(created, goal, plan.LaunchModelOverride, plan.NativeResumeSessionID, plan.LaunchReasoningEffort, binding, &plan)
			if err != nil {
				return err
			}
			// BindGrant runs after the config version is stored; still keep the
			// in-memory plan consistent for the returned boundPlan path.
			mergeFixedAtLaunchRuntimeConfig(plan.CapturedRuntimeConfig, boundPlan.CapturedRuntimeConfig)
			return nil
		},
	})
	if err != nil {
		return task.TaskContinuation{}, taskLaunchPlan{}, err
	}
	boundPlanHandoff = true
	return launch.Continuation, boundPlan, nil
}

func blackboardGrantAccessForMode(mode task.BlackboardMode) projectinterface.GrantAccess {
	if mode == task.BlackboardModeWorkingGraph {
		return projectinterface.GrantAccessReadOnly
	}
	return projectinterface.GrantAccessFull
}

// mergeFixedAtLaunchRuntimeConfig copies only non-secret fixed-at-launch fields
// from source into dest so CreateContinuationLaunchTx can persist Precommit
// projection results without a second config version. Credential values, auth
// previews, and env maps must never enter stored Task Runtime Configuration.
func mergeFixedAtLaunchRuntimeConfig(dest, source map[string]any) {
	if dest == nil || source == nil {
		return
	}
	if ids, ok := source["projected_model_provider_ids"]; ok {
		dest["projected_model_provider_ids"] = ids
		projection, _ := dest["config_projection"].(map[string]any)
		if projection == nil {
			projection = map[string]any{}
			dest["config_projection"] = projection
		}
		projection["projected_model_provider_ids"] = ids
	}
}

func (server *Server) recoverBlackboardV2ContinuationFiles(ctx context.Context) error {
	active, err := server.blackboardV2Continuity.ActiveSnapshots(ctx)
	if err != nil {
		return err
	}
	for _, snapshot := range active {
		provider := runtimeprofile.Provider(snapshot.RuntimeProvider)
		if !runner.BlackboardV2SupportsProvider(provider) {
			continue
		}
		created, err := server.tasks.Get(snapshot.TaskID)
		if err != nil {
			return fmt.Errorf("recover Blackboard v2 Continuation Task: %w", err)
		}
		layout, err := runner.PrepareBlackboardV2TaskLayout(server.runtimeRoot, snapshot.TaskID, provider)
		if err != nil {
			return fmt.Errorf("recover Blackboard v2 layout: %w", err)
		}
		if err := server.blackboardV2Continuity.MaterializeWorkingSnapshot(ctx, snapshot.ContinuationID); err != nil {
			return fmt.Errorf("recover Blackboard v2 Working Snapshot: %w", err)
		}
		if created.BlackboardProtocol == "fgs" {
			if err := runner.ProjectFGSFiles(layout, runner.RuntimeOwnerContext{
				Owner: created.OwnerContract(layout.Workdir), TaskType: created.Type, BlackboardProtocol: created.BlackboardProtocol,
				ScopeSnapshot: created.ScopeSnapshot, Provider: provider, Sandbox: snapshot.Runner == task.RunnerSandbox,
			}); err != nil {
				return fmt.Errorf("recover FGS context: %w", err)
			}
			continue
		}
		header := blackboardv2.LaunchHeader{
			Runner: string(snapshot.Runner), ScopePath: ".pentest/scope.json", BlackboardPath: ".pentest/blackboard.json",
			Schema: snapshot.Schema, Revision: snapshot.Revision,
		}
		if err := runner.ProjectBlackboardV2Files(layout, provider, header, created.ScopeSnapshot, created.Type); err != nil {
			return fmt.Errorf("recover Blackboard v2 context: %w", err)
		}
	}
	return nil
}

type taskLaunchDefaults struct {
	runtimeProfileID string
	runner           task.Runner
	project          project.Project
}

func (server *Server) applyTaskLaunchDefaults(projectID, requestedProfileID string, requestedRunner task.Runner) (taskLaunchDefaults, error) {
	found, err := server.projects.Get(projectID)
	if err != nil {
		return taskLaunchDefaults{}, err
	}

	resolved := taskLaunchDefaults{
		runtimeProfileID: requestedProfileID,
		runner:           requestedRunner,
		project:          found,
	}
	if resolved.runner == "" {
		resolved.runner = task.Runner(found.Defaults.Runner)
	}
	if resolved.runner == "" {
		resolved.runner = task.RunnerSandbox
	}
	return resolved, nil
}

func (server *Server) recordLoopbackRewriteEvent(created task.Task) {
	sandbox := created.Runner == task.RunnerSandbox
	if !sandbox {
		return
	}
	rewritten := runner.RewriteLoopbackTargets(created.Goal, sandbox)
	if rewritten == created.Goal {
		return
	}
	_, _ = server.tasks.AppendEvent(created.ID, task.EventKindLifecycle, task.EventPayload{
		"phase": "target_rewrite",
		"from":  created.Goal,
		"to":    rewritten,
		"note":  "loopback targets rewritten to host.docker.internal for sandbox runtime",
	})
}

func (server *Server) buildTaskLaunchPlan(created task.Task, goal string, launchModelOverride string, nativeResumeSessionID string, launchReasoningEffort string) (taskLaunchPlan, error) {
	launch := resolveOwnerBlackboardRuntimeLaunch(
		goal, created.RunControls.BlackboardMode == task.BlackboardModeDisabled,
	)
	return server.buildTaskLaunchPlanForBlackboardProjection(
		created, launch.goal, launchModelOverride, nativeResumeSessionID, launchReasoningEffort, launch.projection,
	)
}
