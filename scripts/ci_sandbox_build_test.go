package scripts_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSandboxShellScriptsAreExecutable(t *testing.T) {
	repoRoot := repoRoot(t)
	scripts := []string{
		"scripts/build-release-binaries.sh",
		"scripts/ci-sandbox-smoke-required.sh",
		"scripts/smoke-sandbox-fgs-live.sh",
		"scripts/with-pentestd-live.sh",
	}

	for _, script := range scripts {
		t.Run(script, func(t *testing.T) {
			info, err := os.Stat(filepath.Join(repoRoot, script))
			if err != nil {
				t.Fatalf("stat script: %v", err)
			}
			if info.Mode().Perm()&0111 == 0 {
				t.Fatalf("%s is not executable; CI invokes shell scripts directly", script)
			}
		})
	}
}

func TestSandboxLiveSmokeRunsFGSContainerAcceptance(t *testing.T) {
	script, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "smoke-sandbox-fgs-live.sh"))
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, string(script), "PENTEST_SANDBOX_FGS_SMOKE=1")
	assertContains(t, string(script), "TestSandboxFGSOutboxLive")
	dockerfile, err := os.ReadFile(filepath.Join(repoRoot(t), "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	smoke := strings.Split(strings.Split(string(dockerfile), "FROM alpine:3.22 AS smoke")[1], "FROM kalilinux/")[0]
	assertContains(t, smoke, "COPY --from=pentestctl-build /out/pentestctl /usr/local/bin/pentestctl")
}

func TestSandboxDockerfilePinsAndChecksPi(t *testing.T) {
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot(t), "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	for _, required := range []string{
		"ARG PI_VERSION=1.8.0",
		"@earendil-works/pi-coding-agent@${PI_VERSION}",
		"command -v pi",
		"ARG DSH_VERSION=0.2.3-alpha.4",
		"@deepseek-ai/dsh@${DSH_VERSION}",
		"command -v dsh",
		"ARG CLAUDE_CODE_VERSION=2.1.346",
		"@anthropic-ai/claude-code@${CLAUDE_CODE_VERSION}",
		"ARG CODEX_VERSION=0.177.3",
		"@openai/codex@${CODEX_VERSION}",
		"ARG PI_SUBAGENTS_VERSION=0.26.3",
		"@tintinweb/pi-subagents@${PI_SUBAGENTS_VERSION}",
		"ARG PI_WEB_ACCESS_VERSION=0.48.0",
		"pi-web-access@${PI_WEB_ACCESS_VERSION}",
		"ARG HTTPX_VERSION=v1.9.0",
		"github.com/projectdiscovery/httpx/cmd/httpx@${HTTPX_VERSION}",
		"ARG AGENT_BROWSER_VERSION=0.45.0",
		"agent-browser@${AGENT_BROWSER_VERSION}",
		"ARG NODE_VERSION=24.22.3",
		"ENV PATH=/opt/node-v${NODE_VERSION}/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	} {
		if !strings.Contains(dockerfile, required) {
			t.Fatalf("sandbox Dockerfile must pin and check Pi; missing %q", required)
		}
	}
	if strings.Contains(dockerfile, "@earendil-works/pi-coding-agent@latest") {
		t.Fatal("sandbox Dockerfile must not resolve Pi from a mutable latest tag")
	}
	if strings.Contains(dockerfile, "@deepseek-ai/dsh@latest") {
		t.Fatal("sandbox Dockerfile must not resolve DSH from a mutable latest tag")
	}
	for _, mutable := range []string{
		"@anthropic-ai/claude-code@latest",
		"@openai/codex@latest",
		"@tintinweb/pi-subagents@latest",
		"pi-web-access@latest",
		"httpx@latest",
		"agent-browser@latest",
	} {
		if strings.Contains(dockerfile, mutable) {
			t.Fatalf("sandbox Dockerfile must not resolve %s from a mutable latest tag", mutable)
		}
	}
}

