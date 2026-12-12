package daemon

import (
	"context"
	"fmt"

	"pentest/internal/runner"
)

// SetPreflightContainerRunnerForTest replaces the container CLI used by launch
// preflight's engine probes. Tests whose subject is not engine readiness use it
// to avoid paying a real `docker info`/`podman info` per launch; every other
// preflight check (scope, auth, runner, sandbox root) still runs unchanged.
func SetPreflightContainerRunnerForTest(server *Server, run runner.CommandRunner) {
	server.preflight = server.preflight.WithContainerRunner(run)
}

func ReadySandboxPreflightProbeForTest(_ context.Context, name string, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("missing container command for %s", name)
	}
	switch args[0] {
	case "info":
		return []byte("Server:\n Name: Docker\n Operating System: Docker Engine (test probe)\n"), nil
	case "create", "pull", "rm", "run", "start":
		return nil, nil
	case "image", "network", "volume":
		return []byte("[{}]"), nil
	default:
		return nil, fmt.Errorf("unexpected container command in test probe: %s %v", name, args)
	}
}
