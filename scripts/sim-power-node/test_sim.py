#!/usr/bin/env python3
# /// script
# requires-python = ">=3.10"
# dependencies = ["jsonschema==4.23.0", "paho-mqtt==2.1.0"]
# ///
"""Tests for the simulated power node: every message it builds validates
against the v0 schemas in api/v0/schemas/. No broker needed.

Run: uv run scripts/sim-power-node/test_sim.py
"""

from __future__ import annotations

import io
import json
import re
import sys
import unittest
import unittest.mock
from contextlib import redirect_stdout
from datetime import datetime
from pathlib import Path

from jsonschema import Draft202012Validator, FormatChecker
from referencing import Registry, Resource
from referencing.exceptions import NoSuchResource

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import sim  # noqa: E402

SCHEMAS = HERE.parents[1] / "api" / "v0" / "schemas"
UUID7 = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
TOPIC = re.compile(r"^dolen/v0/([a-z0-9][a-z0-9-]{0,62})/power/([a-z0-9][a-z0-9-]{0,62})/(reading|outage)$")


def _no_remote(uri: str) -> Resource:
    raise NoSuchResource(ref=uri)


def _validators() -> dict[str, Draft202012Validator]:
    registry: Registry = Registry(retrieve=_no_remote)
    schemas = {}
    for path in SCHEMAS.glob("*.schema.json"):
        schema = json.loads(path.read_text(encoding="utf-8"))
        registry = registry.with_resource(schema["$id"], Resource.from_contents(schema))
        schemas[path.name.removesuffix(".schema.json")] = schema
    return {
        kind: Draft202012Validator(schemas[name], registry=registry, format_checker=FormatChecker())
        for kind, name in (("power_reading", "power-reading"), ("power_outage", "power-outage"))
    }


VALIDATORS = _validators()


def parse_ts(s: str) -> datetime:
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


class ContractTest(unittest.TestCase):
    hub, node = sim.DEFAULT_HUB, "node-sim-01"

    def assertValid(self, msg: dict) -> None:
        errors = [e.message for e in VALIDATORS[msg["kind"]].iter_errors(msg)]
        self.assertEqual(errors, [], msg)

    def test_reading_mains_on_validates(self):
        for _ in range(200):  # jittered values must stay in range
            msg = sim.reading(self.hub, self.node, mains=True)
            self.assertValid(msg)
            self.assertTrue(msg["mains_present"])
            self.assertGreaterEqual(msg["power_w"], 0)

    def test_reading_mains_off_validates(self):
        msg = sim.reading(self.hub, self.node, mains=False)
        self.assertValid(msg)
        self.assertEqual((msg["mains_present"], msg["power_w"]), (False, 0))
        self.assertNotIn("current_a", msg)

    def test_outage_messages_validate(self):
        started_at = sim.utc_ts()
        start = sim.outage_started(self.hub, self.node, started_at)
        end = sim.outage_ended(self.hub, self.node, started_at)
        self.assertValid(start)
        self.assertValid(end)
        self.assertEqual(start["started_at"], end["started_at"])
        self.assertGreaterEqual(parse_ts(end["ended_at"]), parse_ts(end["started_at"]))

    def test_msg_ids_are_uuid7_unique_and_ordered(self):
        ids = [sim.new_msg_id() for _ in range(5000)]
        for i in ids:
            self.assertRegex(i, UUID7)
        self.assertEqual(len(set(ids)), len(ids))
        self.assertEqual(ids, sorted(ids))

    def test_ts_is_utc_z(self):
        self.assertRegex(sim.utc_ts(), r"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$")

    def test_topic_matches_payload(self):
        for msg in (sim.reading(self.hub, self.node, True),
                    sim.outage_started(self.hub, self.node, sim.utc_ts())):
            m = TOPIC.fullmatch(sim.topic_for(msg))
            self.assertIsNotNone(m)
            self.assertEqual((m[1], m[2]), (msg["hub_id"], msg["node_id"]))
            self.assertEqual(m[3], "reading" if msg["kind"] == "power_reading" else "outage")

    def test_bad_ids_rejected(self):
        for bad in ("", "Hub", "-hub", "hub/1", "hub+", "a" * 64):
            with self.assertRaises(ValueError):
                sim.device_id(bad)
            with self.assertRaises(SystemExit), redirect_stdout(io.StringIO()), \
                    unittest.mock.patch("sys.stderr", io.StringIO()):
                sim.parse_args(["outage", "--hub", bad])


