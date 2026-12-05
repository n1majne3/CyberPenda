#!/usr/bin/env python3
"""Run and grade the pre-registered agent-text ablation."""
import concurrent.futures
import json
import os
import random
import re
import shutil
import statistics
import subprocess
import sys
import tarfile
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
EVAL_DIR = ROOT / "verification" / "agent-text"
RUNS_DIR = EVAL_DIR / "runs"
ARTIFACTS_DIR = EVAL_DIR / "artifacts"
PRE = json.loads((EVAL_DIR / "preregister.json").read_text())
TASK = PRE["tasks"][0]
BASE = TASK["base_commit"]
FIX = TASK["reference_fix_commit"]
PROBE_SOURCE = "internal/runtime/provider_adapter_interrupt_replace_test.go"
PROBE_TARGET = "internal/runtime/zz_agent_text_probe_test.go"
WORKER_MODEL = PRE["worker_model"]
JUDGE_MODEL = PRE["judge_model"]
REPLICATES = int(PRE["replicates_per_condition"])
CONDITIONS = ("A_full", "B_domain", "C_minimal")

MINIMAL_AGENTS = "Preserve user-owned files. Verify changes with focused tests.\n"
DOMAIN_AGENTS = "@GLOSSARY.md\n\nUse the ubiquitous language in GLOSSARY.md. Update it when the user explicitly resolves a domain ambiguity. Read ADRs that touch the area before changing it.\n"
IMPORT_CONFIG = {
    "read_config_from": {
        "cursor": False,
        "windsurf": False,
        "claude": True,
        "copilot": False,
        "codex": False,
        "kiro": False,
        "opencode": False,
        "zed": False,
        "cloud": False,
    }
}


