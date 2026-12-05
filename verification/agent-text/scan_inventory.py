#!/usr/bin/env python3
"""Build the pre-prune agent-facing text inventory from HEAD."""
import json
import re
import subprocess
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
OUT = Path(__file__).with_name("inventory.json")


def tracked():
    return subprocess.check_output(["git", "ls-files"], cwd=ROOT, text=True).splitlines()


def include(path):
    if path in {"AGENTS.md", "GLOSSARY.md", "CLAUDE.md"}:
        return True
    if path.startswith(("docs/", ".agents/skills/", ".claude/skills/", "skills/bundles/")) and path.endswith(".md"):
        return True
    if path.startswith("internal/") and path.endswith(".md"):
        return True
    if path.startswith("verification/features/") and path.endswith(".md"):
        return True
    return False


def classify_line(line):
    s = line.strip()
    if not s or s.startswith(("```", "---")) or re.match(r"^[-+*]?\s*\[[ xX]\]", s):
        return "restates_code_or_types"
    lower = s.lower()
    mechanical = (
        "must not", "never ", "always ", "do not ", "don't ", "required", "forbidden",
        "error", "exactly", "only if", "shall", "no fixed", "fixed sleep", "schema",
        "frontmatter", "naming", "ratchet", "ci", "lint", "test fails", "must ",
    )
    codeish = (
        "`", "go test", "npm ", "make ", "./", "internal/", "cmd/", "scripts/", ".go", ".ts",
        "json", "yaml", "http", "sql", "table", "column", "function", "type ", "struct ",
    )
    if any(x in lower for x in mechanical):
        return "mechanically_enforceable"
    if any(x in lower for x in codeish):
        return "restates_code_or_types"
    if len(s) < 12:
        return "restates_code_or_types"
    return "irreducible_judgment_candidate"


def line_kind(line):
    s = line.strip()
    if s.startswith("#"):
        return "heading"
    if s.startswith(('-', '*', '|')):
        return "bullet_or_table"
    if re.match(r'^\d+[.)]\s+', s):
        return "bullet_or_table"
    if not s:
        return "blank"
    return "prose_paragraph"


files = []
for path in tracked():
    if not include(path):
        continue
    try:
        text = subprocess.check_output(["git", "show", f"HEAD:{path}"], cwd=ROOT, text=True, stderr=subprocess.DEVNULL)
    except subprocess.CalledProcessError:
        continue
    counts = Counter()
    kinds = Counter()
    for line in text.splitlines():
        kind = line_kind(line)
        kinds[kind] += 1
        if kind != "blank":
            counts[classify_line(line)] += len(line.encode()) + 1
    frontmatter = {}
    if text.startswith('---\n'):
        end = text.find('\n---\n', 4)
        if end != -1:
            for line in text[4:end].splitlines():
                if ':' in line:
                    key, value = line.split(':', 1)
                    frontmatter[key.strip()] = value.strip()
    files.append({
        "path": path,
        "bytes": len(text.encode()),
        "lines": len(text.splitlines()),
        "frontmatter_name": frontmatter.get("name"),
        "frontmatter_description_present": bool(frontmatter.get("description")),
        "line_kinds": dict(kinds),
        "classification_bytes": dict(counts),
    })

files.sort(key=lambda x: x["path"])
summary = {
    "files": len(files),
    "bytes": sum(f["bytes"] for f in files),
    "classification_bytes": dict(sum((Counter(f["classification_bytes"]) for f in files), Counter())),
    "largest_files": sorted(({"path": f["path"], "bytes": f["bytes"]} for f in files), key=lambda x: x["bytes"], reverse=True)[:20],
}
OUT.write_text(json.dumps({"generated_from": "HEAD", "heuristic": True, "summary": summary, "files": files}, indent=2) + "\n")
print(json.dumps(summary, indent=2))
