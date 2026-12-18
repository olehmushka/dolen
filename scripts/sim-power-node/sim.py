#!/usr/bin/env python3
# /// script
# requires-python = ">=3.10"
# dependencies = ["paho-mqtt==2.1.0"]
# ///
"""Simulated Dolen power node (dev tool only, stands in for the ESP32 in M1).

Publishes v0 power_reading messages every few seconds and power_outage
started/ended events on command. Contract: api/README.md, api/v0/schemas/.

  uv run scripts/sim-power-node/sim.py run              # readings; type o / r + Enter
  uv run scripts/sim-power-node/sim.py outage -d 20     # one outage and restore, then exit
  uv run scripts/sim-power-node/sim.py outage --print   # JSON lines to stdout, no broker

The broker accepts only mTLS clients (ADR 0007). The simulator connects with
its own dev CA certificate, whose common name is its hub id; the broker ACL
lets it publish only below dolen/v0/<hub id>/. `make up` creates the files in
deploy/dev-ca/sim/; the Make targets pass them in MQTT_CA_FILE,
MQTT_CERT_FILE and MQTT_KEY_FILE.
"""

from __future__ import annotations

import argparse
import json
import os
import queue
import random
import re
import secrets
import signal
import ssl
import sys
import threading
import time
from datetime import datetime, timezone
from typing import Callable, TextIO

SCHEMA_VERSION = "v0"
ID_PATTERN = re.compile(r"^[a-z0-9][a-z0-9-]{0,62}$")
# Public dev hub id, a UUIDv7: the common name of the dev CA's simulator
# certificate (scripts/dev-ca/common.sh, DEV_HUB_ID).
DEFAULT_HUB = "019b3000-0000-7000-8000-00000000d001"
DEFAULT_NODE = "node-sim-01"

# --- message building (pure, no I/O) ---------------------------------------

_uuid_lock = threading.Lock()
_last_ms = -1
_seq = 0


def new_msg_id() -> str:
    """Lowercase UUIDv7 (RFC 9562). rand_a is a per-millisecond counter, so
    ids from this process sort in creation order."""
    global _last_ms, _seq
    with _uuid_lock:
        ms = time.time_ns() // 1_000_000
        if ms <= _last_ms:
            ms = _last_ms
            _seq += 1
            if _seq > 0xFFF:
                ms += 1
                _seq = 0
        else:
            _seq = secrets.randbelow(0x800)
        _last_ms = ms
        seq = _seq
    value = (ms & 0xFFFF_FFFF_FFFF) << 80
    value |= 0x7 << 76
    value |= seq << 64
    value |= 0b10 << 62
    value |= secrets.randbits(62)
    h = f"{value:032x}"
    return f"{h[:8]}-{h[8:12]}-{h[12:16]}-{h[16:20]}-{h[20:]}"


