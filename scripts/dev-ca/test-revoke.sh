#!/bin/sh
# Revocation test on the running dev stack (#53, ADR 0007): issue a
# throwaway certificate in step-ca, connect, revoke it in step-ca, write the
# CRL, reload the broker, then restart it. It checks:
#   1. before revocation: the certificate connects;
#   2. after reload (SIGHUP): a new connection is refused, and reports
#      whether the open session stays;
#   3. after restart: the subscriber cannot connect again and a new
#      connection is refused; svc-health still connects.
# Exit 0 when every check passes. Run: make ca-revoke-test
set -eu
. "$(dirname "$0")/common.sh"

net=$(network)
hub=019b3000-0000-7000-8000-0000000000ee   # throwaway, never added to a home
work="$DEV_CA/step/tmp-revoke-test"
rm -rf "$work"
mkdir -p "$work"
trap 'docker rm -f dolen-revoke-session >/dev/null 2>&1 || true; rm -rf "$work"' EXIT

echo "1. issue a throwaway certificate for $hub"
$COMPOSE exec -T step-ca step ca certificate --ca-url https://localhost:9000 \
	--root /dev-ca/step/certs/root_ca.crt --provisioner dolen-dev \
	--password-file /dev-ca/step/password \
	"$hub" /dev-ca/step/tmp-revoke-test/t.crt /dev-ca/step/tmp-revoke-test/t.key >/dev/null 2>&1
cp "$DEV_CA/broker/ca-chain.crt" "$work/"
chmod -R a+rX "$work"

connects() { # publish one message; exit 0 when the broker accepts it
	docker run --rm --network "$net" -v "$work:/t:ro" --entrypoint mosquitto_pub \
		eclipse-mosquitto:2.1.4-alpine -h mosquitto -p 8883 \
		--cafile /t/ca-chain.crt --cert /t/t.crt --key /t/t.key \
		-t "dolen/v0/$hub/test" -m x -q 1 >/dev/null 2>&1
}
# The subscriber reconnects by itself, so the broker log tells whether its
# session dropped (since time $1) and whether it connected again.
session_dropped_since() {
	$COMPOSE logs --since "$1" mosquitto 2>/dev/null | grep -q "Client revoke-session .*disconnected"
}
session_connected_since() {
	$COMPOSE logs --since "$1" mosquitto 2>/dev/null | grep -q "as revoke-session "
}

connects || { echo "FAIL: the new certificate cannot connect" >&2; exit 1; }
echo "   ok: it connects"
# An open session: a subscriber that exits when the broker drops it.
docker run -d --name dolen-revoke-session --network "$net" -v "$work:/t:ro" \
	--entrypoint mosquitto_sub eclipse-mosquitto:2.1.4-alpine -h mosquitto -p 8883 \
	--cafile /t/ca-chain.crt --cert /t/t.crt --key /t/t.key -i revoke-session -t "dolen/v0/$hub/x" >/dev/null
sleep 2
session_connected_since 1m || { echo "FAIL: the session did not start" >&2; exit 1; }

echo "2. revoke in step-ca, write the CRL, reload the broker (SIGHUP)"
docker run --rm -u "$DOLEN_UID:$DOLEN_GID" --network "$net" -v "$work:/t:ro" \
	-v "$DEV_CA/step/certs:/roots:ro" --entrypoint step "$STEP_IMAGE" \
	ca revoke --ca-url https://step-ca:9000 --root /roots/root_ca.crt \
	--cert /t/t.crt --key /t/t.key --reason "revocation test" >/dev/null 2>&1
t_reload=$(date -u +%Y-%m-%dT%H:%M:%SZ)
"$(dirname "$0")/crl.sh" --reload >/dev/null
sleep 2
if connects; then
	echo "FAIL: after reload, the revoked certificate still connects" >&2
	exit 1
fi
echo "   ok: after reload, a new connection is refused"
if session_dropped_since "$t_reload"; then
	reload_drops=yes
	echo "   note: after reload, the open session was dropped"
else
	reload_drops=no
	echo "   note: after reload, the open session stays"
fi

echo "3. restart the broker"
t_restart=$(date -u +%Y-%m-%dT%H:%M:%SZ)
$COMPOSE restart mosquitto >/dev/null 2>&1
sleep 3
if session_connected_since "$t_restart"; then
	echo "FAIL: after restart, the revoked subscriber connected again" >&2
	exit 1
fi
if connects; then
	echo "FAIL: after restart, the revoked certificate connects" >&2
	exit 1
fi
echo "   ok: after restart, the session is gone and a new connection is refused"
$COMPOSE exec -T mosquitto sh -c 'mosquitto_sub -h localhost -p 8883 --cafile /dolen/certs-src/ca-chain.crt --cert /dolen/certs-src/svc-health.crt --key /dolen/certs-src/svc-health.key -t "\$SYS/broker/uptime" -C 1 -W 5' >/dev/null
echo "   ok: svc-health still connects"
echo "PASS (reload drops the open session: $reload_drops)"