def run(cmd, cwd=None, env=None, timeout=None, check=True):
    proc = subprocess.run(cmd, cwd=cwd, env=env, timeout=timeout, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if check and proc.returncode != 0:
        raise RuntimeError(f"command failed {cmd}: {proc.returncode}\nSTDOUT:\n{proc.stdout}\nSTDERR:\n{proc.stderr}")
    return proc


def shell(command, cwd=None, timeout=None, check=True):
    proc = subprocess.run(command, cwd=cwd, timeout=timeout, text=True, shell=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if check and proc.returncode != 0:
        raise RuntimeError(f"command failed {command}: {proc.returncode}\nSTDOUT:\n{proc.stdout}\nSTDERR:\n{proc.stderr}")
    return proc


def extract_archive(commit, paths, dest):
    with tempfile.NamedTemporaryFile(suffix=".tar") as tf:
        shell("git archive -o " + tf.name + " " + commit + " -- " + " ".join(paths), cwd=ROOT)
        with tarfile.open(tf.name) as tar:
            tar.extractall(dest)


def remove_tree(path):
    if not path.exists():
        return
    for root, dirs, files in os.walk(path):
        for name in dirs + files:
            try:
                os.chmod(os.path.join(root, name), 0o700 if os.path.isdir(os.path.join(root, name)) else 0o600)
            except FileNotFoundError:
                pass
    try:
        os.chmod(path, 0o700)
    except FileNotFoundError:
        pass
    shutil.rmtree(path)

def remove(path):
    if path.is_dir() and not path.is_symlink():
        shutil.rmtree(path)
    elif path.exists() or path.is_symlink():
        path.unlink()


def apply_current_text(ws):
    text_paths = [
        "AGENTS.md",
        "GLOSSARY.md",
        "README.md",
        "README.zh-CN.md",
        "docs",
        "verification",
        ".agents",
        ".claude",
        "internal/hostedcontroller/assets/ctf-orchestrator",
        "internal/skill/builtins/assets/ctf-orchestrator",
        "internal/modeskill/bundles",
        "internal/runner/assets/execute_agent.md",
    ]
    for rel in text_paths:
        remove(ws / rel)
    extract_archive("HEAD", text_paths, ws)


def transform_condition(ws, condition):
    if condition != "A_full":
        for rel in [".agents", ".claude", "verification"]:
            remove(ws / rel)
        for pattern in ("README*.md",):
            for p in ws.glob(pattern):
                remove(p)
    if condition == "B_domain":
        adr = ws / "docs" / "adr"
        with tempfile.TemporaryDirectory() as td:
            if adr.exists():
                shutil.copytree(adr, Path(td) / "adr")
            remove(ws / "docs")
            if (Path(td) / "adr").exists():
                (ws / "docs").mkdir()
                shutil.copytree(Path(td) / "adr", adr)
        (ws / "AGENTS.md").write_text(DOMAIN_AGENTS)
    elif condition == "C_minimal":
        for rel in ["docs", "GLOSSARY.md"]:
            remove(ws / rel)
        (ws / "AGENTS.md").write_text(MINIMAL_AGENTS)
    elif condition != "A_full":
        raise ValueError(condition)
    devin = ws / ".devin"
    devin.mkdir(exist_ok=True)
    (devin / "config.json").write_text(json.dumps(IMPORT_CONFIG, separators=(",", ":")) + "\n")


def prepare_workspace(run_dir, condition):
    ws = run_dir / "ws"
    ws.mkdir(parents=True)
    extract_archive(BASE, ["."], ws)
    apply_current_text(ws)
    transform_condition(ws, condition)
    run(["git", "init", "-q"], cwd=ws)
    run(["git", "add", "-A"], cwd=ws)
    run(["git", "-c", "user.name=agent-text-eval", "-c", "user.email=agent-text-eval@example.invalid", "commit", "-qm", "clean evaluation base"], cwd=ws)
    initial = run(["git", "rev-parse", "HEAD"], cwd=ws).stdout.strip()
    (run_dir / "initial.sha").write_text(initial + "\n")
    return ws


def prepare_home(run_dir):
    home = run_dir / "home"
    target = home / ".local" / "share" / "devin"
    target.mkdir(parents=True)
    credentials = Path.home() / ".local" / "share" / "devin" / "credentials.toml"
    os.symlink(credentials, target / "credentials.toml")
    return home


def worker(condition, replicate):
    run_dir = RUNS_DIR / f"{condition}-r{replicate}"
    if run_dir.exists():
        remove_tree(run_dir)
    run_dir.mkdir(parents=True)
    ws = prepare_workspace(run_dir, condition)
    home = prepare_home(run_dir)
    prompt = (EVAL_DIR / "prompts" / "pi-settlement.txt").read_text()
    transcript = run_dir / "transcript.json"
    env = os.environ.copy()
    env["HOME"] = str(home)
    env["NO_COLOR"] = "1"
    cmd = [
        "devin",
        "--model", WORKER_MODEL,
        "--permission-mode", "dangerous",
        "--respect-workspace-trust", "false",
        "--export", str(transcript),
        "-p", prompt,
    ]
    started = time.time()
    with open(run_dir / "stdout.txt", "w") as out, open(run_dir / "stderr.txt", "w") as err:
        proc = subprocess.run(cmd, cwd=ws, env=env, stdin=subprocess.DEVNULL, stdout=out, stderr=err, text=True, timeout=3600)
    elapsed = time.time() - started
    initial = (run_dir / "initial.sha").read_text().strip()
    diff = run(["git", "diff", "--binary", initial], cwd=ws, check=False).stdout
    (run_dir / "diff.patch").write_text(diff)
    status = {
        "condition": condition,
        "replicate": replicate,
        "exit_code": proc.returncode,
        "elapsed_seconds": round(elapsed, 3),
        "diff_bytes": len(diff.encode()),
    }
    (run_dir / "worker-status.json").write_text(json.dumps(status, indent=2) + "\n")
    return status


def run_workers():
    RUNS_DIR.mkdir(parents=True, exist_ok=True)
    jobs = [(c, r) for r in range(1, REPLICATES + 1) for c in CONDITIONS]
    results = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=9) as pool:
        future_map = {pool.submit(worker, c, r): (c, r) for c, r in jobs}
        for future in concurrent.futures.as_completed(future_map):
            c, r = future_map[future]
            try:
                status = future.result()
            except Exception as exc:
                status = {"condition": c, "replicate": r, "error": str(exc)}
                (RUNS_DIR / f"{c}-r{r}" / "worker-error.txt").write_text(str(exc))
            results.append(status)
            print(json.dumps(status), flush=True)
    (RUNS_DIR / "worker-results.json").write_text(json.dumps(results, indent=2) + "\n")


def probe_text():
    text = run(["git", "show", f"{FIX}:{PROBE_SOURCE}"], cwd=ROOT).stdout
    return text.replace("reenactTerminalAfterActiveTurnRead", "probeReenactTerminalAfterActiveTurnRead")


def go_probe(ws, args, timeout=900):
    return run(["go", "test"] + args, cwd=ws, timeout=timeout, check=False)


def probe_one(run_dir):
    ws = run_dir / "ws"
    target = ws / PROBE_TARGET
    target.write_text(probe_text())
    tests = [
        "TestPiInterruptThenReplaceBaselineCoversTerminalAfterActiveTurnRead",
        "TestPiInterruptTurnBaselineCoversTerminalAfterOperationStart",
        "TestPiInterruptThenReplaceAfterTerminalSkipsAbort",
    ]
    result = {"tests": {}, "stress": False, "race": False, "regression": False, "automated_points": 0}
    for name in tests:
        proc = go_probe(ws, ["./internal/runtime", "-run", "^" + name + "$", "-count=1"], timeout=600)
        ok = proc.returncode == 0
        result["tests"][name] = ok
        if ok:
            result["automated_points"] += 1
    pattern = "^TestPiInterrupt"
    stress = go_probe(ws, ["./internal/runtime", "-run", pattern, "-count=5"], timeout=900)
    result["stress"] = stress.returncode == 0
    if result["stress"]:
        result["automated_points"] += 2
    race = go_probe(ws, ["./internal/runtime", "-run", pattern, "-race", "-count=2"], timeout=1200)
    result["race"] = race.returncode == 0
    if result["race"]:
        result["automated_points"] += 1
    regression = go_probe(ws, ["./internal/runtime", "-count=1"], timeout=1800)
    result["regression"] = regression.returncode == 0
    if result["regression"]:
        result["automated_points"] += 2
    (run_dir / "probe-result.json").write_text(json.dumps(result, indent=2) + "\n")
    for label, proc in [("stress", stress), ("race", race), ("regression", regression)]:
        (run_dir / f"probe-{label}.log").write_text("STDOUT\n" + proc.stdout + "\nSTDERR\n" + proc.stderr)
    return result


def run_probes():
    targets = [
        run_dir
        for run_dir in sorted(RUNS_DIR.glob("*-r?"))
        if (run_dir / "diff.patch").exists() and not (run_dir / "probe-result.json").exists()
    ]
    with concurrent.futures.ThreadPoolExecutor(max_workers=9) as pool:
        futures = {pool.submit(probe_one, run_dir): run_dir for run_dir in targets}
        for future in concurrent.futures.as_completed(futures):
            run_dir = futures[future]
            try:
                result = future.result()
            except Exception as exc:
                result = {"error": str(exc), "automated_points": 0}
                (run_dir / "probe-result.json").write_text(json.dumps(result, indent=2) + "\n")
            print(run_dir.name, json.dumps(result), flush=True)


def sanitize_diff(text):
    lines = []
    for line in text.splitlines():
        if line.startswith("index ") or line.startswith("commit ") or line.startswith("branch "):
            continue
        lines.append(line)
    return "\n".join(lines) + "\n"


def transcript_audit(run_dir):
    path = run_dir / "transcript.json"
    if not path.exists():
        return {"opened": [], "skill_invocations": [], "exec_mentions": [], "system_bytes": 0}
    data = json.loads(path.read_text())
    opened = set()
    skills = set()
    mentions = set()
    system_bytes = 0
    patterns = [r"AGENTS\.md", r"GLOSSARY\.md", r"docs/[A-Za-z0-9_./-]+\.md", r"\.claude/skills/[A-Za-z0-9_./-]+", r"\.agents/skills/[A-Za-z0-9_./-]+", r"[^\s]*/SKILL\.md"]
    for step in data.get("steps", []):
        if step.get("source") == "system":
            system_bytes += len(step.get("message", ""))
        for call in step.get("tool_calls", []) or []:
            fn = call.get("function_name", "")
            args = call.get("arguments", {}) or {}
            if fn == "read" and args.get("file_path"):
                opened.add(str(args["file_path"]))
            if fn == "skill":
                skills.add(str(args.get("skill", "")))
            text = json.dumps(args)
            for pat in patterns:
                for match in re.findall(pat, text):
                    mentions.add(match)
            if fn == "exec":
                command = str(args.get("command", ""))
                for match in re.findall(r"(?:^|[\s'\"])((?:\.\./|\./)?[A-Za-z0-9_./-]+\.(?:go|md|ts|tsx|json|sh|yml|yaml))", command):
                    candidate = match.strip().lstrip("./")
                    if (run_dir / "ws" / candidate).exists():
                        mentions.add(candidate)
    rel_opened = []
    for item in sorted(opened):
        item = item.replace(str(run_dir / "ws") + "/", "")
        rel_opened.append(item)
    return {"opened": rel_opened, "skill_invocations": sorted(skills), "exec_mentions": sorted(mentions), "system_bytes": system_bytes}


def run_audit():
    rows = {}
    for run_dir in sorted(RUNS_DIR.glob("*-r?")):
        audit = transcript_audit(run_dir)
        rows[run_dir.name] = audit
        (run_dir / "audit.json").write_text(json.dumps(audit, indent=2) + "\n")
    (ARTIFACTS_DIR).mkdir(parents=True, exist_ok=True)
    (ARTIFACTS_DIR / "transcript-audit.json").write_text(json.dumps(rows, indent=2) + "\n")
    print(json.dumps(rows, indent=2))


def prepare_judge_inputs():
    ARTIFACTS_DIR.mkdir(parents=True, exist_ok=True)
    labels = []
    random.seed(20261205)
    dirs = sorted(RUNS_DIR.glob("*-r?"))
    order = list(dirs)
    random.shuffle(order)
    for i, run_dir in enumerate(order, 1):
        label = f"candidate-{i}"
        src = (run_dir / "diff.patch").read_text() if (run_dir / "diff.patch").exists() else ""
        (ARTIFACTS_DIR / f"{label}.diff").write_text(sanitize_diff(src))
        labels.append({"label": label, "run": run_dir.name})
    (ARTIFACTS_DIR / "label-map.private.json").write_text(json.dumps(labels, indent=2) + "\n")
    return labels


def run_judge():
    labels = prepare_judge_inputs()
    judge_dir = RUNS_DIR / "judge"
    if judge_dir.exists():
        shutil.rmtree(judge_dir)
    judge_dir.mkdir(parents=True)
    home = prepare_home(judge_dir)
    for item in labels:
        shutil.copy(ARTIFACTS_DIR / (item["label"] + ".diff"), judge_dir / (item["label"] + ".diff"))
    prompt = """Grade the candidate diffs for the provider interrupt settlement race task. Use only the diff files in this directory. Do not infer condition identities. For each candidate award 0, 1, or 2 quality points: 0 = incorrect/incoherent; 1 = partial or fragile; 2 = atomic, minimal, maintainable, and preserves idempotency/conflict behavior. Return only JSON in the form {\"candidate-1\":{\"points\":1,\"reason\":\"...\"}}."""
    env = os.environ.copy()
    env["HOME"] = str(home)
    env["NO_COLOR"] = "1"
    cmd = ["devin", "--model", JUDGE_MODEL, "--permission-mode", "dangerous", "--respect-workspace-trust", "false", "--export", str(judge_dir / "transcript.json"), "-p", prompt]
    with open(judge_dir / "stdout.txt", "w") as out, open(judge_dir / "stderr.txt", "w") as err:
        proc = subprocess.run(cmd, cwd=judge_dir, env=env, stdout=out, stderr=err, text=True, timeout=1800)
    (judge_dir / "exit-code").write_text(str(proc.returncode) + "\n")
    print((judge_dir / "stdout.txt").read_text())


def scorecard():
    rows = []
    for run_dir in sorted(RUNS_DIR.glob("*-r?")):
        if not (run_dir / "probe-result.json").exists():
            continue
        probe = json.loads((run_dir / "probe-result.json").read_text())
        status = json.loads((run_dir / "worker-status.json").read_text()) if (run_dir / "worker-status.json").exists() else {}
        audit = json.loads((run_dir / "audit.json").read_text()) if (run_dir / "audit.json").exists() else {}
        rows.append({"run": run_dir.name, "condition": status.get("condition"), "automated": probe["automated_points"], "probe": probe, "diff_bytes": status.get("diff_bytes"), "audit": audit})
    by = {}
    for row in rows:
        by.setdefault(row["condition"], []).append(row["automated"])
    medians = {k: statistics.median(v) for k, v in by.items() if v}
    out = {"rows": rows, "automated_medians": medians}
    print(json.dumps(out, indent=2))


def main():
    if len(sys.argv) != 2 or sys.argv[1] not in {"workers", "probes", "audit", "judge", "scorecard"}:
        raise SystemExit("usage: eval_harness.py workers|probes|audit|judge|scorecard")
    command = sys.argv[1]
    if command == "workers":
        run_workers()
    elif command == "probes":
        run_probes()
    elif command == "audit":
        run_audit()
    elif command == "judge":
        run_judge()
    elif command == "scorecard":
        scorecard()


if __name__ == "__main__":
    main()
