#!/bin/sh
# Writes the current CRL from step-ca to deploy/dev-ca/crl/crl.pem, then
# restarts the broker so it loads the CRL and drops every session; clients
# that are not revoked reconnect (ADR 0007 "Renewal and revocation").
#
#   crl.sh            get the CRL and restart the broker
#   crl.sh --reload   get the CRL and send SIGHUP instead: new connections
#                     with a revoked certificate are refused, but open
#                     sessions stay (tested in #53)
#   crl.sh --none     only get the CRL
set -eu
. "$(dirname "$0")/common.sh"

mode=${1:-restart}
$COMPOSE exec -T step-ca sh -ec '
	curl -sf --cacert "$STEPPATH/certs/root_ca.crt" https://localhost:9000/1.0/crl -o /tmp/crl.der
	step crl inspect --format pem --ca "$STEPPATH/certs/intermediate_ca.crt" /tmp/crl.der > /dolen/crl/crl.pem.new
	chmod 0644 /dolen/crl/crl.pem.new
	mv /dolen/crl/crl.pem.new /dolen/crl/crl.pem
'
case "$mode" in
restart) $COMPOSE restart mosquitto >/dev/null 2>&1 && echo "CRL written; broker restarted" ;;
--reload) $COMPOSE kill -s HUP mosquitto >/dev/null 2>&1 && echo "CRL written; broker reloaded" ;;
--none) echo "CRL written" ;;
*) echo "usage: crl.sh [--reload|--none]" >&2; exit 2 ;;
esac
