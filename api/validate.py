#!/usr/bin/env python3
# /// script
# requires-python = ">=3.10"
# dependencies = ["jsonschema==4.23.0"]
# ///
"""Validate the v0 contract: schemas are well formed, every valid-*.json
example passes its schema and every invalid-*.json example fails it.

Run: python3 api/validate.py   (or: uv run api/validate.py)
Offline: $ref resolves from local files only, nothing is fetched.
"""

from __future__ import annotations

import json
import sys
from pathlib import Path

from jsonschema import Draft202012Validator, FormatChecker
from referencing import Registry, Resource
from referencing.exceptions import NoSuchResource

V0 = Path(__file__).resolve().parent / "v0"
SCHEMAS = V0 / "schemas"
EXAMPLES = V0 / "examples"


def no_remote(uri: str) -> Resource:
    raise NoSuchResource(ref=uri)


def load_json(path: Path) -> object:
    with path.open(encoding="utf-8") as f:
        return json.load(f)


def main() -> int:
    registry: Registry = Registry(retrieve=no_remote)
    by_name: dict[str, dict] = {}
    failures = 0

    for path in sorted(SCHEMAS.glob("*.schema.json")):
        schema = load_json(path)
        Draft202012Validator.check_schema(schema)
        registry = registry.with_resource(schema["$id"], Resource.from_contents(schema))
        by_name[path.name.removesuffix(".schema.json")] = schema

    checked = 0
    for folder in sorted(p for p in EXAMPLES.iterdir() if p.is_dir()):
        schema = by_name.get(folder.name)
        if schema is None:
            print(f"FAIL {folder.name}/: no schema named {folder.name}.schema.json")
            failures += 1
            continue
        validator = Draft202012Validator(schema, registry=registry, format_checker=FormatChecker())
        for path in sorted(folder.glob("*.json")):
            rel = path.relative_to(EXAMPLES)
            errors = sorted(validator.iter_errors(load_json(path)), key=lambda e: list(e.path))
            if path.name.startswith("valid-"):
                ok = not errors
                detail = "; ".join(e.message for e in errors)
            elif path.name.startswith("invalid-"):
                ok = bool(errors)
                detail = "expected errors, got none" if not errors else errors[0].message
            else:
                ok, detail = False, "name must start with valid- or invalid-"
            print(f"{'ok  ' if ok else 'FAIL'} {rel}" + ("" if ok and path.name.startswith("valid-") else f"  ({detail})"))
            failures += not ok
            checked += 1

    print(f"\n{checked} examples, {len(by_name)} schemas, {failures} failures")
    return 1 if failures or checked == 0 else 0


if __name__ == "__main__":
    sys.exit(main())
