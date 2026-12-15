.PHONY: dev ensure-web-deps build build-ui ensure-embed-stub install-git-hooks build-sandbox-image build-sandbox-smoke-image build-tsecbench-hosted-image smoke-tsecbench-hosted-image tsecbench-hosted-runtime-inventory build-tsecbench-hosted-bundle check-static test test-ci test-ci-rest test-ci-windows test-backend test-concurrency smoke-sandbox-fgs smoke-sandbox-executions smoke-compose-controlplane smoke-runtime-tasks clean

# Run the daemon and the Vite dev server together for local development.
# The Vite proxy forwards /api and /health to the daemon on :8787.
SANDBOX_IMAGE ?= ghcr.io/n1majne3/cyberpenda-sandbox:latest
SANDBOX_SMOKE_IMAGE ?= cyberpenda-sandbox-smoke:ci
TSECBENCH_HOSTED_IMAGE ?= cyberpenda-tsecbench-hosted:local
RUNTIME_RELEASE_CACHE_BUST ?= $(shell date +%s)
# Container CLI for the dev daemon: docker, podman, or auto (probe PATH,
# docker first). PENTEST_CONTAINER_CLI in the environment wins over auto.
CONTAINER_CLI ?= $(or $(PENTEST_CONTAINER_CLI),auto)

# macOS /bin/sh (bash 3.2) has no `wait -n`, so poll: if either child dies,
# surface the failure instead of silently running the other alone (which hid
# backend bind errors behind the foreground Vite output).
dev: build-ui
	@set -e; \
	trap 'kill 0' EXIT INT TERM; \
	go run ./cmd/pentestd -addr 127.0.0.1:8787 -db pentest.db -container-cli $(CONTAINER_CLI) -sandbox-image $(SANDBOX_IMAGE) & \
	backend_pid=$$!; \
	echo "dev: backend pid=$$backend_pid - waiting for http://127.0.0.1:8787/health ..."; \
	ready=0; \
	for _ in $$(seq 1 120); do \
		if curl -sf http://127.0.0.1:8787/health >/dev/null 2>&1; then ready=1; break; fi; \
		if ! kill -0 $$backend_pid 2>/dev/null; then \
			echo "dev: backend exited before becoming ready"; \
			exit 1; \
		fi; \
		sleep 0.25; \
	done; \
	if [ "$$ready" -ne 1 ]; then \
		echo "dev: backend did not become ready within 30s"; \
		exit 1; \
	fi; \
	echo "dev: backend ready"; \
	( cd web && npm run dev ) & \
	frontend_pid=$$!; \
	echo "dev: frontend pid=$$frontend_pid"; \
	while kill -0 $$backend_pid 2>/dev/null && kill -0 $$frontend_pid 2>/dev/null; do \
		sleep 0.5; \
	done; \
	if ! kill -0 $$backend_pid 2>/dev/null; then \
		echo "dev: backend exited - see errors above"; \
	else \
		echo "dev: frontend exited"; \
	fi; \
	exit 1

# Build the self-contained pentest sandbox image (no external base-image dependency).
build-sandbox-image:
	docker build --build-arg RUNTIME_RELEASE_CACHE_BUST=$(RUNTIME_RELEASE_CACHE_BUST) -t $(SANDBOX_IMAGE) -f docker/pentest-sandbox/Dockerfile .

# Build the small container-side HTTP probe used by pull-request live smoke.
# The full Runtime stage is validated by Buildx without loading its large image.
build-sandbox-smoke-image:
	docker build --target smoke -t $(SANDBOX_SMOKE_IMAGE) -f docker/pentest-sandbox/Dockerfile .

# Build the separate one-use TSecBench Hosted Image for its required platform.
build-tsecbench-hosted-image:
	docker buildx build --platform linux/amd64 --load --build-arg RUNTIME_RELEASE_CACHE_BUST=$(RUNTIME_RELEASE_CACHE_BUST) -t $(TSECBENCH_HOSTED_IMAGE) -f docker/tsecbench-hosted/Dockerfile .

# Exercise durable execution handles in a real Sandbox container without a model provider.
smoke-sandbox-executions: build-sandbox-smoke-image ensure-embed-stub
	PENTEST_SANDBOX_EXECUTION_SMOKE=1 PENTEST_SANDBOX_IMAGE=$(SANDBOX_SMOKE_IMAGE) go test ./internal/daemon -run TestSandboxExecutionHandlesLive -count=1

# Exercise the built image without added capabilities, networking, or mounts.
smoke-tsecbench-hosted-image:
	CYBERPENDA_TSECBENCH_HOSTED_IMAGE=$(TSECBENCH_HOSTED_IMAGE) go test ./scripts -run TestTSecBenchHostedImageSmokeWhenAnImageIsConfigured -count=1