func TestSandboxDockerfileKeepsKaliLinuxHeadlessMetaPackage(t *testing.T) {
	repoRoot := repoRoot(t)
	dockerfilePath := filepath.Join(repoRoot, "docker", "pentest-sandbox", "Dockerfile")
	dockerfileBytes, err := os.ReadFile(dockerfilePath)
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	if !strings.Contains(dockerfile, "kali-linux-headless") {
		t.Fatal("sandbox Dockerfile must keep kali-linux-headless for the full Kali baseline")
	}

	for _, tool := range []string{
		"nmap", "sqlmap", "nuclei", "subfinder", "naabu", "ffuf", "dirsearch", "gitleaks", "nikto", "netexec",
		"default-jdk", "jadx", "apktool", "ghidra", "yara",
		"android-sdk-platform-tools", "seclists", "graphviz", "plantuml",
	} {
		if !strings.Contains(dockerfile, tool) {
			t.Fatalf("sandbox Dockerfile should keep explicit tool %q installed", tool)
		}
	}
}

func TestSandboxDockerfileStripsNmapFileCapabilities(t *testing.T) {
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot(t), "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	for _, required := range []string{
		"setcap -r /usr/lib/nmap/nmap",
		"nmap --version >/dev/null",
	} {
		assertContains(t, dockerfile, required)
	}

	aptInstall := strings.Index(dockerfile, "apt-get install")
	strip := strings.Index(dockerfile, "setcap -r /usr/lib/nmap/nmap")
	if aptInstall == -1 || strip == -1 || strip < aptInstall {
		t.Fatal("the nmap file-capability strip must run after the apt layer installs nmap")
	}
}

func TestSandboxDockerfileInstallsTheOfflineKnowledgeBaseline(t *testing.T) {
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot(t), "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	for _, required := range []string{
		"COPY docker/knowledge-baseline/install.sh /tmp/install-knowledge-baseline.sh",
		"bash /tmp/install-knowledge-baseline.sh",
		"COPY docker/knowledge-baseline/pentest-knowledge-lookup.sh /usr/local/bin/pentest-knowledge-lookup",
		"command -v pentest-knowledge-lookup",
	} {
		if !strings.Contains(dockerfile, required) {
			t.Fatalf("sandbox Dockerfile must install the shared knowledge baseline; missing %q", required)
		}
	}
}

func TestSandboxDockerfileProvidesQemuUserEmulation(t *testing.T) {
	repoRoot := repoRoot(t)
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot, "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	for _, required := range []string{
		"qemu-user-static",
		`"/usr/bin/${base}-static"`,
		"command -v qemu-x86_64 >/dev/null",
		"command -v qemu-x86_64-static",
		"command -v qemu-aarch64-static",
		"command -v qemu-arm-static",
		"command -v qemu-i386-static",
	} {
		if !strings.Contains(dockerfile, required) {
			t.Fatalf("sandbox Dockerfile must keep qemu user-mode emulation; missing %q", required)
		}
	}
}

func TestSandboxRuntimeImageProvidesPentestctlOnPath(t *testing.T) {
	repoRoot := repoRoot(t)
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot, "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	for _, required := range []string{
		"AS pentestctl-build",
		"go build -trimpath -o /out/pentestctl ./cmd/pentestctl",
		"COPY --from=pentestctl-build /out/pentestctl /usr/local/bin/pentestctl",
		"pentestctl --help | grep -q 'working-graph emit --input'",
	} {
		if !strings.Contains(dockerfile, required) {
			t.Fatalf("sandbox Runtime image must provide a verified pentestctl CLI; missing %q", required)
		}
	}
}

func TestSandboxDockerfileInstallsPipOnlyToolsViaPip(t *testing.T) {
	repoRoot := repoRoot(t)
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot, "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	if !strings.Contains(dockerfile, "cmake") || !strings.Contains(dockerfile, "pkg-config") {
		t.Fatal("sandbox Dockerfile must install cmake and pkg-config before pip-installing pwntools/unicorn")
	}
	pipLine := "pip3 install --no-cache-dir --ignore-installed pwntools frida-tools --break-system-packages"
	if !strings.Contains(dockerfile, pipLine) {
		t.Fatalf("sandbox Dockerfile should install pip-only tools together: %s", pipLine)
	}
	cryptoPipLine := "pip3 install --no-cache-dir pycryptodome z3-solver --break-system-packages"
	if !strings.Contains(dockerfile, cryptoPipLine) {
		t.Fatalf("sandbox Dockerfile should install crypto/RE python libs via pip: %s", cryptoPipLine)
	}
	aptStart := strings.Index(dockerfile, "apt-get install")
	aptEnd := strings.Index(dockerfile[aptStart:], "\nRUN")
	if aptEnd == -1 {
		aptEnd = len(dockerfile) - aptStart
	}
	aptBlock := dockerfile[aptStart : aptStart+aptEnd]
	for _, tool := range []string{"pwntools", "frida-tools"} {
		if strings.Contains(aptBlock, " "+tool) {
			t.Fatalf("%s has no apt package; it must not be installed via apt-get", tool)
		}
	}
}

