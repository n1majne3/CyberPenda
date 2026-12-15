"""Check all-runtime steering protocol properties without modifying workspace files."""

import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import urllib.request


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TLC_VERSION = "1.7.4"
TLC_SHA256 = "936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88"
TLC_URL = f"https://github.com/tlaplus/tlaplus/releases/download/v{TLC_VERSION}/tla2tools.jar"
STEERING_SOURCE = ROOT / "internal/runtime/provider_adapter_steering.go"
WIRE_SOURCE = ROOT / "internal/runtime/provider_adapter_wire.go"
TEST_PATTERN = "^TestFormalRuntimeSteering"


def checked_jar(path):
    if hashlib.sha256(path.read_bytes()).hexdigest() != TLC_SHA256:
        raise RuntimeError(f"TLC checksum mismatch: {path}; file was not changed")
    return path.resolve()


def tlc_jar(supplied):
    if supplied:
        return checked_jar(supplied)
    cache = Path(tempfile.gettempdir()) / f"cyberpenda-tlc-{TLC_VERSION}-{TLC_SHA256[:12]}"
    jar = cache / "tla2tools.jar"
    if jar.exists():
        return checked_jar(jar)
    with tempfile.TemporaryDirectory(prefix="cyberpenda-tlc-download-") as directory:
        download = Path(directory) / "tla2tools.jar"
        print(f"Download pinned TLC {TLC_VERSION}: {TLC_URL}", flush=True)
        with urllib.request.urlopen(TLC_URL, timeout=60) as response:
            with download.open("xb") as output:
                shutil.copyfileobj(response, output)
        checked_jar(download)
        cache.mkdir(exist_ok=True)
        try:
            with jar.open("xb") as output:
                output.write(download.read_bytes())
        except FileExistsError:
            pass
    return checked_jar(jar)


def run(command, cwd):
    result = subprocess.run(command, cwd=cwd, text=True, encoding="utf-8", errors="replace",
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=600)
    print(result.stdout, end="", flush=True)
    return result


def replace_once(text, old, new):
    if text.count(old) != 1:
        raise RuntimeError("Mutation anchor changed. Review the code mapping before updating the check.")
    return text.replace(old, new, 1)


def run_tlc(jar, scratch, label, overrides=None, module="RuntimeSteering"):
    work = scratch / label
    work.mkdir()
    shutil.copyfile(HERE / f"{module}.tla", work / f"{module}.tla")
    config = (HERE / f"{module}.cfg").read_text(encoding="utf-8")
    for old, new in (overrides or []):
        config = replace_once(config, old, new)
    (work / f"{module}.cfg").write_text(config, encoding="utf-8")
    modules = work / "modules"
    modules.mkdir()
    print(f"\nTLC: {label}", flush=True)
    return run(["java", f"-Djava.io.tmpdir={modules}", "-XX:+UseParallelGC", "-Xmx256m", "-cp", str(jar), "tlc2.TLC",
                "-workers", "1", "-fp", "0", "-seed", "1", "-metadir", str(work / "states"),
                "-config", f"{module}.cfg", f"{module}.tla"], work)


def skip_wait_for_settlement(source):
    anchor = (
        "\t\tif err := s.waitForSettlement(ctx, ProviderSessionModeInterruptThenReplace, "
        "settlementSession, settlementTurn, baseline); err != nil {\n"
        "\t\t\ts.storeFailure(request.RequestID, ProviderSessionModeInterruptThenReplace, fingerprint, err)\n"
        "\t\t\ts.emit(emit, ProviderSessionModeInterruptThenReplace, \"failed\", request.RequestID, settlementTurn)\n"
        "\t\t\treturn ProviderSessionResult{}, err\n"
        "\t\t}\n"
    )
    return replace_once(source, anchor, "\t\t_, _, _ = settlementSession, settlementTurn, baseline\n")


def skip_ctx_check_before_replace(source):
    anchor = (
        "\tif err := ctx.Err(); err != nil {\n"
        "\t\ts.storeFailure(request.RequestID, ProviderSessionModeInterruptThenReplace, fingerprint, err)\n"
        "\t\ts.emit(emit, ProviderSessionModeInterruptThenReplace, \"failed\", request.RequestID, s.currentTurn())\n"
        "\t\treturn ProviderSessionResult{}, err\n"
        "\t}\n"
    )
    return replace_once(source, anchor, "")


def resurrect_dead_turn_on_interrupt(source):
    anchor = (
        "\ts.mu.Lock()\n"
        "\ts.sessionID = newSessionID\n"
        "\tif method == s.methods.send && mode != ProviderSessionModeInTurnSteer {\n"
    )
    broken = (
        "\ts.mu.Lock()\n"
        "\ts.sessionID = newSessionID\n"
        "\tif mode != ProviderSessionModeInTurnSteer {\n"
    )
    return replace_once(source, anchor, broken)


