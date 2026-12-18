# ADR 0007: Device identity, certificates and pairing

- Status: accepted (by Oleh on 2026-12-18)
- Date: 2026-12-18
- Deciders: Oleh

## Context
In M1 every client uses one shared MQTT password (checklist A2). Any client can publish as any hub. A hub registers itself with its first message (D1). MQTT is plain text (T2). These limits must end before the broker listens on the remote host (ADR 0002).

Each family installs the home agent alone, so pairing must be very easy (product decision, 2026-12-18). In M2 only Oleh's Linux machine runs a home agent, and Oleh claims it with an admin command. Families join with a Pi hub in hardware step H1, with QR pairing. The design must work for both without a change on the backend.

Constraints: 0 USD, the repo is public, and the CA keys stay with Oleh. Hubs can lose internet for days during power cuts in Ukraine.

## Options

Device credentials:
1. One MQTT username and password per device. Pros: simple. Cons: a password travels to the device and lives on the broker; no standard renewal or revocation.
2. One device certificate per device, from an own CA, with mTLS on the broker. Pros: the private key never leaves the device; the broker gets the identity from the certificate; standard renewal and revocation. Cons: a CA to run. Cost: free.
3. A cloud IoT service (AWS IoT Core and similar). Pros: managed CA and broker. Cons: costs money above a free tier; ties Dolen to one vendor. Rejected.

Certificate authority:
1. `step-ca` (Smallstep). Pros: issues, renews and revokes; renewal with the current certificate; one container; Apache-2.0. Cons: one more service to back up. Cost: free.
2. OpenSSL scripts. Pros: no service. Cons: renewal and revocation are manual work that someone must code.
3. HashiCorp Vault PKI. Pros: full featured. Cons: heavy for a small VM; licence is BSL since 2023.

Pairing:
1. Claim code: the device asks to enrol and shows a one-time code; a person enters the code for one home. Pros: no secret ships with the device; works with a CLI now and a QR code in H1. Cons: needs a person at the device.
2. A key or token baked in at manufacture. Pros: no person needed. Cons: Dolen has no factory; a leaked token pairs any device.
3. Trust on first use: the first message registers the device (M1). Rejected: anyone with broker access can add a hub.

## Decision
Option 2 for credentials, `step-ca` as the CA, and claim codes for pairing. The device keeps its own key, and a person binds it to a home.

Keys and trust:
1. Oleh creates the Dolen root CA on his own machine. The root key stays offline with Oleh and is never on a server, in the repo or in a Claude thread.
2. The root CA signs one intermediate CA for `step-ca` on the remote host. The intermediate key is encrypted, and its password is a SOPS secret (checklist S3).
3. If an attacker takes control of the remote host, Oleh revokes the intermediate CA with the root key and creates a new one.
4. The home agent package contains the Dolen root CA certificate. The home agent trusts only this root for MQTT and for `step-ca`.

Identity:
1. The backend gives each hub its `hub_id` at claim time. The `hub_id` is a lowercase UUIDv7. It fits the current `hub_id` pattern in `api/v0`.
2. The device certificate has the `hub_id` as its common name and as its only SAN (URI `urn:dolen:hub:<hub_id>`).
3. Services use names that are not UUIDs, for example `svc-backend`. A device can never get such a name.
4. The backend ignores the subject and SANs in the CSR. It uses only the public key, and it sets the name itself.
5. In M2 only hubs get device certificates. A power node sends its messages through its hub. Hardware step H2 decides power node identity in a new ADR.

Pairing steps (row F backend, row G home agent):
1. The home agent creates an ECDSA P-256 key pair. The private key file has mode `0600`.
2. The home agent sends an enrol request with a CSR to the backend over HTTPS.
3. The backend stores the request and returns an enrolment id, an enrolment secret and a claim code.
4. The home agent shows the claim code. In M2 it writes the code to its log and to the `dolen-agent pair` command output.
5. Oleh runs the admin command `claim` with the claim code and a `home_id`.
6. The backend binds the request to the home, gives the `hub_id`, and gets the certificate from `step-ca`.
7. The home agent polls with the enrolment id and secret, and receives the certificate.
8. The home agent connects to the broker with mTLS.

Claim code rules:
1. A claim code has 8 characters from the Crockford base32 alphabet, shown as `XXXX-XXXX`.
2. A claim code is valid for 15 minutes and for one claim.
3. The backend stores only a hash of the claim code and of the enrolment secret.
4. The backend locks an enrolment after 5 wrong claim attempts. It limits enrol requests per source IP.

Broker:
1. Mosquitto has one MQTT listener on port 8883, with TLS and `require_certificate true`. The remote host has no plain-text MQTT listener.
2. `use_identity_as_username true` makes the certificate common name the MQTT username.
3. The ACL gives each hub write access to `dolen/v0/<hub_id>/#` only, with the pattern `dolen/v0/%u/#`.
4. `svc-backend` may read `dolen/v0/+/#`. No device may read any topic.
5. The backend still drops a message where the topic ids differ from the payload ids (checklist D2).

Renewal and revocation:
1. A device certificate is valid for 7 days. The home agent renews it with `step-ca` after half of that time, over mTLS with its current certificate.
2. `step-ca` allows renewal after expiry, so a hub that was offline for days can renew without new pairing. `step-ca` still refuses a revoked certificate.
3. To revoke a hub, Oleh runs the admin command `revoke`. It revokes the certificate in `step-ca` and marks the hub revoked in the backend.
4. `step-ca` writes a new CRL. The broker loads the CRL with `crlfile` and restarts, so it drops the revoked hub's session. Other hubs reconnect, and QoS 1 messages are not lost.
5. Row E may replace the restart with a reload if a test shows that the reload drops the revoked client.
6. The backend drops messages from a revoked hub, as a second check.

## Consequences
- Easier: no shared secret on the broker; each hub can publish only as itself; one revoke command stops a hub.
- Easier: the same flow works for a Pi hub in H1. Only the way the claim code is shown changes (QR code, then a phone).
- Harder: `step-ca` and its database must be in the backup. If its key is lost, every hub must pair again.
- Harder: certificate expiry is a new failure. The home agent must log renewal errors, and the backend must alert on a hub silent as before.
- Glossary: adds root CA, intermediate CA, enrolment, mTLS and admin command.
- Checklist: closes A2, D1 and T2. D4 becomes in place with row E and F. D3 waits for H2. S3 turns on with the intermediate CA password.
- Revisit if Mosquitto cannot drop a revoked client without a restart at 50 hubs. Revisit also if power nodes need their own certificates (H2).
