"""Run executable invariant proofs and counterexample probes without changing workspace files."""

import json
from pathlib import Path
import subprocess
import sys
import tempfile


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]

TARGETS = {
    "internal/projectinterface/invariant_audit_test.go": "projectinterface_test.go.txt",
    "internal/fgs/invariant_audit_test.go": "fgs_test.go.txt",
    "internal/store/invariant_audit_test.go": "store_test.go.txt",
    "internal/daemon/invariant_audit_test.go": "daemon_test.go.txt",
}
PACKAGES = ["./internal/projectinterface", "./internal/fgs", "./internal/store", "./internal/daemon"]


def main():
    replacements = {}
    for target, source in TARGETS.items():
        virtual = ROOT / target
        if virtual.exists():
            print(f"ERROR: overlay target already exists: {virtual}", file=sys.stderr)
            return 2
        replacements[str(virtual)] = str(HERE / source)
    with tempfile.TemporaryDirectory(prefix="cyberpenda-invariant-audit-") as directory:
        overlay = Path(directory) / "overlay.json"
        overlay.write_text(json.dumps({"Replace": replacements}), encoding="utf-8")
        command = ["go", "test", "-overlay", str(overlay)] + PACKAGES + ["-run", "^TestInvariantAudit", "-count=1", "-timeout=180s", "-v"]
        result = subprocess.run(command, cwd=ROOT, text=True, encoding="utf-8", errors="replace", stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=240)
        print(result.stdout, end="")
        if result.returncode != 0:
            print("FAIL: an invariant proof failed, a counterexample disappeared, or a probe could not compile.")
            return 1
    print("PASS: exhaustive finite proofs passed and recorded counterexamples still reproduce.")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, subprocess.TimeoutExpired) as error:
        print(f"ERROR: {error}", file=sys.stderr)
        sys.exit(2)
