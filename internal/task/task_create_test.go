package task_test

import (
	"errors"
	"testing"

	"pentest/internal/project"
	"pentest/internal/task"
)

// TestCreateCapturesGoalRunControlsAndScopeSnapshot proves the tracer bullet:
// launching a task captures the goal, run controls, the runtime profile id, the
// selected runner, and an immutable snapshot of the project scope at launch.
func TestCreateCapturesGoalRunControlsAndScopeSnapshot(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)

	projectID, err := projects.Create(
		"Acme",
		"",
		project.Scope{Domains: []string{"example.com"}, Notes: "live scope"},
		project.Defaults{},
	)
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	created, err := svc.Create(task.CreateRequest{
		ProjectID: projectID.ID,

		Type: task.TypePentest, Goal: "Enumerate example.com subdomains",
		RuntimeProfileID: "profile-1",
		Runner:           task.RunnerSandbox,
		RunControls: task.RunControls{
			SandboxNetwork: "host_proxy_only",
			Notes:          "business hours only",
			Extras:         map[string]string{"depth": "shallow"},
			Policy: task.TaskPolicy{
				MaxAttempts:            9,
				MaxWrongSubmissions:    4,
				MaxWallTimeSeconds:     3600,
				MaxConsecutiveFailures: 3,
				MaxRatingDrawdown:      40,
				MaxNoProgressSeconds:   900,
			},
		},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	if created.ID == "" {
		t.Fatal("expected task id")
	}
	if created.Goal != "Enumerate example.com subdomains" {
		t.Fatalf("expected goal, got %q", created.Goal)
	}
	if created.RuntimeProfileID != "profile-1" {
		t.Fatalf("expected runtime profile id, got %q", created.RuntimeProfileID)
	}
	if created.Runner != task.RunnerSandbox {
		t.Fatalf("expected sandbox runner, got %q", created.Runner)
	}
	if created.Type != task.TypePentest {
		t.Fatalf("expected Pentest Task Type snapshot, got %q", created.Type)
	}
	if created.RunControls.Notes != "business hours only" {
		t.Fatalf("expected run-control notes, got %q", created.RunControls.Notes)
	}
	fetched, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if fetched.RunControls.SandboxNetwork != "host_proxy_only" {
		t.Fatalf("expected persisted sandbox network, got %q", fetched.RunControls.SandboxNetwork)
	}
	if fetched.RunControls.SandboxVPNTun {
		t.Fatal("expected sandbox VPN TUN off by default")
	}
	if fetched.RunControls.Policy.MaxWrongSubmissions != 4 || fetched.RunControls.Policy.MaxRatingDrawdown != 40 {
		t.Fatalf("expected immutable task policy snapshot, got %#v", fetched.RunControls.Policy)
	}
	if got := created.ScopeSnapshot.Domains; len(got) != 1 || got[0] != "example.com" {
		t.Fatalf("expected scope snapshot domain, got %#v", got)
	}
	if created.ScopeSnapshot.Notes != "live scope" {
		t.Fatalf("expected scope snapshot notes, got %q", created.ScopeSnapshot.Notes)
	}
	if created.Status != task.StatusPending {
		t.Fatalf("expected initial status pending, got %q", created.Status)
	}
}

func TestCreateCapturesExplicitCTFTaskTypeAndRejectsProjectKindMismatch(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)

	ctfProject, err := projects.CreateWithKind("Arena", "", project.KindCTFChallenge, project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create CTF Challenge Project: %v", err)
	}
	created, err := svc.Create(task.CreateRequest{
		ProjectID: ctfProject.ID,
		Type:      task.TypeCTFChallenge,
		Goal:      "Solve the selected challenge",
		Runner:    task.RunnerSandbox,
	})
	if err != nil {
		t.Fatalf("create CTF Challenge Task: %v", err)
	}
	if created.Type != task.TypeCTFChallenge {
		t.Fatalf("expected CTF Challenge Task Type snapshot, got %q", created.Type)
	}
	fetched, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("get CTF Challenge Task: %v", err)
	}
	if fetched.Type != task.TypeCTFChallenge {
		t.Fatalf("expected stored CTF Challenge Task Type snapshot, got %q", fetched.Type)
	}

	_, err = svc.Create(task.CreateRequest{
		ProjectID: ctfProject.ID,
		Type:      task.TypePentest,
		Goal:      "Run a Pentest Task",
		Runner:    task.RunnerSandbox,
	})
	if !errors.Is(err, task.ErrTaskTypeProjectKindMismatch) {
		t.Fatalf("expected Task Type and Project Kind mismatch, got %v", err)
	}
}