class CommandTest(unittest.TestCase):
    def run_print(self, argv: list[str]) -> list[dict]:
        out = io.StringIO()
        with redirect_stdout(out):
            self.assertEqual(sim.main(argv), 0)
        return [json.loads(line) for line in out.getvalue().splitlines()]

    def test_one_command_outage_and_restore(self):
        lines = self.run_print(["outage", "--print", "--duration", "0"])
        payloads = [line["payload"] for line in lines]
        kinds = [(p["kind"], p.get("state", p.get("mains_present"))) for p in payloads]
        self.assertEqual(kinds, [("power_outage", "started"), ("power_reading", False),
                                 ("power_outage", "ended"), ("power_reading", True)])
        for line in lines:
            errors = [e.message for e in VALIDATORS[line["payload"]["kind"]].iter_errors(line["payload"])]
            self.assertEqual(errors, [])
            self.assertEqual(line["topic"], sim.topic_for(line["payload"]))
        start, end = payloads[0], payloads[2]
        self.assertEqual(start["started_at"], end["started_at"])
        self.assertGreaterEqual(parse_ts(end["ts"]), parse_ts(start["ts"]))
        self.assertEqual(len({p["msg_id"] for p in payloads}), len(payloads))

    def test_outage_readings_during_duration(self):
        slept = []
        published = []
        clock = iter(x * 1.0 for x in range(100))
        with unittest.mock.patch("sim.time.monotonic", lambda: next(clock)):
            sim.run_outage(published.append, sim.DEFAULT_HUB, "n1", duration=4, interval=1, sleep=slept.append)
        off = [p for p in published if p["kind"] == "power_reading" and not p["mains_present"]]
        self.assertGreaterEqual(len(off), 2)
        self.assertEqual(published[-2]["state"], "ended")

    def test_outage_ctrl_c_still_restores(self):
        published = []

        def interrupt(_):
            raise KeyboardInterrupt

        with self.assertRaises(KeyboardInterrupt):
            sim.run_outage(published.append, sim.DEFAULT_HUB, "n1", duration=10, interval=1, sleep=interrupt)
        self.assertEqual(published[-1]["state"], "ended")

    def test_run_loop_commands(self):
        published = []
        sim.run_loop(published.append, sim.DEFAULT_HUB, "n1", interval=5, commands=io.StringIO("o\nr\no\nq\n"))
        states = [p["state"] for p in published if p["kind"] == "power_outage"]
        # o, r, o, then q closes the open outage on exit.
        self.assertEqual(states, ["started", "ended", "started", "ended"])
        for p in published:
            self.assertEqual(list(VALIDATORS[p["kind"]].iter_errors(p)), [])

    def test_interval_must_be_positive(self):
        with self.assertRaises(SystemExit), unittest.mock.patch("sys.stderr", io.StringIO()):
            sim.parse_args(["run", "--interval", "0"])


    def test_default_hub_is_uuid7(self):
        # The dev CA's simulator certificate has this id as its common name.
        self.assertRegex(sim.DEFAULT_HUB, r"^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

    def test_broker_mode_needs_tls_files(self):
        err = io.StringIO()
        with unittest.mock.patch.dict("os.environ", {}, clear=True), unittest.mock.patch("sys.stderr", err):
            self.assertEqual(sim.main(["outage", "--cafile", "ca.crt", "-d", "0"]), 2)
        self.assertIn("--cert, --key", err.getvalue())

    def test_tls_defaults_from_env(self):
        env = {"MQTT_CA_FILE": "ca", "MQTT_CERT_FILE": "c", "MQTT_KEY_FILE": "k", "MQTT_TLS_PORT": "18883"}
        with unittest.mock.patch.dict("os.environ", env, clear=True):
            a = sim.parse_args(["run"])
        self.assertEqual((a.cafile, a.cert, a.key, a.port), ("ca", "c", "k", 18883))


if __name__ == "__main__":
    unittest.main(verbosity=2)