def utc_ts() -> str:
    """RFC 3339 in UTC with millisecond precision, ending in Z."""
    return datetime.now(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def device_id(value: str) -> str:
    if not ID_PATTERN.fullmatch(value):
        raise ValueError(f"not a device id (want {ID_PATTERN.pattern}): {value!r}")
    return value


def topic(hub: str, node: str, kind: str) -> str:
    """kind is "reading" or "outage"."""
    if kind not in ("reading", "outage"):
        raise ValueError(f"unknown power topic kind: {kind!r}")
    return f"dolen/{SCHEMA_VERSION}/{device_id(hub)}/power/{device_id(node)}/{kind}"


def _envelope(kind: str, hub: str, node: str, ts: str | None = None) -> dict:
    return {
        "schema_version": SCHEMA_VERSION,
        "kind": kind,
        "hub_id": device_id(hub),
        "ts": ts or utc_ts(),
        "msg_id": new_msg_id(),
        "node_id": device_id(node),
    }


def reading(hub: str, node: str, mains: bool, rng: random.Random | None = None) -> dict:
    msg = _envelope("power_reading", hub, node)
    msg["mains_present"] = mains
    if not mains:
        msg["power_w"] = 0
        return msg
    rng = rng or random.Random()
    voltage = round(rng.uniform(226.0, 234.0), 1)
    power = round(max(0.0, rng.gauss(400.0, 60.0)), 1)
    msg["power_w"] = power
    msg["voltage_v"] = voltage
    msg["current_a"] = round(power / voltage, 2)
    return msg


def outage_started(hub: str, node: str, started_at: str) -> dict:
    msg = _envelope("power_outage", hub, node, ts=started_at)
    msg["state"] = "started"
    msg["started_at"] = started_at
    return msg


def outage_ended(hub: str, node: str, started_at: str, ended_at: str | None = None) -> dict:
    ended_at = ended_at or utc_ts()
    msg = _envelope("power_outage", hub, node, ts=ended_at)
    msg["state"] = "ended"
    msg["started_at"] = started_at
    msg["ended_at"] = ended_at
    return msg


def topic_for(msg: dict) -> str:
    kind = "reading" if msg["kind"] == "power_reading" else "outage"
    return topic(msg["hub_id"], msg["node_id"], kind)


# --- publishing -------------------------------------------------------------

Publish = Callable[[dict], None]


def print_publisher(out: TextIO) -> Publish:
    def publish(msg: dict) -> None:
        out.write(json.dumps({"topic": topic_for(msg), "payload": msg}, separators=(",", ":")) + "\n")
        out.flush()

    return publish


def tls_context(cafile: str, certfile: str, keyfile: str) -> ssl.SSLContext:
    """Client context for mTLS: trusts only cafile, presents certfile."""
    ctx = ssl.create_default_context(ssl.Purpose.SERVER_AUTH, cafile=cafile)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_2
    ctx.load_cert_chain(certfile, keyfile)
    return ctx


class MqttPublisher:
    """MQTT 5 over mTLS, QoS 1, retain off; waits for PUBACK on every message."""

    def __init__(self, host: str, port: int, node: str, tls: ssl.SSLContext, timeout: float = 10.0) -> None:
        import paho.mqtt.client as mqtt  # only needed when talking to a broker

        self._timeout = timeout
        self._connected = threading.Event()
        self._reason = None
        self._client = mqtt.Client(
            callback_api_version=mqtt.CallbackAPIVersion.VERSION2,
            client_id=f"dolen-sim-{node}-{secrets.token_hex(3)}",
            protocol=mqtt.MQTTv5,
        )
        self._client.tls_set_context(tls)

        def on_connect(_client, _userdata, _flags, reason_code, _props):
            self._reason = reason_code
            self._connected.set()

        self._client.on_connect = on_connect
        try:
            self._client.connect(host, port, keepalive=30)
        except ssl.SSLError as e:
            raise RuntimeError(f"TLS handshake with {host}:{port} failed: {e}") from e
        except OSError as e:
            raise RuntimeError(f"cannot reach MQTT broker at {host}:{port}: {e}") from e
        self._client.loop_start()
        if not self._connected.wait(timeout):
            self.close()
            raise RuntimeError(f"no CONNACK from {host}:{port} within {timeout}s")
        if self._reason is not None and self._reason.is_failure:
            self.close()
            raise RuntimeError(f"broker refused connection: {self._reason}")

    def __call__(self, msg: dict) -> None:
        info = self._client.publish(topic_for(msg), json.dumps(msg, separators=(",", ":")), qos=1, retain=False)
        info.wait_for_publish(self._timeout)
        if not info.is_published():
            raise RuntimeError(f"publish not acknowledged within {self._timeout}s")
        log(f"sent {msg['kind']} {describe(msg)}")

    def close(self) -> None:
        self._client.disconnect()
        self._client.loop_stop()


def log(line: str) -> None:
    print(f"{utc_ts()} {line}", file=sys.stderr, flush=True)


def describe(msg: dict) -> str:
    if msg["kind"] == "power_outage":
        return msg["state"]
    return f"mains={'on' if msg['mains_present'] else 'off'} power_w={msg['power_w']}"


# --- scenarios --------------------------------------------------------------


def run_outage(publish: Publish, hub: str, node: str, duration: float, interval: float,
               sleep: Callable[[float], None] = time.sleep) -> None:
    """started -> mains-off readings for duration -> ended -> mains-on reading."""
    started_at = utc_ts()
    publish(outage_started(hub, node, started_at))
    try:
        publish(reading(hub, node, mains=False))
        deadline = time.monotonic() + duration
        while (remaining := deadline - time.monotonic()) > 0:
            sleep(min(interval, remaining))
            if deadline - time.monotonic() > 0:
                publish(reading(hub, node, mains=False))
    finally:
        # Also on Ctrl-C, so the backend never keeps an outage this run opened.
        publish(outage_ended(hub, node, started_at))
    publish(reading(hub, node, mains=True))


def run_loop(publish: Publish, hub: str, node: str, interval: float, commands: TextIO) -> None:
    """Readings every interval; 'o' starts an outage, 'r' restores, 'q' quits."""
    cmds: queue.Queue[str] = queue.Queue()

    def read_commands() -> None:
        for line in commands:
            cmds.put(line.strip().lower())
        cmds.put("eof")  # once; later gets time out, so readings continue

    threading.Thread(target=read_commands, daemon=True).start()
    log("running: type o + Enter for an outage, r + Enter to restore, q or Ctrl-C to quit")
    started_at: str | None = None
    try:
        publish(reading(hub, node, mains=True))
        while True:
            try:
                cmd = cmds.get(timeout=interval)
            except queue.Empty:
                cmd = None
            if cmd is None:
                publish(reading(hub, node, mains=started_at is None))
            elif cmd == "eof":
                pass  # stdin closed: keep publishing readings until Ctrl-C
            elif cmd == "o":
                if started_at is None:
                    started_at = utc_ts()
                    publish(outage_started(hub, node, started_at))
                    publish(reading(hub, node, mains=False))
                else:
                    log("outage already open")
            elif cmd == "r":
                if started_at is not None:
                    publish(outage_ended(hub, node, started_at))
                    started_at = None
                    publish(reading(hub, node, mains=True))
                else:
                    log("no outage open")
            elif cmd == "q":
                break
            elif cmd:
                log(f"unknown command {cmd!r}: use o, r or q")
    except KeyboardInterrupt:
        pass
    finally:
        if started_at is not None:
            log("closing the open outage before exit")
            publish(outage_ended(hub, node, started_at))


# --- CLI --------------------------------------------------------------------


def _id_arg(value: str) -> str:
    try:
        return device_id(value)
    except ValueError as e:
        raise argparse.ArgumentTypeError(str(e)) from e


def _seconds(minimum: float, strict: bool) -> Callable[[str], float]:
    def parse(value: str) -> float:
        try:
            v = float(value)
        except ValueError as e:
            raise argparse.ArgumentTypeError(f"not a number: {value!r}") from e
        if v < minimum or (strict and v == minimum):
            raise argparse.ArgumentTypeError(f"must be {'>' if strict else '>='} {minimum:g}: {value}")
        return v

    return parse


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--host", default="127.0.0.1", help="MQTT broker host (default 127.0.0.1)")
    common.add_argument("--port", type=int, default=int(os.environ.get("MQTT_TLS_PORT", "8883")),
                        help="MQTT broker port (default $MQTT_TLS_PORT or 8883)")
    common.add_argument("--cafile", default=os.environ.get("MQTT_CA_FILE"),
                        help="root CA certificate the broker must chain to (default $MQTT_CA_FILE)")
    common.add_argument("--cert", default=os.environ.get("MQTT_CERT_FILE"),
                        help="client certificate; its common name must be the hub id (default $MQTT_CERT_FILE)")
    common.add_argument("--key", default=os.environ.get("MQTT_KEY_FILE"),
                        help="client private key (default $MQTT_KEY_FILE)")
    common.add_argument("--hub", type=_id_arg, default=DEFAULT_HUB, help=f"hub id (default {DEFAULT_HUB})")
    common.add_argument("--node", type=_id_arg, default=DEFAULT_NODE, help=f"node id (default {DEFAULT_NODE})")
    common.add_argument("--interval", "-i", type=_seconds(0, strict=True), default=5.0,
                        help="seconds between readings (default 5)")
    common.add_argument("--print", action="store_true", dest="print_only",
                        help="write {topic, payload} JSON lines to stdout instead of publishing")

    p = argparse.ArgumentParser(description="Simulated Dolen power node (dev only).")
    sub = p.add_subparsers(dest="command", required=True)
    sub.add_parser("run", parents=[common], help="publish readings; o/r/q on stdin")
    o = sub.add_parser("outage", parents=[common], help="one outage and restore, then exit")
    o.add_argument("--duration", "-d", type=_seconds(0, strict=False), default=20.0,
                   help="seconds the outage lasts (default 20)")
    return p.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    # Turn SIGTERM into the same clean exit as Ctrl-C.
    signal.signal(signal.SIGTERM, lambda *_: (_ for _ in ()).throw(KeyboardInterrupt()))

    mqtt_pub: MqttPublisher | None = None
    if args.print_only:
        publish: Publish = print_publisher(sys.stdout)
    else:
        missing = [f for f in ("cafile", "cert", "key") if not getattr(args, f)]
        if missing:
            print(f"error: mTLS needs --{', --'.join(missing)} (or MQTT_CA_FILE, MQTT_CERT_FILE, MQTT_KEY_FILE)",
                  file=sys.stderr)
            return 2
        try:
            tls = tls_context(args.cafile, args.cert, args.key)
        except (OSError, ssl.SSLError) as e:
            print(f"error: cannot load TLS files: {e}", file=sys.stderr)
            return 1
        try:
            mqtt_pub = MqttPublisher(args.host, args.port, args.node, tls)
        except RuntimeError as e:
            print(f"error: {e}", file=sys.stderr)
            return 1
        publish = mqtt_pub
    try:
        if args.command == "outage":
            run_outage(publish, args.hub, args.node, args.duration, args.interval)
        else:
            run_loop(publish, args.hub, args.node, args.interval, sys.stdin)
    except RuntimeError as e:
        print(f"error: {e}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        return 130
    finally:
        if mqtt_pub is not None:
            mqtt_pub.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())
