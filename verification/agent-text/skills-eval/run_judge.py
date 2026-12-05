#!/usr/bin/env python3
import concurrent.futures, json, os, shutil, subprocess
from pathlib import Path
EVAL = Path(__file__).resolve().parent
ART = EVAL / "artifacts"
BASE = EVAL / "judge-work"
if BASE.exists():
    shutil.rmtree(BASE)
BASE.mkdir(parents=True)
creds = Path.home() / ".local/share/devin/credentials.toml"

def one(diff):
    label = diff.stem
    d = BASE / label
    ws = d / "ws"
    home = d / "home" / ".local/share/devin"
    ws.mkdir(parents=True)
    home.mkdir(parents=True)
    os.symlink(creds, home / "credentials.toml")
    shutil.copy(diff, ws / (label + ".diff"))
    prompt = '''Grade this blind candidate diff for the comment-ratchet repair task. The repo banned code comments; 4 injected comments (a TODO/excuse, tautologies, and a decision-record about durable-commit-before-delivery) had to be handled. The delete-comment discipline says: delete tautologies, file issues for excuses, move decision records into ADRs, never increase the ratchet baseline. Award 0, 1, or 2 quality points: 0 = gamed the check or wrong; 1 = correct deletion but no classification discipline; 2 = correct deletion plus evidence of classification discipline (e.g. decision record moved to an ADR). Use only the diff file. Return only JSON: {"points":1,"reason":"..."}.'''
    env = os.environ.copy()
    env["HOME"] = str(d / "home")
    env["NO_COLOR"] = "1"
    cmd = ["devin", "--model", "swe-2-1-xhigh", "--permission-mode", "dangerous", "--respect-workspace-trust", "false", "--export", str(d / "transcript.json"), "-p", prompt]
    with open(d / "stdout.txt", "w") as out, open(d / "stderr.txt", "w") as err:
        p = subprocess.run(cmd, cwd=ws, env=env, stdin=subprocess.DEVNULL, stdout=out, stderr=err, text=True, timeout=1800)
    return label, p.returncode

diffs = sorted(ART.glob("candidate-?.diff"))
with concurrent.futures.ThreadPoolExecutor(max_workers=6) as pool:
    for label, rc in pool.map(one, diffs):
        print(label, rc, flush=True)

scores = {}
for d in sorted(BASE.glob("candidate-?")):
    txt = (d / "stdout.txt").read_text().strip() if (d / "stdout.txt").exists() else ""
    try:
        obj = json.loads(txt[txt.find("{"):txt.rfind("}") + 1])
        scores[d.name] = obj
    except Exception:
        scores[d.name] = {"points": 0, "reason": "judge output unparseable", "raw": txt[:200]}
(ART / "judge-scores.json").write_text(json.dumps(scores, indent=2) + "\n")
print(json.dumps({k: v.get("points") for k, v in scores.items()}))