def run_go(scratch, label, test_pattern=TEST_PATTERN, mutation=None):
    work = scratch / label
    work.mkdir()
    virtual_test = ROOT / "internal/daemon/formal_runtime_steering_test.go"
    virtual_replace_test = ROOT / "internal/daemon/formal_runtime_steering_replace_test.go"
    for path in (virtual_test, virtual_replace_test):
        if path.exists():
            raise RuntimeError(f"Overlay target already exists: {path}; file was not changed")
    replacements = {
        str(virtual_test): str(HERE / "runtime_steering_test.go.txt"),
        str(virtual_replace_test): str(HERE / "runtime_steering_replace_test.go.txt"),
    }
    if mutation == "skip-settle":
        mutated = work / "provider_adapter_steering.go"
        mutated.write_text(skip_wait_for_settlement(STEERING_SOURCE.read_text(encoding="utf-8")), encoding="utf-8")
        replacements[str(STEERING_SOURCE)] = str(mutated)
    elif mutation == "skip-ctx-check":
        mutated = work / "provider_adapter_steering.go"
        mutated.write_text(skip_ctx_check_before_replace(STEERING_SOURCE.read_text(encoding="utf-8")), encoding="utf-8")
        replacements[str(STEERING_SOURCE)] = str(mutated)
    elif mutation == "resurrect-turn":
        mutated = work / "provider_adapter_wire.go"
        mutated.write_text(resurrect_dead_turn_on_interrupt(WIRE_SOURCE.read_text(encoding="utf-8")), encoding="utf-8")
        replacements[str(WIRE_SOURCE)] = str(mutated)
    overlay = work / "overlay.json"
    overlay.write_text(json.dumps({"Replace": replacements}), encoding="utf-8")
    print(f"\nGo: {label}", flush=True)
    return run(["go", "test", "-overlay", str(overlay), "./internal/daemon",
                "-run", test_pattern, "-count=1", "-timeout=120s", "-v"], ROOT)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--self-test", action="store_true",
                        help="verify that baseline passes and model/real-code mutations are caught")
    parser.add_argument("--tlc-jar", type=Path, help="use a local pinned jar (the SHA-256 must match)")
    args = parser.parse_args()
    jar = tlc_jar(args.tlc_jar)

    with tempfile.TemporaryDirectory(prefix="cyberpenda-runtime-steering-") as directory:
        scratch = Path(directory)
        queue = run_tlc(jar, scratch, "turn-queue", module="TurnQueue")
        if queue.returncode != 0 or "Model checking completed. No error has been found." not in queue.stdout:
            return 1
        if args.self_test:
            checks = []
            for toggle, invariant in [("AllowBusySend", "NoBusySend"), ("ReplayUnknown", "NoDuplicate"), ("SkipHead", "FIFO")]:
                mutation = run_tlc(jar, scratch, f"queue-mutant-{toggle}",
                                   [(f"{toggle} = FALSE", f"{toggle} = TRUE")], module="TurnQueue")
                checks.append(mutation.returncode != 0 and f"Invariant {invariant} is violated." in mutation.stdout)
            # 1. Baseline model and real code must satisfy all 4 invariants.
            base_model = run_tlc(jar, scratch, "model-baseline")
            checks.append(base_model.returncode == 0 and "Model checking completed. No error has been found." in base_model.stdout)
            base_go = run_go(scratch, "go-baseline")
            checks.append(base_go.returncode == 0)

            # 2. Model mutations must violate their respective invariants.
            m_resurrect = run_tlc(jar, scratch, "model-mutant-resurrect",
                                  [("InterruptResurrectsTurn = FALSE", "InterruptResurrectsTurn = TRUE")])
            checks.append(m_resurrect.returncode != 0 and "Invariant NoDeadTurnResurrection is violated." in m_resurrect.stdout)

            m_no_wait = run_tlc(jar, scratch, "model-mutant-no-wait",
                                [("WaitSettlementBeforeSend = TRUE", "WaitSettlementBeforeSend = FALSE")])
            checks.append(m_no_wait.returncode != 0 and "Invariant ReplaceOnlyAfterSettlement is violated." in m_no_wait.stdout)

            m_adv_fail = run_tlc(jar, scratch, "model-mutant-advance-fail",
                                 [("AbortReplaceOnAdvanceFail = TRUE", "AbortReplaceOnAdvanceFail = FALSE")])
            checks.append(m_adv_fail.returncode != 0 and "Invariant ReplaceOnlyAfterSettlement is violated." in m_adv_fail.stdout)

            # 3. Real-code mutations must fail with their specific property markers.
            g_resurrect = run_go(scratch, "go-mutant-resurrect",
                                 test_pattern="^TestFormalRuntimeSteeringNoDeadTurnResurrection$",
                                 mutation="resurrect-turn")
            checks.append(g_resurrect.returncode != 0 and "NO_DEAD_TURN_RESURRECTION:" in g_resurrect.stdout)

            g_no_wait = run_go(scratch, "go-mutant-no-wait",
                               test_pattern="^TestFormalRuntimeSteeringReplaceWaitsForSettlement$",
                               mutation="skip-settle")
            checks.append(g_no_wait.returncode != 0 and "REPLACE_BEFORE_SETTLE:" in g_no_wait.stdout)

            g_adv_fail = run_go(scratch, "go-mutant-advance-fail",
                                test_pattern="^TestFormalRuntimeSteeringAdvanceFailureAbortsReplace$",
                                mutation="skip-ctx-check")
            checks.append(g_adv_fail.returncode != 0 and "REPLACE_AFTER_ADVANCE_FAIL:" in g_adv_fail.stdout)

            if not all(checks):
                print("FAIL: self-test sensitivity check failed. See output above.")
                return 1
            print("PASS: self-test confirmed baseline passes and all 9 model/real-code mutations fail.")
            return 0

        model_res = run_tlc(jar, scratch, "model-current")
        go_res = run_go(scratch, "go-current")
        model_ok = model_res.returncode == 0 and "Model checking completed. No error has been found." in model_res.stdout
        go_ok = go_res.returncode == 0
        if not (model_ok and go_ok):
            print("FAIL: runtime steering verification found property violation(s). See output above.")
            return 1
    print("PASS: all-runtime steering model and real-code checks passed.")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, RuntimeError, ValueError, subprocess.TimeoutExpired) as error:
        print(f"ERROR: {error}", file=sys.stderr)
        sys.exit(2)