func TestCreateRejectsMissingTaskType(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)

	createdProject, err := projects.Create("Acme", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	_, err = svc.Create(task.CreateRequest{
		ProjectID: createdProject.ID,
		Goal:      "Inspect the target",
		Runner:    task.RunnerSandbox,
	})
	if !errors.Is(err, task.ErrInvalidTaskType) {
		t.Fatalf("expected explicit Task Type requirement, got %v", err)
	}
}

func TestCreateRejectsInvalidTaskPolicy(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, err := projects.Create("Acme", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	_, err = svc.Create(task.CreateRequest{
		ProjectID: proj.ID,

		Type: task.TypePentest, Goal: "solve challenges",
		Runner: task.RunnerSandbox,
		RunControls: task.RunControls{Policy: task.TaskPolicy{
			MaxAttempts: -1,
		}},
	})
	if !errors.Is(err, task.ErrInvalidTaskPolicy) {
		t.Fatalf("expected invalid task policy, got %v", err)
	}
}

func TestCreateRejectsMissingGoal(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})

	_, err := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "", Runner: task.RunnerSandbox})
	if !errors.Is(err, task.ErrMissingGoal) {
		t.Fatalf("expected ErrMissingGoal, got %v", err)
	}
}

func TestCreateRejectsUnsupportedRunner(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})

	_, err := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "do something", Runner: "kali-magic"})
	if !errors.Is(err, task.ErrUnsupportedRunner) {
		t.Fatalf("expected ErrUnsupportedRunner, got %v", err)
	}
}

func TestCreateDefaultsToWorkingGraphAndPersistsBlackboardMode(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})

	workingGraph, err := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "inspect", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatal(err)
	}
	if workingGraph.RunControls.BlackboardMode != task.BlackboardModeWorkingGraph {
		t.Fatalf("working-graph Task = %#v", workingGraph)
	}
	fetched, err := svc.Get(workingGraph.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fetched.RunControls.BlackboardMode != task.BlackboardModeWorkingGraph {
		t.Fatalf("persisted mode = %q", fetched.RunControls.BlackboardMode)
	}

	interactive, err := svc.Create(task.CreateRequest{
		ProjectID: proj.ID,
		Type:      task.TypePentest, Goal: "inspect interactively", Runner: task.RunnerSandbox,
		RunControls: task.RunControls{BlackboardMode: task.BlackboardModeInteractive},
	})
	if err != nil {
		t.Fatal(err)
	}
	if interactive.RunControls.BlackboardMode != task.BlackboardModeWorkingGraph {
		t.Fatalf("interactive Task = %#v", interactive)
	}
}

