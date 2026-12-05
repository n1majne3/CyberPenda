#!/usr/bin/env python3
"""Compare-and-swap leader election for the ctf-orchestrator Decide role.

The lock file holds one line: epoch<TAB>owner_nonce. Every command prints
one JSON object and exits zero; the result field is the machine decision.
The caller still owns the judgment: a fresh foreign lock means degrade to
Execute, a stale or missing lock means take over, and a stolen lock during
heartbeat means stop being Decide.

Usage:
  leader_lock.py check --lock PATH [--fresh-for 300]
  leader_lock.py acquire --lock PATH [--fresh-for 300]
  leader_lock.py heartbeat --lock PATH --nonce NONCE
"""
import argparse
import json
import os
import secrets
import sys
import time


def read_lock(path):
    try:
        with open(path, "r", encoding="utf-8") as handle:
            line = handle.read().strip()
    except FileNotFoundError:
        return None
    except OSError:
        return None
    parts = line.split("\t")
    if len(parts) != 2:
        return {"malformed": line}
    try:
        return {"epoch": int(parts[0]), "nonce": parts[1]}
    except ValueError:
        return {"malformed": line}


def write_lock(path, nonce):
    directory = os.path.dirname(os.path.abspath(path))
    os.makedirs(directory, exist_ok=True)
    temporary = os.path.join(directory, ".leader.lock.tmp.%d" % os.getpid())
    epoch = int(time.time())
    with open(temporary, "w", encoding="utf-8") as handle:
        handle.write("%d\t%s\n" % (epoch, nonce))
    os.replace(temporary, path)
    return epoch


def emit(**fields):
    print(json.dumps(fields, ensure_ascii=False, sort_keys=True))


def state(lock, fresh_for):
    current = read_lock(lock)
    if current is None:
        return "missing", None
    if "malformed" in current:
        return "malformed", current
    age = int(time.time()) - current["epoch"]
    if age > fresh_for:
        return "stale", current
    return "fresh", current


def cmd_check(args):
    result, current = state(args.lock, args.fresh_for)
    out = {"result": result}
    if current and "epoch" in current:
        out["epoch"] = current["epoch"]
        out["age_seconds"] = int(time.time()) - current["epoch"]
    emit(**out)


def cmd_acquire(args):
    nonce = args.nonce or secrets.token_hex(8)
    epoch = write_lock(args.lock, nonce)
    readback = read_lock(args.lock)
    if readback and readback.get("nonce") == nonce:
        emit(result="acquired", nonce=nonce, epoch=epoch)
    else:
        emit(result="lost", nonce=nonce, epoch=epoch)


def cmd_heartbeat(args):
    current = read_lock(args.lock)
    if current is None or "malformed" in current:
        emit(result="missing")
        return
    if current.get("nonce") != args.nonce:
        emit(result="stolen")
        return
    epoch = write_lock(args.lock, args.nonce)
    readback = read_lock(args.lock)
    if readback and readback.get("nonce") == args.nonce:
        emit(result="heartbeat-ok", epoch=epoch)
    else:
        emit(result="stolen")


def main():
    parser = argparse.ArgumentParser(description="CAS leader election helper")
    sub = parser.add_subparsers(dest="command", required=True)
    for name, handler in [("check", cmd_check), ("acquire", cmd_acquire), ("heartbeat", cmd_heartbeat)]:
        child = sub.add_parser(name)
        child.add_argument("--lock", required=True)
        child.add_argument("--fresh-for", type=int, default=300)
        child.add_argument("--nonce")
        child.set_defaults(handler=handler)
    args = parser.parse_args()
    args.handler(args)


if __name__ == "__main__":
    main()
