#!/usr/bin/env python3
"""Prove Compose-hosted daemon to sibling-sandbox control-plane connectivity."""

from __future__ import annotations

import json
import os
import secrets
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
TIMEOUT_SEC = int(os.environ.get("CYBERPENDA_COMPOSE_SMOKE_TIMEOUT_SEC", "180"))


class EndpointHandler(BaseHTTPRequestHandler):
    def do_GET(self) -> None:
        self.send_response(200)
        self.end_headers()

    def log_message(self, format: str, *args: object) -> None:
        return


def start_endpoint_probe_server() -> tuple[ThreadingHTTPServer, int]:
    server = ThreadingHTTPServer(("0.0.0.0", 0), EndpointHandler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    return server, int(server.server_address[1])


def run(command: list[str], *, env: dict[str, str] | None = None, capture: bool = False) -> subprocess.CompletedProcess:
    result = subprocess.run(
        command,
        cwd=ROOT,
        env=env,
        text=True,
        capture_output=capture,
        check=False,
    )
    if result.returncode != 0:
        detail = ""
        if capture:
            detail = "\n" + (result.stdout + result.stderr).strip()
        raise RuntimeError(f"command failed ({result.returncode}): {' '.join(command)}{detail}")
    return result


def image_exists(image: str) -> bool:
    return subprocess.run(
        ["docker", "image", "inspect", image],
        cwd=ROOT,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        check=False,
    ).returncode == 0


def build_image(image: str, dockerfile: str, target: str | None = None) -> bool:
    use_existing = os.environ.get("CYBERPENDA_COMPOSE_USE_EXISTING_IMAGES") == "1"
    if use_existing and image_exists(image):
        print(f"using existing image {image}")
        return False
    command = ["docker", "build", "-t", image, "-f", dockerfile]
    if target:
        command.extend(["--target", target])
    command.append(".")
    print(f"building image {image}")
    run(command)
    return True


class API:
    def __init__(self, base: str, token: str):
        self.base = base.rstrip("/")
        self.token = token

    def request(self, method: str, path: str, body: dict | None = None, headers: dict[str, str] | None = None) -> dict:
        data = None
        request_headers = {"Authorization": f"Bearer {self.token}", "Accept": "application/json"}
        if headers:
            request_headers.update(headers)
        if body is not None:
            data = json.dumps(body, separators=(",", ":")).encode()
            request_headers["Content-Type"] = "application/json"
        request = urllib.request.Request(self.base + path, data=data, headers=request_headers, method=method)
        try:
            with urllib.request.urlopen(request, timeout=15) as response:
                raw = response.read()
        except urllib.error.HTTPError as error:
            raw = error.read().decode(errors="replace")
            raise RuntimeError(f"{method} {path} returned {error.code}: {raw}") from error
        if not raw:
            return {}
        try:
            return json.loads(raw)
        except json.JSONDecodeError as error:
            raise RuntimeError(f"{method} {path} returned invalid JSON: {raw!r}") from error


def compose_command(project: str) -> list[str]:
    return [
        "docker",
        "compose",
        "--project-name",
        project,
        "-f",
        "docker-compose.yaml",
        "-f",
        "docker-compose.smoke.yaml",
    ]


def compose_port(project: str, env: dict[str, str]) -> str:
    result = run(compose_command(project) + ["port", "cyberpenda", "8787"], env=env, capture=True)
    address = result.stdout.strip().splitlines()[-1]
    if ":" not in address:
        raise RuntimeError(f"compose did not report a host port: {address!r}")
    return "http://" + address


def wait_ready(api: API, deadline: float) -> None:
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(api.base + "/health", timeout=2) as response:
                if response.status == 200:
                    return
        except (OSError, urllib.error.URLError):
            pass
        time.sleep(0.5)
    raise RuntimeError("Compose daemon did not become healthy")


def wait_container(api: API, project_id: str, task_id: str, deadline: float) -> str:
    while time.time() < deadline:
        detail = api.request("GET", f"/api/projects/{project_id}/tasks/{task_id}")
        active = detail.get("active_continuation") or {}
        container = active.get("container_id") or ""
        if container:
            return container
        status = detail.get("status")
        if status in {"failed", "stopped", "completed"}:
            raise RuntimeError(f"task reached {status} before a sandbox container was bound")
        time.sleep(0.5)
    raise RuntimeError("sandbox container id was not bound before timeout")


def docker_exec(container: str, *command: str, stdin: str | None = None) -> str:
    result = subprocess.run(
        ["docker", "exec", "-i", container, *command],
        cwd=ROOT,
        input=stdin,
        text=True,
        capture_output=True,
        check=False,
    )
    if result.returncode != 0:
        raise RuntimeError(f"docker exec failed ({result.returncode}): {' '.join(command)}\n{(result.stdout + result.stderr).strip()}")
    return result.stdout


def cleanup_containers(image: str, volume: str) -> None:
    result = subprocess.run(
        ["docker", "ps", "-aq", "--filter", f"ancestor={image}", "--filter", f"volume={volume}"],
        text=True,
        capture_output=True,
        check=False,
    )
    ids = [line.strip() for line in result.stdout.splitlines() if line.strip()]
    if ids:
        subprocess.run(["docker", "rm", "-f", *ids], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)


def main() -> int:
    slug = f"{int(time.time())}-{os.getpid()}"
    project = f"cyberpenda-smoke-{slug}"
    app_image = os.environ.get("CYBERPENDA_COMPOSE_APP_IMAGE", f"cyberpenda-compose-smoke:{slug}")
    sandbox_image = os.environ.get("CYBERPENDA_COMPOSE_SANDBOX_IMAGE", f"cyberpenda-sandbox-smoke:{slug}")
    token = secrets.token_hex(24)
    env = os.environ.copy()
    env.update(
        {
            "PENTEST_AUTH_TOKEN": token,
            "CYBERPENDA_PORT": "0",
            "CYBERPENDA_DATA_VOLUME": f"{project}-data",
            "PENTEST_SANDBOX_IMAGE": sandbox_image,
            "CYBERPENDA_COMPOSE_APP_IMAGE": app_image,
            "CYBERPENDA_COMPOSE_CONTAINER_NAME": project,
        }
    )
    endpoint_server, endpoint_port = start_endpoint_probe_server()
    built_app = build_image(app_image, "docker/pentestd/Dockerfile")
    built_sandbox = build_image(sandbox_image, "docker/pentest-sandbox/Dockerfile", "smoke")
    compose = compose_command(project)
    api: API | None = None
    project_id = ""
    task_id = ""
    exit_code = 1
    try:
        print(f"starting compose project {project}")
        run(compose + ["up", "-d"], env=env)
        api = API(compose_port(project, env), token)
        deadline = time.time() + TIMEOUT_SEC
        wait_ready(api, deadline)
        print("daemon healthy")

        created_project = api.request(
            "POST",
            "/api/projects",
            {"name": "Compose control-plane smoke", "kind": "pentest", "scope": {"domains": ["example.test"]}},
        )
        project_id = created_project["id"]
        provider = api.request(
            "POST",
            "/api/model-providers",
            {
                "name": "Compose smoke provider",
                "base_url": f"http://host.docker.internal:{endpoint_port}/v1",
                "protocols": ["openai_chat_completions"],
                "catalog": {"manual": ["smoke-model"], "default_model": "smoke-model"},
            },
        )
        key_env = provider["api_key_env"]
        api.request(
            "PUT",
            "/api/credential-bindings",
            {"credential_ref": key_env, "source": {"kind": "literal", "value": "sk-compose-smoke", "destination_env": key_env}},
        )
        profile = api.request(
            "POST",
            "/api/runtime-profiles",
            {
                "name": "Compose smoke Pi",
                "provider": "pi",
                "fields": {"binary_path": "/usr/local/bin/pi", "model_provider_id": provider["id"], "default_runner": "sandbox"},
            },
        )
        created_task = api.request(
            "POST",
            f"/api/projects/{project_id}/tasks",
            {
                "type": "pentest",
                "goal": "Compose control-plane smoke; no model work is required.",
                "runtime_profile_id": profile["id"],
                "runner": "sandbox",
                "run_controls": {"blackboard_mode": "working_graph"},
            },
        )
        task_id = created_task["id"]
        container = wait_container(api, project_id, task_id, deadline)
        print(f"sandbox container {container[:12]} running")
        docker_exec(container, "test", "-S", "/task/controlplane/control-plane.sock")
        payload = json.dumps(
            {
                "operations": [
                    {"op": "goal.create", "key": "goal:compose-smoke", "title": "Compose control-plane smoke", "success_criteria": "Read an accepted Fact through the control-plane socket"},
                    {"op": "step.create", "key": "step:compose-smoke", "goal": "goal:compose-smoke", "action": "Publish from the Compose sandbox"},
                    {"op": "fact.append", "key": "fact:compose-smoke", "step": "step:compose-smoke", "summary": "Compose sandbox control-plane round trip", "body": "Compose smoke"},
                    {"op": "step.transition", "key": "step:compose-smoke", "from": "open", "to": "done", "outputs": ["fact:compose-smoke"]},
                    {"op": "goal.transition", "key": "goal:compose-smoke", "from": "open", "to": "done", "facts": ["fact:compose-smoke"], "summary": "Compose smoke passed"},
                ]
            },
            separators=(",", ":"),
        )
        published = json.loads(
            docker_exec(container, "/usr/local/bin/pentestctl", "working-graph", "emit", "--input", "-", stdin=payload)
        )
        receipt_id = published.get("id")
        if not receipt_id:
            raise RuntimeError(f"FGS emit did not return a receipt id: {published!r}")
        while time.time() < deadline:
            status = json.loads(docker_exec(container, "/usr/local/bin/pentestctl", "working-graph", "status"))
            if status.get("action_required"):
                raise RuntimeError(f"FGS update requires action: {status!r}")
            receipts = status.get("receipts") or []
            if any(receipt.get("id") == receipt_id and receipt.get("state") == "applied" for receipt in receipts):
                break
            time.sleep(0.5)
        else:
            raise RuntimeError("FGS receipt was not applied before timeout")
        graph = json.loads(docker_exec(container, "/usr/local/bin/pentestctl", "working-graph", "read"))
        nodes = {node.get("key"): node for node in graph.get("nodes", [])}
        fact = nodes.get("fact:compose-smoke") or {}
        if nodes.get("goal:compose-smoke", {}).get("state") != "done" or nodes.get("step:compose-smoke", {}).get("state") != "done" or fact.get("body") != "Compose smoke":
            raise RuntimeError(f"unexpected FGS readback: {graph!r}")
        print("control-plane Unix socket FGS round trip passed")
        api.request("POST", f"/api/projects/{project_id}/tasks/{task_id}/stop", {})
        task_id = ""
        exit_code = 0
        return exit_code
    finally:
        if api is not None and project_id and task_id and os.environ.get("CYBERPENDA_COMPOSE_SMOKE_KEEP") != "1":
            try:
                api.request("POST", f"/api/projects/{project_id}/tasks/{task_id}/stop", {})
            except Exception:
                pass
        keep = os.environ.get("CYBERPENDA_COMPOSE_SMOKE_KEEP") == "1"
        if not keep:
            cleanup_containers(sandbox_image, f"{project}-data")
            down_env = env.copy()
            subprocess.run(compose + ["down", "-v", "--remove-orphans"], cwd=ROOT, env=down_env, check=False)
        endpoint_server.shutdown()
        endpoint_server.server_close()
        if not keep and built_app:
            subprocess.run(["docker", "image", "rm", "-f", app_image], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)
        if not keep and built_sandbox:
            subprocess.run(["docker", "image", "rm", "-f", sandbox_image], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as error:
        print(f"compose control-plane smoke failed: {error}", file=sys.stderr)
        sys.exit(1)