func TestCreatePersistsDisabledBlackboardMode(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})

	created, err := svc.Create(task.CreateRequest{
		ProjectID: proj.ID,
		Type:      task.TypePentest, Goal: "inspect without Blackboard", Runner: task.RunnerSandbox,
		RunControls: task.RunControls{BlackboardMode: task.BlackboardModeDisabled},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.RunControls.BlackboardMode != task.BlackboardModeDisabled {
		t.Fatalf("disabled Task = %#v", created)
	}

	reloaded, err := svc.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.RunControls.BlackboardMode != task.BlackboardModeDisabled {
		t.Fatalf("reloaded disabled Task = %#v", reloaded)
	}
}

func TestGetNormalizesMissingStoredBlackboardModeToWorkingGraph(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})
	created, err := svc.Create(task.CreateRequest{
		ProjectID: proj.ID, Type: task.TypePentest, Goal: "legacy Task", Runner: task.RunnerSandbox,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE tasks SET run_controls_json='{}' WHERE id=?`, created.ID); err != nil {
		t.Fatal(err)
	}

	reloaded, err := svc.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.RunControls.BlackboardMode != task.BlackboardModeWorkingGraph {
		t.Fatalf("normalized legacy Task = %#v", reloaded)
	}
}

func TestCreateRejectsInvalidBlackboardMode(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})

	_, err := svc.Create(task.CreateRequest{
		ProjectID: proj.ID,
		Type:      task.TypePentest, Goal: "inspect", Runner: task.RunnerSandbox,
		RunControls: task.RunControls{BlackboardMode: "automatic"},
	})
	if !errors.Is(err, task.ErrInvalidBlackboardMode) {
		t.Fatalf("error = %v", err)
	}
}

func TestCreateRejectsUnknownProject(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)

	_, err := svc.Create(task.CreateRequest{ProjectID: "missing", Type: task.TypePentest, Goal: "x", Runner: task.RunnerSandbox})
	if !errors.Is(err, task.ErrProjectNotFound) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}
}

// TestCreatePersistsSandboxVPNTunRunControl captures the opt-in TUN device
// capability so CTF OpenVPN clients can create /dev/net/tun inside the sandbox.
func TestCreatePersistsSandboxVPNTunRunControl(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, err := projects.Create("VPN CTF", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	created, err := svc.Create(task.CreateRequest{
		ProjectID:        proj.ID,
		Type:             task.TypePentest,
		Goal:             "Connect VPN then solve",
		RuntimeProfileID: "profile-1",
		Runner:           task.RunnerSandbox,
		RunControls: task.RunControls{
			SandboxVPNTun: true,
			ContainerCLI:  "podman",
		},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if !created.RunControls.SandboxVPNTun {
		t.Fatal("expected sandbox VPN TUN enabled on create")
	}
	if created.RunControls.ContainerCLI != "podman" {
		t.Fatalf("container_cli = %q, want podman", created.RunControls.ContainerCLI)
	}
	fetched, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if !fetched.RunControls.SandboxVPNTun {
		t.Fatal("expected sandbox VPN TUN to persist")
	}
	if fetched.RunControls.ContainerCLI != "podman" {
		t.Fatalf("persisted container_cli = %q", fetched.RunControls.ContainerCLI)
	}
}

func TestCreateRejectsInvalidContainerCLI(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, err := projects.Create("P", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	_, err = svc.Create(task.CreateRequest{
		ProjectID: proj.ID, Type: task.TypePentest, Goal: "g", Runner: task.RunnerSandbox,
		RunControls: task.RunControls{ContainerCLI: "containerd"},
	})
	if !errors.Is(err, task.ErrInvalidContainerCLI) {
		t.Fatalf("err = %v, want %v", err, task.ErrInvalidContainerCLI)
	}
}

// TestCreateRejectsSandboxVPNTunWithHostProxyOnly proves the two network
// shapes are mutually exclusive: host_proxy_only drops NET_ADMIN after the
// firewall is installed, which cannot host an in-sandbox OpenVPN client.
func TestCreateRejectsSandboxVPNTunWithHostProxyOnly(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, err := projects.Create("VPN CTF", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	_, err = svc.Create(task.CreateRequest{
		ProjectID:        proj.ID,
		Type:             task.TypePentest,
		Goal:             "Connect VPN then solve",
		RuntimeProfileID: "profile-1",
		Runner:           task.RunnerSandbox,
		RunControls: task.RunControls{
			SandboxNetwork: "host_proxy_only",
			SandboxVPNTun:  true,
		},
	})
	if !errors.Is(err, task.ErrSandboxVPNTunHostProxyConflict) {
		t.Fatalf("create error = %v, want %v", err, task.ErrSandboxVPNTunHostProxyConflict)
	}
}
