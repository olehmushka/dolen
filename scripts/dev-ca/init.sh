#!/bin/sh
# Creates the throwaway dev CA for the local stack (ADR 0007, #53) in
# deploy/dev-ca/, which git ignores. Does nothing when a dev CA exists.
#
# It runs in the step-ca image, so the host needs only Docker:
#   1. step ca init: a root CA and an intermediate CA.
#   2. Delete the root key: like the real root, it is not on the CA host.
#   3. Turn on the CRL and a leaf template with a CRL distribution point.
#   4. Start step-ca in the container and issue the dev certificates.
#   5. Write the first CRL as PEM for the broker.
set -eu
. "$(dirname "$0")/common.sh"

if [ -f "$DEV_CA/step/config/ca.json" ]; then
	echo "dev CA exists in $DEV_CA (make ca-clean deletes it)"
	exit 0
fi

if [ -e "$DEV_CA" ]; then
	echo "init.sh: $DEV_CA exists but holds no complete dev CA; delete it and run again" >&2
	exit 1
fi
mkdir -p "$DEV_CA"
chmod 0700 "$DEV_CA"   # keeps other users of this machine out
mkdir -p "$DEV_CA/step" "$DEV_CA/broker" "$DEV_CA/backend" "$DEV_CA/sim" "$DEV_CA/crl"

cat > "$DEV_CA/README.md" <<'README'
# deploy/dev-ca

Throwaway dev CA, made by `scripts/dev-ca/init.sh`. Git ignores this folder.
Never commit these files and never use them anywhere real.

- `step/`: step-ca config, intermediate CA key, password and database.
  The root key was deleted after init.
- `broker/`, `backend/`, `sim/`: certificates and keys per client.
- `crl/crl.pem`: the CRL that the broker loads.

`make ca-clean` deletes this folder; the next `make up` makes a new CA.
README

docker run --rm -i \
	-u "$DOLEN_UID:$DOLEN_GID" \
	-e STEPPATH=/dev-ca/step -e DEV_HUB_ID="$DEV_HUB_ID" -e CRL_URL="$CRL_URL" \
	-v "$DEV_CA:/dev-ca" \
	--entrypoint /bin/sh "$STEP_IMAGE" -s <<'SCRIPT'
set -eu
S=/dev-ca/step
head -c 32 /dev/urandom | base64 > "$S/password"

step ca init --deployment-type standalone --name "Dolen dev CA" \
	--dns step-ca --dns localhost --address :9000 \
	--provisioner dolen-dev \
	--password-file "$S/password" --provisioner-password-file "$S/password" >/dev/null 2>&1
rm -f "$S/secrets/root_ca_key"

mkdir -p "$S/templates"
cat > "$S/templates/leaf.tpl" <<TPL
{
	"subject": {{ toJson .Subject }},
	"sans": {{ toJson .SANs }},
	"keyUsage": ["digitalSignature"],
	"extKeyUsage": ["serverAuth", "clientAuth"],
	"crlDistributionPoints": ["$CRL_URL"]
}
TPL

# Dev certificates live one year. Device certificates in row F get 7 days.
jq --arg crl "$CRL_URL" --arg tpl "$S/templates/leaf.tpl" '
	.crl = {enabled: true, generateOnRevoke: true, cacheDuration: "8760h", idpURL: $crl}
	| .authority.claims = {defaultTLSCertDuration: "8760h", maxTLSCertDuration: "8760h"}
	| .authority.provisioners[0].options = {x509: {templateFile: $tpl}}
	| .dnsNames = ["step-ca", "localhost"]
' "$S/config/ca.json" > "$S/config/ca.json.new"
mv "$S/config/ca.json.new" "$S/config/ca.json"

step-ca "$S/config/ca.json" --password-file "$S/password" >/tmp/step-ca.log 2>&1 &
ca=$!
i=0
until step ca health --ca-url https://localhost:9000 --root "$S/certs/root_ca.crt" >/dev/null 2>&1; do
	i=$((i + 1))
	[ "$i" -lt 50 ] || { cat /tmp/step-ca.log >&2; exit 1; }
	sleep 0.2
done

issue() { # <subject> <crt> <key> [step flags...]
	sub=$1 crt=$2 key=$3
	shift 3
	step ca certificate --ca-url https://localhost:9000 --root "$S/certs/root_ca.crt" \
		--provisioner dolen-dev --password-file "$S/password" "$@" \
		"$sub" "$crt" "$key" >/dev/null 2>&1
}
issue mosquitto /dev-ca/broker/broker.crt /dev-ca/broker/broker.key \
	--san mosquitto --san localhost --san 127.0.0.1
issue svc-health /dev-ca/broker/svc-health.crt /dev-ca/broker/svc-health.key
issue svc-backend /dev-ca/backend/svc-backend.crt /dev-ca/backend/svc-backend.key
issue "$DEV_HUB_ID" /dev-ca/sim/sim.crt /dev-ca/sim/sim.key --san "urn:dolen:hub:$DEV_HUB_ID"

cat "$S/certs/intermediate_ca.crt" "$S/certs/root_ca.crt" > /dev-ca/broker/ca-chain.crt
cp "$S/certs/root_ca.crt" /dev-ca/backend/root_ca.crt
cp "$S/certs/root_ca.crt" /dev-ca/sim/root_ca.crt

curl -sf --cacert "$S/certs/root_ca.crt" https://localhost:9000/1.0/crl -o /tmp/crl.der
step crl inspect --format pem --ca "$S/certs/intermediate_ca.crt" /tmp/crl.der > /dev-ca/crl/crl.pem

kill "$ca"
wait "$ca" 2>/dev/null || true
SCRIPT

# Containers run as other users (mosquitto, distroless nonroot), so files
# inside are readable; the 0700 folder above keeps other host users out.
chmod -R a+rX "$DEV_CA"/broker "$DEV_CA"/backend "$DEV_CA"/sim "$DEV_CA"/crl
echo "dev CA created in $DEV_CA (dev hub id $DEV_HUB_ID)"
