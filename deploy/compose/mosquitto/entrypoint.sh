#!/bin/sh
# Copies the broker's TLS files from the read-only mount into a folder that
# only the mosquitto user can read, then starts the broker (ADR 0007).
# Mosquitto reads its key as the mosquitto user, also on a reload (SIGHUP).
# The CRL stays on its shared volume, so a new CRL needs no copy.
set -eu

src=/dolen/certs-src
dst=/dolen/certs
mkdir -p "$dst"
for f in ca-chain.crt broker.crt broker.key; do
	[ -r "$src/$f" ] || { echo "entrypoint: missing $src/$f; run scripts/dev-ca/init.sh" >&2; exit 1; }
	cp "$src/$f" "$dst/$f"
done
chown -R mosquitto:mosquitto "$dst" /mosquitto/data
chmod 0500 "$dst"
chmod 0400 "$dst"/*

[ -r /dolen/crl/crl.pem ] || { echo "entrypoint: missing /dolen/crl/crl.pem" >&2; exit 1; }

exec mosquitto -c /mosquitto/config/mosquitto.conf
