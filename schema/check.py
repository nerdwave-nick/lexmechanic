#!/usr/bin/env python3
"""Validate lexmechanic documents: JSON Schema, then the rules the schema
can't express (SPEC.md Section 3): every path exists in `cli`, `set` has the
operands its state needs, and reserved names stay reserved.

Usage: schema/check.py DOCUMENT.json...   (needs python3-jsonschema)
"""
import json
import sys
from pathlib import Path

import jsonschema

SCHEMA = json.loads((Path(__file__).parent / "lexmechanic.schema.json").read_text())
RESERVED = {"get", "set", "watch"}


def find(command, path):
    for name in path:
        command = next((c for c in command.get("commands", []) if c["name"] == name), None)
        if command is None:
            return None
    return command


def check(doc):
    problems = []
    try:
        jsonschema.validate(doc, SCHEMA)
    except jsonschema.ValidationError as err:
        return [f"schema: {err.message} at {'/'.join(map(str, err.absolute_path))}"]
    root = doc["cli"]["command"]
    if root["name"] != doc["helper"]["name"]:
        problems.append(f"cli root {root['name']!r} is not the helper {doc['helper']['name']!r}")
    for command in root.get("commands", []):
        if command["name"].startswith("__"):
            problems.append(f"command {command['name']!r} uses the reserved prefix __")
    for domain in doc["domains"]:
        where = " ".join(domain["path"])
        if find(root, domain["path"]) is None:
            problems.append(f"domain {where!r} is not a command")
            continue
        for action in domain.get("actions", []):
            if action[: len(domain["path"])] != domain["path"]:
                problems.append(f"action {' '.join(action)!r} is outside domain {where!r}")
            if find(root, action) is None:
                problems.append(f"action {' '.join(action)!r} is not a command")
            if action[-1] in RESERVED:
                problems.append(f"action {' '.join(action)!r} uses a reserved name")
        state = domain.get("state")
        if not state:
            continue
        keyed = state.get("keyed", False)
        get = find(root, state["get"])
        if get is None:
            problems.append(f"{where}: get {' '.join(state['get'])!r} is not a command")
        elif keyed != (get.get("operands", {}).get("max", 0) == 1):
            problems.append(f"{where}: get must take {'one operand, the key' if keyed else 'no operands'}")
        if "set" in state:
            s = find(root, state["set"])
            if s is None:
                problems.append(f"{where}: set {' '.join(state['set'])!r} is not a command")
                continue
            operands = s.get("operands", {})
            if keyed and (operands.get("max") != 2 or len(operands.get("positions", [])) != 2):
                problems.append(f"{where}: a keyed set needs two typed positions, key then value")
            if not keyed and operands.get("max") != 1:
                problems.append(f"{where}: set must take exactly one operand, the value")
    return problems


def main():
    failed = False
    for name in sys.argv[1:]:
        problems = check(json.loads(Path(name).read_text()))
        for p in problems:
            print(f"{name}: {p}")
        failed = failed or bool(problems)
        if not problems:
            print(f"{name}: ok")
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
