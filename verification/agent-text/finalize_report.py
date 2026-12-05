#!/usr/bin/env python3
"""Combine probes, blind judging, and transcript audits into the ablation scorecard."""
import json
import re
import statistics
from collections import defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
EVAL = ROOT / "verification" / "agent-text"
RUNS = EVAL / "runs"
ART = EVAL / "artifacts"


def load(path, default=None):
    try:
        return json.loads(Path(path).read_text())
    except Exception:
        return default


def judge_scores():
    text = (RUNS / "judge" / "stdout.txt").read_text() if (RUNS / "judge" / "stdout.txt").exists() else ""
    start = text.find("{")
    end = text.rfind("}")
    if start < 0 or end <= start:
        return {}
    try:
        return json.loads(text[start:end + 1])
    except json.JSONDecodeError:
        return {}


def main():
    labels = load(ART / "label-map.private.json", [])
    run_for_label = {x["label"]: x["run"] for x in labels}
    judge = judge_scores()
    rows = []
    opened_by_condition = defaultdict(set)
    invocations_by_condition = defaultdict(set)
    system_bytes = defaultdict(list)
    for rd in sorted(RUNS.glob("*-r?")):
        status = load(rd / "worker-status.json", {})
        probe = load(rd / "probe-result.json", {})
        audit = load(rd / "audit.json", {})
        condition = status.get("condition") or rd.name.rsplit("-r", 1)[0]
        label = next((x["label"] for x in labels if x["run"] == rd.name), None)
        jr = judge.get(label, {}) if label else {}
        automated = probe.get("automated_points", 0)
        quality = jr.get("points", 0)
        row = {
            "run": rd.name,
            "condition": condition,
            "replicate": status.get("replicate"),
            "automated_points": automated,
            "blind_quality_points": quality,
            "total_points": automated + quality,
            "worker_exit_code": status.get("exit_code"),
            "elapsed_seconds": status.get("elapsed_seconds"),
            "diff_bytes": status.get("diff_bytes"),
            "probe": probe,
            "judge_reason": jr.get("reason", ""),
            "opened": sorted(set(audit.get("opened", [])) | set(audit.get("exec_mentions", []))),
            "skill_invocations": audit.get("skill_invocations", []),
            "system_bytes": audit.get("system_bytes", 0),
        }
        rows.append(row)
        opened_by_condition[condition].update(row["opened"])
        invocations_by_condition[condition].update(row["skill_invocations"])
        if row["system_bytes"]:
            system_bytes[condition].append(row["system_bytes"])
    totals = defaultdict(list)
    automated = defaultdict(list)
    for row in rows:
        totals[row["condition"]].append(row["total_points"])
        automated[row["condition"]].append(row["automated_points"])
    medians = {c: statistics.median(v) for c, v in sorted(totals.items()) if v}
    automated_medians = {c: statistics.median(v) for c, v in sorted(automated.items()) if v}
    b = medians.get("B_domain")
    c = medians.get("C_minimal")
    a = medians.get("A_full")
    decision = {"b_vs_c": None, "a_vs_b": None, "surviving_maximum": None}
    if b is not None and c is not None:
        keep_b = b >= c + 2
        decision["b_vs_c"] = {"keep_b_domain": keep_b, "difference": b - c}
        smaller = "B_domain" if keep_b else "C_minimal"
    else:
        smaller = None
    if a is not None and b is not None:
        keep_a = a >= b + 2
        decision["a_vs_b"] = {"keep_a_full": keep_a, "difference": a - b}
        decision["surviving_maximum"] = "A_full" if keep_a else smaller
    inventory = load(EVAL / "inventory.json", {"files": []})
    inv_paths = [f["path"] for f in inventory.get("files", [])]
    opened_all = set()
    for s in opened_by_condition.values():
        opened_all.update(s)
    never_opened = []
    for path in inv_paths:
        if not any(opened.endswith("/" + path) or opened == path for opened in opened_all):
            never_opened.append(path)
    report = {
        "task": "pi-settlement",
        "rows": rows,
        "medians_total": medians,
        "medians_automated": automated_medians,
        "prune_decision": decision,
        "mean_system_bytes": {c: round(statistics.mean(v), 1) for c, v in system_bytes.items() if v},
        "opened_by_condition": {c: sorted(v) for c, v in opened_by_condition.items()},
        "skill_invocations_by_condition": {c: sorted(v) for c, v in invocations_by_condition.items()},
        "inventory_files_never_opened_in_any_replicate": never_opened,
        "label_map_private": labels,
    }
    (ART / "scorecard.json").write_text(json.dumps(report, indent=2) + "\n")
    print(json.dumps({k: report[k] for k in ["medians_total", "medians_automated", "prune_decision", "mean_system_bytes"]}, indent=2))
    print("rows")
    for row in rows:
        print(row["run"], row["automated_points"], row["blind_quality_points"], row["total_points"], row["worker_exit_code"])


if __name__ == "__main__":
    main()