func TestSandboxDockerfileKeepsProviderBridgeSourceInLateCacheLayer(t *testing.T) {
	repoRoot := repoRoot(t)
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot, "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	lockCopy := strings.Index(dockerfile, "COPY cmd/pentest-claude-sdk-bridge/package.json cmd/pentest-claude-sdk-bridge/package-lock.json /opt/pentest/claude-sdk-bridge/")
	sdkInstall := strings.Index(dockerfile, "npm ci --omit=dev")
	hostEntrypoint := strings.Index(dockerfile, "COPY docker/pentest-sandbox/host-proxy-only-entrypoint.sh")
	bridgeSource := strings.Index(dockerfile, "COPY cmd/pentest-claude-sdk-bridge/bridge.mjs")
	if lockCopy == -1 || sdkInstall == -1 || hostEntrypoint == -1 || bridgeSource == -1 {
		t.Fatalf("sandbox Dockerfile is missing Claude bridge build steps")
	}
	if strings.Contains(dockerfile, "npm install --prefix /opt/pentest/claude-sdk-bridge") {
		t.Fatal("sandbox Dockerfile must install Claude Agent SDK from package-lock.json via npm ci instead of a hardcoded version")
	}
	if lockCopy > sdkInstall || sdkInstall > hostEntrypoint {
		t.Fatal("Claude Agent SDK lockfile and dependency layer should remain before heavyweight sandbox tools")
	}
	if bridgeSource < hostEntrypoint {
		t.Fatal("Claude bridge source should be copied after heavyweight sandbox layers for cache reuse")
	}
}

func TestSandboxDockerfileExcludesRtk(t *testing.T) {
	repoRoot := repoRoot(t)
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot, "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)

	if strings.Contains(dockerfile, "refs/heads/") || strings.Contains(dockerfile, "install.sh | sh") {
		t.Fatal("sandbox Dockerfile must not pipe a mutable-branch remote script into sh")
	}
	for _, forbidden := range []string{
		"pi-rtk-optimizer",
		"npm:pi-rtk-optimizer",
		"RTK_VERSION",
		"rtk-ai/rtk",
		"rtk init --global",
		"/usr/local/bin/rtk",
		"/usr/bin/rtk",
	} {
		if strings.Contains(dockerfile, forbidden) {
			t.Fatalf("sandbox Dockerfile retains RTK content %q", forbidden)
		}
	}
}

