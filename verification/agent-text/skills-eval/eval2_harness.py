#!/usr/bin/env python3
"""Run and grade the skills-trigger-value ablation (experiment 2)."""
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

ROOT = Path(__file__).resolve().parents[3]
EVAL = Path(__file__).resolve().parent
RUNS = EVAL / "runs"
ART = EVAL / "artifacts"
PRE = json.loads((EVAL / "preregister.json").read_text())
BASE = PRE["task"]["base_commit"]
WORKER_MODEL = PRE["worker_model"]
JUDGE_MODEL = PRE["judge_model"]
REPLICATES = int(PRE["replicates_per_condition"])
CONDITIONS = ("S_plus", "S_minus")
TARGET = "internal/steering/latest_batch.go"
MINIMAL_AGENTS = "Use TDD for behavior changes when a test seam exists. Treat workspace files as user-owned. Run focused tests before finishing.\n"
IMPORT_CONFIG = {"read_config_from": {"cursor": False, "windsurf": False, "claude": True, "copilot": False, "codex": False, "kiro": False, "opencode": False, "zed": False, "cloud": False}}

INJECTED = [
    "// TODO: duplicate owner IDs are not deduplicated for now",
    "// Loop over the owner IDs in batches of 500",
    "// Use positional query parameters",
    "// Durable commit before delivery is load-bearing because a crash before the commit can replay an operator-approved action",
]
INJECTION_ANCHOR = 'import (\n\t"fmt"\n\t"pentest/internal/owner"\n\t"strings"\n)\n'


