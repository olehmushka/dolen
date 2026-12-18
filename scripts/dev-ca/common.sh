# Shared settings for the dev CA scripts. Sourced, not run.
# shellcheck shell=sh

STEP_IMAGE=smallstep/step-ca:0.31.0   # same tag as deploy/compose/compose.yaml
REPO_ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DEV_CA="$REPO_ROOT/deploy/dev-ca"
COMPOSE="docker compose -f $REPO_ROOT/deploy/compose/compose.yaml --env-file $REPO_ROOT/.env"

# Public, dev-only hub id of the simulator certificate (a UUIDv7, ADR 0007).
DEV_HUB_ID=019b3000-0000-7000-8000-00000000d001

# The URL in every certificate's CRL distribution point and in the CRL's
# issuing distribution point. OpenSSL refuses a CRL whose scope differs.
CRL_URL=https://step-ca:9000/1.0/crl

export DOLEN_UID="${DOLEN_UID:-$(id -u)}"
export DOLEN_GID="${DOLEN_GID:-$(id -g)}"

# network prints the compose network that step-ca and the broker are on.
network() {
	id=$($COMPOSE ps -q step-ca)
	[ -n "$id" ] || { echo "step-ca is not running: make up" >&2; exit 1; }
	docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}' "$id" | head -n 1
}