func TestPullRequestSandboxSmokeSkipsFullKaliImageBuild(t *testing.T) {
	repoRoot := repoRoot(t)
	dockerfileBytes, err := os.ReadFile(filepath.Join(repoRoot, "docker", "pentest-sandbox", "Dockerfile"))
	if err != nil {
		t.Fatalf("read sandbox Dockerfile: %v", err)
	}
	dockerfile := string(dockerfileBytes)
	assertContains(t, dockerfile, "FROM alpine:3.22 AS smoke")
	assertContains(t, dockerfile, "FROM kalilinux/kali-rolling:latest AS runtime")

	makefileBytes, err := os.ReadFile(filepath.Join(repoRoot, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	makefile := string(makefileBytes)
	assertContains(t, makefile, "SANDBOX_SMOKE_IMAGE ?= cyberpenda-sandbox-smoke:ci")
	assertContains(t, makefile, "docker build --target smoke -t $(SANDBOX_SMOKE_IMAGE) -f docker/pentest-sandbox/Dockerfile .")
	assertContains(t, makefile, "go test -timeout 20m ./cmd/... ./internal/... ./scripts")

	workflowBytes, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("read CI workflow: %v", err)
	}
	workflow := string(workflowBytes)
	smokeJobStart := strings.Index(workflow, "  smoke-sandbox-fgs:")
	if smokeJobStart == -1 {
		t.Fatal("CI workflow must include the Sandbox FGS smoke job")
	}
	smokeJob := workflow[smokeJobStart:]
	for _, forbidden := range []string{
		"Validate full sandbox image build",
		"target: runtime",
	} {
		if strings.Contains(smokeJob, forbidden) {
			t.Fatalf("Sandbox FGS smoke job must not build the full Kali image: found %q", forbidden)
		}
	}
	assertContains(t, smokeJob, "make build-sandbox-smoke-image")
	assertContains(t, smokeJob, "PENTEST_SANDBOX_IMAGE: cyberpenda-sandbox-smoke:ci")
	assertContains(t, smokeJob, "\n          SANDBOX_IMAGE: cyberpenda-sandbox-smoke:ci")
	assertContains(t, smokeJob, "make smoke-compose-controlplane")
	assertContains(t, smokeJob, "CYBERPENDA_COMPOSE_SANDBOX_IMAGE: cyberpenda-sandbox-smoke:ci")
	assertContains(t, smokeJob, "CYBERPENDA_COMPOSE_USE_EXISTING_IMAGES: \"1\"")
}

func TestManualSandboxWorkflowBuildsAndPublishesImagePerPlatform(t *testing.T) {
	repoRoot := repoRoot(t)
	workflowPath := filepath.Join(repoRoot, ".github", "workflows", "publish-sandbox.yml")
	workflowBytes, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("read sandbox publication workflow: %v", err)
	}
	workflow := string(workflowBytes)

	assertContains(t, workflow, "workflow_dispatch:")
	assertContains(t, workflow, "image_tag:")
	assertContains(t, workflow, "default: latest")
	assertContains(t, workflow, "ghcr.io/${image_name}")

	assertContains(t, workflow, "workflow_call:")
	assertContains(t, workflow, "manifest_digest:")
	assertContains(t, workflow, "IMAGE_TAG: ${{ inputs.image_tag }}")
	assertContains(t, workflow, `"${IMAGE}:${major}.${minor}.${patch}${suffix}"`)
	assertContains(t, workflow, `"${IMAGE}:${major}.${minor}" "-t" "${IMAGE}:latest"`)
	if strings.Contains(workflow, `if [ -z "${suffix}" ]`) {
		t.Fatal("sandbox release tags must stay aligned with app image tags for prereleases")
	}
	assertContains(t, workflow, "publish-sandbox-image:")
	assertContains(t, workflow, "publish-sandbox-manifest:")
	assertContains(t, workflow, "file: docker/pentest-sandbox/Dockerfile")
	assertContains(t, workflow, "Free disk space for sandbox image")
	assertContains(t, workflow, "/usr/share/dotnet")
	assertContains(t, workflow, "/usr/local/lib/android")
	assertContains(t, workflow, "${AGENT_TOOLSDIRECTORY:-}")
	assertContains(t, workflow, "docker system prune -af")
	assertContains(t, workflow, "matrix:")
	assertContains(t, workflow, "include:")
	assertContains(t, workflow, "linux/amd64")
	assertContains(t, workflow, "linux/arm64")
	assertContains(t, workflow, "runner: ubuntu-latest")
	assertContains(t, workflow, "runner: ubuntu-24.04-arm")
	assertContains(t, workflow, "runs-on: ${{ matrix.runner }}")
	assertContains(t, workflow, "platforms: ${{ matrix.platform }}")
	assertContains(t, workflow, "push-by-digest=true")
	assertContains(t, workflow, "steps.build.outputs.digest")

	assertContains(t, workflow, "pattern: sandbox-image-digest-*")
	assertContains(t, workflow, "merge-multiple: true")
	assertContains(t, workflow, "docker buildx imagetools create")

	if strings.Contains(workflow, "file: docker/pentest-sandbox/Dockerfile\n          platforms: linux/amd64,linux/arm64") {
		t.Fatal("manual sandbox workflow must not build both sandbox platforms in one Buildx invocation")
	}
	if strings.Contains(workflow, "docker/setup-qemu-action") {
		t.Fatal("manual sandbox workflow must use native per-platform runners instead of QEMU")
	}

}