# Print the exact current Runtime versions stored in the built image.
tsecbench-hosted-runtime-inventory:
	docker run --rm --network none --entrypoint cat $(TSECBENCH_HOSTED_IMAGE) /opt/cyberpenda/runtime-versions.json

# Export and verify the upload-ready TSecBench Hosted Delivery Bundle.
# Usage: make build-tsecbench-hosted-bundle TSECBENCH_BUNDLE_VERSION=v1
build-tsecbench-hosted-bundle:
	@test -n "$(TSECBENCH_BUNDLE_VERSION)" || (echo "TSECBENCH_BUNDLE_VERSION is required" >&2; exit 2)
	scripts/build-tsecbench-hosted-bundle.sh "$(TSECBENCH_BUNDLE_VERSION)" "$(TSECBENCH_HOSTED_IMAGE)"

# Prove sandbox Runtime Outbox delivery and accepted FGS reads.
smoke-sandbox-fgs:
	@PENTEST_SANDBOX_IMAGE=$(SANDBOX_IMAGE) bash scripts/smoke-sandbox-fgs-live.sh

# Prove a containerized daemon creates a sibling sandbox and serves its control plane.
smoke-compose-controlplane:
	python3 scripts/smoke-compose-controlplane.py

smoke-runtime-tasks:
	@PENTEST_SANDBOX_IMAGE=$(SANDBOX_IMAGE) python3 scripts/smoke-runtime-tasks-live.py

# Repair first-checkout, stale-lockfile, and npm optional-native-dependency
# installs before starting Vite or building the embedded UI.
ensure-web-deps:
	@node scripts/web-build-cli.mjs ensure-deps

# Build the React UI and copy it into the embed location (local, not committed).
build-ui:
	@node scripts/web-build-cli.mjs build-ui

# Ensure dist/ exists for //go:embed when no UI has been built yet.
ensure-embed-stub:
	@node scripts/web-build-cli.mjs ensure-embed-stub

# Enable repository-owned hooks for this checkout.
install-git-hooks:
	git config core.hooksPath .githooks

# Build the daemon binary with the UI embedded.
build: build-ui
	go build ./cmd/pentestd

# Run all Go tests.
test: test-backend

# CI default: unit/integration tests only (no Docker, no LLM credentials).
test-ci: test-backend

check-static:
	@files=$$(gofmt -l cmd internal scripts); \
	if [ -n "$$files" ]; then \
		echo "gofmt required:" >&2; \
		echo "$$files" >&2; \
		exit 1; \
	fi
	go vet ./cmd/... ./internal/... ./scripts

# CI shard helper: everything except the long internal/daemon package.
test-ci-rest: check-static ensure-embed-stub
	go test -timeout 20m $$(go list ./cmd/... ./internal/... ./scripts | grep -vxF 'pentest/internal/daemon')

test-concurrency: ensure-embed-stub
	go test -race -shuffle=on -cpu=1,4 -count=1 -timeout 10m ./internal/runtime ./internal/daemon -run '^Test(TaskStartupWaitRequiresDurableContinuation|CompletedTaskMessageQueuesOnceAndResumesSameTask|ResumeWaitsForTerminalHarnessReleaseThenLaunchesOnce|ResumeTimesOutWhenTerminalHarnessStaysActive|ServerCloseStopsActiveTaskHarnessBeforeClosingStore|OwnerHarnessCanStopBeforeRunningPersistence|HarnessShutdownAllAndWaitReleasesRuntimeWithoutFinalizingDurableState|SessionHarnessRebindsFinalEventsAndConfirmsStop|FGSOutboxAcceptedDuringRuntimeAndReadableByOperator)$$'

test-backend: check-static ensure-embed-stub
	go test -timeout 20m ./cmd/... ./internal/... ./scripts

# Windows CI: daemon code only. The scripts package pins POSIX-only
# deliverables (Makefile text, bash, chmod 600, LF endings); its tests are
# Linux-only by design. internal/daemon and internal/runner are excluded
# until their POSIX shell-script test doubles and sandbox container-path
# semantics are ported (tracked in issue #231). POSIX-only test doubles in
# the remaining packages skip in place on Windows.
test-ci-windows: ensure-embed-stub
	go test -timeout 20m $$(go list ./cmd/... ./internal/... | grep -vxF 'pentest/internal/daemon' | grep -vxF 'pentest/internal/runner')

# Live smokes (local):
#   make smoke-sandbox-fgs     — sandbox image + Runtime Outbox + FGS read, no LLM
#   make smoke-runtime-tasks   — Codex/Claude/Pi task smoke; needs Docker + provider creds
# Optional filters: PENTEST_SMOKE_ONLY=codex|claude_code|pi|pi_sandbox

clean:
	rm -rf web/dist pentestd
	# Drop generated embed assets; restore tracked //go:embed placeholder only.
	rm -rf internal/daemon/webfs/dist
	$(MAKE) ensure-embed-stub
