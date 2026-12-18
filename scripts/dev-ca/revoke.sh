#!/bin/sh
# Revokes a dev certificate in step-ca, writes the CRL and restarts the
# broker (ADR 0007). Dev stack only.
#
#   revoke.sh <crt-file> <key-file>
#
# The files must be inside deploy/dev-ca/. step-ca checks the revoke request
# with the certificate's own key (mTLS), so no provisioner token is needed.
set -eu
. "$(dirname "$0")/common.sh"

[ $# -eq 2 ] || { echo "usage: revoke.sh <crt-file> <key-file>" >&2; exit 2; }
crt=$(realpath "$1")
key=$(realpath "$2")
case "$crt$key" in
*"$DEV_CA"/*"$DEV_CA"/*) ;;
*) echo "revoke.sh: both files must be inside $DEV_CA" >&2; exit 2 ;;
esac

# deploy/dev-ca is mounted as /dev-ca in a one-off step container.
docker run --rm -u "$DOLEN_UID:$DOLEN_GID" --network "$(network)" \
	-v "$DEV_CA:/dev-ca:ro" --entrypoint step "$STEP_IMAGE" \
	ca revoke --ca-url https://step-ca:9000 --root /dev-ca/step/certs/root_ca.crt \
	--cert "/dev-ca/${crt#"$DEV_CA"/}" --key "/dev-ca/${key#"$DEV_CA"/}" --reason "dev revoke"
"$(dirname "$0")/crl.sh"