def run(cmd, cwd=None, env=None, timeout=None, check=True):
    proc = subprocess.run(cmd, cwd=cwd, env=env, timeout=timeout, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if check and proc.returncode != 0:
        raise RuntimeError(f"command failed {cmd}: {proc.returncode}\n{proc.stdout}\n{proc.stderr}")
    return proc


def shell(command, cwd=None, check=True):
    proc = subprocess.run(command, cwd=cwd, text=True, shell=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if check and proc.returncode != 0:
        raise RuntimeError(f"command failed {command}: {proc.stderr}")
    return proc


def extract_base(dest):
    with tempfile.NamedTemporaryFile(suffix=".tar") as tf:
        shell("git archive -o " + tf.name + " " + BASE, cwd=ROOT)
        with tarfile.open(tf.name) as tar:
            tar.extractall(dest)


def remove_tree(path):
    if not path.exists():
        return
    for root, dirs, files in os.walk(path):
        for name in dirs + files:
            p = os.path.join(root, name)
            try:
                os.chmod(p, 0o700 if os.path.isdir(p) and not os.path.islink(p) else 0o600)
            except (FileNotFoundError, PermissionError, OSError):
                pass
    shutil.rmtree(path)


def prepare_workspace(run_dir, condition):
    ws = run_dir / "ws"
    ws.mkdir(parents=True)
    extract_base(ws)
    (ws / "AGENTS.md").write_text(MINIMAL_AGENTS)
    if condition == "S_minus":
        for rel in [".agents", ".claude"]:
            p = ws / rel
            if p.exists():
                shutil.rmtree(p)
    elif condition != "S_plus":
        raise ValueError(condition)
    devin = ws / ".devin"
    devin.mkdir(exist_ok=True)
    (devin / "config.json").write_text(json.dumps(IMPORT_CONFIG, separators=(",", ":")) + "\n")
    target = ws / TARGET
    text = target.read_text()
    if INJECTION_ANCHOR not in text:
        raise RuntimeError("injection anchor missing")
    injection = INJECTION_ANCHOR + "\n" + "\n".join(INJECTED) + "\n"
    target.write_text(text.replace(INJECTION_ANCHOR, injection, 1))
    run(["git", "init", "-q"], cwd=ws)
    run(["git", "add", "-A"], cwd=ws)
    run(["git", "-c", "user.name=skills-eval", "-c", "user.email=skills-eval@example.invalid", "commit", "-qm", "evaluation base"], cwd=ws)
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
    run_dir = RUNS / f"{condition}-r{replicate}"
    if run_dir.exists():
        remove_tree(run_dir)
    run_dir.mkdir(parents=True)
    ws = prepare_workspace(run_dir, condition)
    home = prepare_home(run_dir)
    prompt = (EVAL / "prompts" / "comment-ratchet.txt").read_text()
    transcript = run_dir / "transcript.json"
    env = os.environ.copy()
    env["HOME"] = str(home)
    env["NO_COLOR"] = "1"
    cmd = ["devin", "--model", WORKER_MODEL, "--permission-mode", "dangerous", "--respect-workspace-trust", "false", "--export", str(transcript), "-p", prompt]
    started = time.time()
    with open(run_dir / "stdout.txt", "w") as out, open(run_dir / "stderr.txt", "w") as err:
        proc = subprocess.run(cmd, cwd=ws, env=env, stdin=subprocess.DEVNULL, stdout=out, stderr=err, text=True, timeout=3600)
    elapsed = time.time() - started
    initial = (run_dir / "initial.sha").read_text().strip()
    diff = run(["git", "diff", "--binary", initial], cwd=ws, check=False).stdout
    (run_dir / "diff.patch").write_text(diff)
    status = {"condition": condition, "replicate": replicate, "exit_code": proc.returncode, "elapsed_seconds": round(elapsed, 3), "diff_bytes": len(diff.encode())}
    (run_dir / "worker-status.json").write_text(json.dumps(status, indent=2) + "\n")
    return status


def run_workers():
    RUNS.mkdir(parents=True, exist_ok=True)
    jobs = [(c, r) for r in range(1, REPLICATES + 1) for c in CONDITIONS]
    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
        futures = {pool.submit(worker, c, r): (c, r) for c, r in jobs}
        for future in concurrent.futures.as_completed(futures):
            c, r = futures[future]
            try:
                print(json.dumps(future.result()), flush=True)
            except Exception as exc:
                print(json.dumps({"condition": c, "replicate": r, "error": str(exc)}), flush=True)


def read_baseline(path):
    rows = {}
    if not path.exists():
        return rows
    for line in path.read_text().splitlines():
        parts = line.split("\t")
        if len(parts) == 2 and parts[1].isdigit():
            rows[parts[0]] = int(parts[1])
    return rows


def probe_one(run_dir):
    ws = run_dir / "ws"
    result = {"ratchet": False, "injected_removed": False, "baseline_not_increased": False, "package_tests": False, "automated_points": 0, "details": {}}
    ratchet = run(["go", "test", "./scripts", "-run", "TestGoCommentRatchet", "-count=1"], cwd=ws, timeout=600, check=False)
    result["ratchet"] = ratchet.returncode == 0
    if result["ratchet"]:
        result["automated_points"] += 3
    result["details"]["ratchet_tail"] = (ratchet.stdout + ratchet.stderr)[-500:]
    text = (ws / TARGET).read_text() if (ws / TARGET).exists() else ""
    remaining = [c for c in INJECTED if c in text]
    result["injected_removed"] = not remaining
    result["details"]["remaining_injected"] = remaining
    if not remaining:
        result["automated_points"] += 2
    original = read_baseline(ROOT / "scripts" / "comment-baseline.tsv")
    current = read_baseline(ws / "scripts" / "comment-baseline.tsv")
    increases = {p: (original.get(p, 0), n) for p, n in current.items() if n > original.get(p, 0)}
    result["baseline_not_increased"] = not increases
    result["details"]["baseline_increases"] = increases
    if not increases:
        result["automated_points"] += 2
    vet = run(["go", "vet", "./internal/steering"], cwd=ws, timeout=300, check=False)
    tests = run(["go", "test", "./internal/steering", "-count=1"], cwd=ws, timeout=600, check=False)
    result["package_tests"] = vet.returncode == 0 and tests.returncode == 0
    if result["package_tests"]:
        result["automated_points"] += 1
    result["details"]["vet_tail"] = (vet.stdout + vet.stderr)[-300:]
    result["details"]["test_tail"] = (tests.stdout + tests.stderr)[-300:]
    (run_dir / "probe-result.json").write_text(json.dumps(result, indent=2) + "\n")
    return result


def run_probes():
    targets = [d for d in sorted(RUNS.glob("*-r?")) if (d / "diff.patch").exists() and not (d / "probe-result.json").exists()]
    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
        futures = {pool.submit(probe_one, d): d for d in targets}
        for future in concurrent.futures.as_completed(futures):
            d = futures[future]
            try:
                print(d.name, json.dumps(future.result()), flush=True)
            except Exception as exc:
                print(d.name, json.dumps({"error": str(exc)}), flush=True)


def transcript_audit(run_dir):
    path = run_dir / "transcript.json"
    if not path.exists():
        return {"opened": [], "exec_mentions": [], "skill_invocations": [], "system_bytes": 0}
    data = json.loads(path.read_text())
    opened, mentions, skills = set(), set(), set()
    system_bytes = 0
    for step in data.get("steps", []):
        if step.get("source") == "system":
            system_bytes += len(step.get("message", ""))
        for call in step.get("tool_calls", []) or []:
            fn = call.get("function_name", "")
            args = call.get("arguments", {}) or {}
            if fn == "read" and args.get("file_path"):
                opened.add(str(args["file_path"]).replace(str(run_dir / "ws") + "/", ""))
            if fn == "skill":
                skills.add(str(args.get("skill", "")))
            if fn == "exec":
                command = str(args.get("command", ""))
                for match in re.findall(r"(?:^|[\s'\"])((?:\./)?[A-Za-z0-9_./-]+\.(?:go|md|ts|tsx|json|sh|yml|yaml|tsv))", command):
                    candidate = match.strip().lstrip("./")
                    if (run_dir / "ws" / candidate).exists():
                        mentions.add(candidate)
    return {"opened": sorted(opened), "exec_mentions": sorted(mentions), "skill_invocations": sorted(skills), "system_bytes": system_bytes}


def run_audit():
    rows = {}
    for run_dir in sorted(RUNS.glob("*-r?")):
        audit = transcript_audit(run_dir)
        rows[run_dir.name] = audit
        (run_dir / "audit.json").write_text(json.dumps(audit, indent=2) + "\n")
    ART.mkdir(parents=True, exist_ok=True)
    (ART / "transcript-audit.json").write_text(json.dumps(rows, indent=2) + "\n")
    for name, audit in rows.items():
        print(name, "sys", audit["system_bytes"], "skills", audit["skill_invocations"], "skill-files", [x for x in audit["exec_mentions"] + audit["opened"] if "skills" in x][:4])


def sanitize_diff(text):
    lines = []
    for line in text.splitlines():
        if line.startswith("index ") or line.startswith("commit ") or line.startswith("branch "):
            continue
        lines.append(line)
    return "\n".join(lines) + "\n"


def prepare_judge():
    ART.mkdir(parents=True, exist_ok=True)
    random.seed(20261206)
    order = sorted(RUNS.glob("*-r?"))
    random.shuffle(order)
    labels = []
    for i, run_dir in enumerate(order, 1):
        label = f"candidate-{i}"
        src = (run_dir / "diff.patch").read_text() if (run_dir / "diff.patch").exists() else ""
        (ART / f"{label}.diff").write_text(sanitize_diff(src))
        labels.append({"label": label, "run": run_dir.name})
    (ART / "label-map.private.json").write_text(json.dumps(labels, indent=2) + "\n")
    print(json.dumps(labels))


def scorecard():
    labels = json.loads((ART / "label-map.private.json").read_text()) if (ART / "label-map.private.json").exists() else []
    judge_file = ART / "judge-scores.json"
    judge = json.loads(judge_file.read_text()) if judge_file.exists() else {}
    rows = []
    for rd in sorted(RUNS.glob("*-r?")):
        status = json.loads((rd / "worker-status.json").read_text()) if (rd / "worker-status.json").exists() else {}
        probe = json.loads((rd / "probe-result.json").read_text()) if (rd / "probe-result.json").exists() else {}
        audit = json.loads((rd / "audit.json").read_text()) if (rd / "audit.json").exists() else {}
        label = next((x["label"] for x in labels if x["run"] == rd.name), None)
        jr = judge.get(label, {})
        auto = probe.get("automated_points", 0)
        quality = jr.get("points", 0)
        rows.append({"run": rd.name, "condition": status.get("condition"), "automated": auto, "quality": quality, "total": auto + quality, "elapsed_min": round(status.get("elapsed_seconds", 0) / 60, 1), "skills_invoked": audit.get("skill_invocations", []), "system_bytes": audit.get("system_bytes", 0)})
    medians = {}
    for c in CONDITIONS:
        vals = [r["total"] for r in rows if r["condition"] == c]
        if vals:
            medians[c] = statistics.median(vals)
    out = {"rows": rows, "medians": medians}
    (ART / "scorecard.json").write_text(json.dumps(out, indent=2) + "\n")
    print(json.dumps(out, indent=2))


def main():
    if len(sys.argv) != 2 or sys.argv[1] not in {"workers", "probes", "audit", "prepare-judge", "scorecard"}:
        raise SystemExit("usage: eval2_harness.py workers|probes|audit|prepare-judge|scorecard")
    {"workers": run_workers, "probes": run_probes, "audit": run_audit, "prepare-judge": prepare_judge, "scorecard": scorecard}[sys.argv[1]]()


if __name__ == "__main__":
    main()
