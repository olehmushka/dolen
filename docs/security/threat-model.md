# Threat model: M2

Status: draft. Oleh approves it in the PR for issue #50. Claude drafts, Oleh signs ([process.md](../process.md), roles).

## Scope

This threat model covers the M2 system in [m02.md](../milestones/m02.md) and ADRs [0006](../adr/0006-tenancy-homes.md), [0007](../adr/0007-device-identity-and-pairing.md), [0008](../adr/0008-alert-delivery-ntfy.md) and [0009](../adr/0009-remote-hosting-oracle.md). One home agent runs on Oleh's Linux machine. It sends messages to the backend on the remote host. ntfy sends notifications to Oleh's phone.

The threat model uses STRIDE: spoofing (S), tampering (T), repudiation (R), information disclosure (I), denial of service (D) and elevation of privilege (E). The data flow diagram shows the elements, the flows and the trust boundaries. The tables list the threats per element and per flow.

## How to read and update it

1. Find the element or flow in the data flow diagram.
2. Read its table. Each threat has an id, a mitigation, the ADR or checklist item that covers it, and a status.
3. When a row in M2 lands, change the status of its threats from "planned" to "mitigated".
4. When a change adds an element, a flow or a trust boundary, add its threats in the same PR.
5. Do not reuse an id. Mark a threat that no longer applies as "removed".

Status values:

| Status | Meaning |
| --- | --- |
| mitigated | The mitigation is on `main` now. |
| planned (row X) | An M2 row delivers the mitigation. The milestone does not close without it. |
| accepted | Dolen does not mitigate the threat. The reason is in the row. Oleh accepts it when he approves this file. |

## Data flow diagram

```mermaid
flowchart LR
  subgraph home["Trust boundary: home"]
    HA["Home agent"]
    PN["Power node, simulated"]
  end

  subgraph remote["Trust boundary: remote host"]
    CAD["Caddy :443"]
    BRK["Broker, Mosquitto :8883"]
    BE["Backend and notification worker"]
    PG[("Postgres")]
    CA["step-ca :9000"]
    NT["ntfy"]
    BK["Backup job"]
  end

  subgraph internet["Trust boundary: internet"]
    RLY["ntfy.sh relay and Apple push"]
    OBJ[("Oracle Object Storage")]
    GH["GitHub: releases and container registry"]
    LE["Let's Encrypt and deSEC DNS"]
  end

  subgraph phone["Trust boundary: phone"]
    PH["ntfy app"]
  end

  subgraph admin["Trust boundary: Oleh's admin machine"]
    ADM["SSH client, dolenctl, admin web page in a browser"]
    ROOT[("Root CA key, offline")]
  end

  PN -- "F0 readings" --> HA
  HA -- "F1 enrol, F2 poll: HTTPS" --> CAD
  CAD -- "F1, F2" --> BE
  HA -- "F3 messages: MQTT, mTLS" --> BRK
  HA -- "F4 renewal: mTLS" --> CA
  BRK -- "F5 messages as svc-backend" --> BE
  BE -- "F6 SQL with home set" --> PG
  BE -- "F7 sign and revoke" --> CA
  CA -- "F8 CRL file" --> BRK
  BE -- "F9 publish with token" --> NT
  NT -- "F10 message id and topic hash" --> RLY
  RLY -- "F10 wake up" --> PH
  PH -- "F11 fetch text: HTTPS" --> CAD
  CAD -- "F11" --> NT
  ADM -- "F12 SSH tunnel" --> BE
  BK -- "F13 encrypted backup" --> OBJ
  GH -- "F14 images by digest, packages" --> remote
  GH -- "F14 packages" --> HA
  LE -- "F15 TLS certificate" --> CAD
  ROOT -. "F16 signs intermediate CA, by hand" .-> CA
```

## Elements and flows

| Id | Element or flow | Trust boundary: where it runs, or what it crosses |
| --- | --- | --- |
| HA | Home agent on Oleh's Linux machine | home |
| PN | Power node. In M2 a script simulates it on the local stack | home |
| BRK | Broker (Mosquitto) on the remote host | remote host |
| BE | Backend, its notification worker and the admin commands | remote host |
| PG | Postgres on the remote host | remote host |
| CA | `step-ca` with the intermediate CA | remote host |
| NT | ntfy on the remote host | remote host |
| CAD | Caddy, the public TLS endpoint on 443 | remote host |
| RLY | ntfy.sh relay and Apple push, for iPhone | internet |
| ADM | Oleh's admin access: SSH, admin commands, admin web page | Oleh's admin machine |
| KEY | Root CA key and intermediate CA key | root CA key: Oleh's admin machine; intermediate CA key: remote host |
| BK | Backup job and Oracle Object Storage | remote host and internet |
| CI | GitHub Actions, release images and packages | internet |
| HOST | The remote host as a whole: VM, OS, Oracle account | remote host |
| F0 | Power node to home agent | inside home |
| F1, F2 | Enrolment request and certificate poll | home to remote host |
| F3 | Messages over MQTT with mTLS | home to remote host |
| F4 | Certificate renewal | home to remote host |
| F5 to F9 | Flows inside the remote host | inside remote host |
| F10 | ntfy to ntfy.sh relay to phone | remote host to internet to phone |
| F11 | Phone fetches the notification text | phone to remote host |
| F12 | Oleh's SSH tunnel | admin machine to remote host |
| F13 | Backup upload | remote host to internet |
| F14 | Image pull and package download | internet to remote host and home |
| F15 | ACME certificate for Caddy | internet to remote host |
| F16 | Intermediate CA signing | admin machine to remote host, by hand |

## Threats

### HA: home agent

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-HA-S1 | S | A device on the home network acts as the broker or `step-ca`. | The home agent trusts only the Dolen root CA for MQTT and `step-ca`. | ADR 0007, keys and trust 4 | planned (row G) |
| TM-HA-T1 | T | An attacker changes a package on its way to the home. | Release packages have checksums and Sigstore attestations. Oleh verifies them before install. | U3, ADR 0010 (row N, not written yet) | planned (row N) |
| TM-HA-T2 | T | Malware with root on the host machine changes the home agent. | None on the host. A `revoke` stops the hub. | D4 | accepted: Dolen does not control a family's machine. |
| TM-HA-I1 | I | An attacker reads the device private key from disk. | The key never leaves the device. The key file has mode `0600`. A device certificate is valid for 7 days. | ADR 0007, pairing 1; D4 | planned (row G) |
| TM-HA-I2 | I | Logs show payloads or credentials. | Logs never contain payloads or credentials. | P4 | mitigated |
| TM-HA-D1 | D | Internet down makes the home agent lose messages. | The offline buffer is bounded by count and age. It sends the messages later. | I6 | mitigated |
| TM-HA-D2 | D | The device certificate expires during a long outage. | `step-ca` allows renewal after expiry. Renewal starts at half of the validity. | ADR 0007, renewal 1 and 2 | planned (rows E and G) |
| TM-HA-E1 | E | The home agent process gets more rights than it needs. | The container runs as non-root. The systemd unit runs as its own user. | A5 | planned (row I1) |

### PN and F0: power node

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-PN-S1 | S | A device acts as a power node of the hub. | None in M2. The power node is a simulator, and it has no device certificate. | D3, ADR 0007, identity 5 | accepted: no real power node exists in M2. Hardware step H2 decides its identity. |

### F1 and F2: enrolment and certificate poll

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-EN-S1 | S | An attacker enrols a device and makes Oleh claim it. | Oleh claims only a claim code that his own device shows. The admin command needs the claim code and a `home_id`. | ADR 0007, pairing 4 and 5 | planned (row F) |
| TM-EN-S2 | S | An attacker asks for a certificate with another hub's name. | The backend ignores the subject and SANs in the CSR. It sets the `hub_id` itself. | ADR 0007, identity 4 | planned (row F) |
| TM-EN-T1 | T | An attacker on the path changes the CSR or the certificate. | Enrolment uses public TLS through Caddy. The home agent checks that the certificate chains to the root CA and matches its key. | T5, ADR 0007, keys and trust 4 | planned (rows F and G) |
| TM-EN-I1 | I | An attacker learns a claim code or an enrolment secret. | Enrolment uses TLS. The backend stores only hashes. A claim code is valid for 15 minutes and for one claim. The secret is never in a URL. | ADR 0007, claim code rules 2 and 3; S4 | planned (row F) |
| TM-EN-D1 | D | An attacker sends many enrol requests. | The backend limits enrol requests per source IP. | ADR 0007, claim code rules 4 | planned (row F) |
| TM-EN-E1 | E | An attacker guesses a claim code. | Only an admin command can claim. The backend locks an enrolment after 5 wrong attempts. | ADR 0007, claim code rules 4 | planned (row F) |

### F3 and BRK: MQTT and the broker

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-BRK-S1 | S | A client connects as another hub. | The broker accepts only mTLS clients. The certificate common name is the MQTT username. | A2, T2, ADR 0007, broker 1 and 2 | planned (row E) |
| TM-BRK-S2 | S | A revoked hub still connects. | The broker loads the CRL and restarts. The backend drops messages from a revoked hub. | D4, ADR 0007, renewal 4 and 6 | planned (rows E and F) |
| TM-BRK-T1 | T | A hub publishes on another hub's topics. | The ACL allows writes to `dolen/v0/%u/#` only. The backend drops a message whose topic ids differ from its payload ids. | A2, D2 | planned (row E); D2 mitigated |
| TM-BRK-T2 | T | An attacker changes a message on the path. | MQTT uses TLS. | T2 | planned (row E) |
| TM-BRK-R1 | R | A hub denies that it sent a message. | The broker identifies the hub by its device certificate. The backend stores `msg_id`, `ts` and `received_at`. | ADR 0007, identity 2 | planned (row E) |
| TM-BRK-I1 | I | An attacker reads messages on the path or on a plain-text listener. | MQTT uses TLS. The remote host has no plain-text MQTT listener. | T1, T2 | planned (rows E and K1) |
| TM-BRK-I2 | I | A hub subscribes to other hubs' topics. | No device may read any topic. Only `svc-backend` may read. | ADR 0007, broker 4 | planned (row E) |
| TM-BRK-D1 | D | A hub or a scanner floods port 8883. | The TLS handshake needs a device certificate. A payload has a 4 KiB cap. `revoke` stops a bad hub. | I1, D4 | accepted: M2 has one hub. A rate limit per client is a later item. |
| TM-BRK-D2 | D | A revoke restarts the broker and drops all sessions. | Other hubs reconnect. QoS 1 messages are not lost. | ADR 0007, renewal 4 and 5 | accepted: a revoke is rare. |
| TM-BRK-E1 | E | A device gets a service name, for example `svc-backend`. | Services use names that are not UUIDs. The backend gives devices only a `hub_id`. | ADR 0007, identity 3 | planned (row F) |

### F4 and CA: `step-ca` and the CA keys

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-CA-S1 | S | An attacker gets a device certificate from `step-ca`. | `step-ca` has one provisioner. Only the backend holds its key. | ADR 0009, network 6 | planned (row E) |
| TM-CA-S2 | S | A revoked device renews its certificate. | `step-ca` refuses to renew a revoked certificate. | ADR 0007, renewal 2 | planned (row E) |
| TM-CA-R1 | R | Nobody can tell which certificates `step-ca` issued. | `step-ca` keeps a database of issued certificates. The backup includes it. | ADR 0009, backups 2 | planned (rows E and K2) |
| TM-CA-I1 | I | An attacker steals the intermediate CA key. | The key is encrypted, and its password is a SOPS secret. If the remote host is taken, Oleh revokes the intermediate CA with the root key. | S3, ADR 0007, keys and trust 2 and 3 | planned (row E) |
| TM-KEY-I1 | I | An attacker steals the root CA key. | The root key stays offline with Oleh. It is never on a server, in the repo or in a Claude thread. | ADR 0007, keys and trust 1 | planned (row E) |
| TM-CA-D1 | D | `step-ca` is down, so hubs cannot renew. | Renewal starts at half of 7 days. Renewal after expiry works. The hub silent alert opens. | ADR 0007, renewal 1 and 2 | planned (rows E and G) |
| TM-CA-D2 | D | The `step-ca` data is lost. | The nightly backup includes the `step-ca` data. The restore test runs before the M2 close. | ADR 0009, backups 2 and 6 | planned (row K2) |
| TM-CA-E1 | E | An attacker uses the public port 9000 for more than renewal. | Port 9000 serves renewal and the root certificate only. | ADR 0009, network 6 | planned (rows E and K1) |

### F5 to F7 and BE: backend

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-BE-S1 | S | A message comes from a hub that has no home. | The backend drops the message and logs it without its payload. | ADR 0006, data model 6 | mitigated (row C) |
| TM-BE-T1 | T | A payload injects SQL or breaks the schema. | The backend checks the full schema. SQL uses only sqlc parameters. | I1, I3 | mitigated |
| TM-BE-I1 | I | A query returns rows of another home. | Row-level security hides rows of other homes. A query without a home set returns no rows. | A6, ADR 0006, row-level security | planned (row D) |
| TM-BE-I2 | I | An HTTP response shows internal errors. | 400 and 500 bodies are fixed strings. | A4 | mitigated |
| TM-BE-D1 | D | Bad or repeated messages stop ingest or change alerts. | The backend recovers from panics. It stores a repeated message once. Per-hub state is capped. | I2, I4, I5 | mitigated |
| TM-BE-E1 | E | A job for all homes reads across homes. | Jobs run one transaction per home. `dolen_app` has no `BYPASSRLS`. Only migrations run as the table owner. | A6, ADR 0006, row-level security 8 | planned (rows D and J) |
| TM-BE-E2 | E | An attacker in the backend signs certificates with the provisioner key. | None inside the remote host. Oleh revokes the intermediate CA and creates a new one. | ADR 0007, keys and trust 3 | accepted: control of the backend means control of the remote host (TM-HOST-E1). |

### PG: Postgres

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-PG-S1 | S | A client from outside the remote host connects to Postgres. | Postgres binds only to the internal Docker network. Its password is a SOPS secret. | T4, S3 | planned (row K1) |
| TM-PG-I1 | I | Oracle or a disk snapshot exposes the database. | The database holds no personal data. | P1 | accepted: Dolen trusts Oracle as its host provider (ADR 0009). |
| TM-PG-D1 | D | Telemetry fills the disk. | Telemetry older than 13 months is deleted. Data is on a separate block volume. | P6, ADR 0009, account and VM 4 | planned (row J) |
| TM-PG-E1 | E | The backend role changes tables or policies. | `dolen_app` does not own the tables. | A6 | planned (row D) |

### F9, NT and F11: ntfy

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-NT-S1 | S | An anonymous client reads or writes an ntfy topic. | `auth-default-access` is `deny-all`. | A7, ADR 0008, ntfy server 2 | planned (row H) |
| TM-NT-S2 | S | A person guesses an ntfy topic. | The topic name has 128 random bits. | ADR 0008, ntfy server 3 | planned (row H) |
| TM-NT-T1 | T | An attacker publishes a false notification. | Only the backend token can write. The token is a SOPS secret. | A7, S3 | planned (row H) |
| TM-NT-I1 | I | A notification shows personal data. | The text names only the alert kind and the time. | P5, ADR 0008, delivery 4 | planned (row H) |
| TM-NT-D1 | D | ntfy or the remote host is down, so no notification arrives. | The worker retries for 1 hour. | ADR 0008, delivery 2 | accepted: a check from outside the remote host is a later item (ADR 0009). |
| TM-NT-E1 | E | An attacker uses the ntfy admin API. | The admin API binds only to the internal network or `127.0.0.1`. | T1, ADR 0009, network 7 | planned (row K1) |
| TM-PH-I1 | I | A lost phone shows notifications. | Oleh removes the ntfy user of that phone. | ADR 0008, ntfy server 5 | accepted: M2 has one phone user, and notifications hold no personal data. |

### F10 and RLY: ntfy.sh relay and Apple push

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-RLY-I1 | I | The relay receives the notification text. | ntfy sends only the message id and a SHA-256 hash of the topic URL. | ADR 0008, iPhone delivery 2 | planned (row H) |
| TM-RLY-I2 | I | ntfy.sh and Apple see when a home gets an alert. | None. | ADR 0008, iPhone delivery 4 | accepted: ADR 0008 accepts this for M2. Web push in M3 adds a second channel. |
| TM-RLY-S1 | S | The relay sends a false wake-up. | The phone gets the text only from Dolen's ntfy over TLS, with its own user. | ADR 0008, iPhone delivery 3 | planned (row H) |
| TM-RLY-D1 | D | The relay is down, so iPhone notifications are late. | Android does not use the relay. | ADR 0008, iPhone delivery 5 | accepted: web push in M3 adds a second channel. |

### CAD and F15: Caddy

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-CAD-S1 | S | An attacker gets a TLS certificate for Dolen's domain name. | Only Oleh holds the deSEC account. Oleh may add a CAA record for Let's Encrypt in row K1. | ADR 0009, network 4 | accepted: a takeover of the deSEC account is outside Dolen's control. |
| TM-CAD-T1 | T | Caddy exposes an internal path, for example `/alerts`, `/hubs` or the admin web page. | Caddy routes only the enrol API and ntfy. | A3, T5, ADR 0009, network 3 and 8 | planned (row K1) |
| TM-CAD-I1 | I | Caddy access logs keep secrets. | Secrets travel in a header or a body, never in a URL. | S4 | planned (rows F and K1) |
| TM-CAD-D1 | D | A flood on port 443 blocks enrolment and notifications. | None. | ADR 0009 | accepted: the remote host has no free protection against floods. |

### ADM and F12: Oleh's admin access

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-ADM-S1 | S | An attacker logs in over SSH. | SSH accepts keys only. Password login and root login are off. | ADR 0009, network 2 | planned (row K1) |
| TM-ADM-S2 | S | A person opens the admin web page without the SSH tunnel. | The page binds only to `127.0.0.1` and needs an admin token. | ADR 0011 (row O, not written yet) | planned (row O) |
| TM-ADM-R1 | R | Nobody can tell which admin command ran and when. | The host auth log records SSH logins. | none | accepted: M2 has one admin. |
| TM-ADM-I1 | I | A Claude thread gets a secret, a key or the address of the remote host. | Claude threads must not hold these. Oleh runs every step on real infrastructure. | S3, ADR 0009, Claude thread rules | mitigated |
| TM-ADM-I2 | I | Oleh's machine is lost with the SSH key, the age key and the root CA key. | None in the repo. | S3 | accepted: Oleh protects his own machine. |
| TM-ADM-E1 | E | A web site in Oleh's browser sends requests to the admin web page through the tunnel. | The page refuses cross-site requests and needs the admin token on each request. | ADR 0011 (row O, not written yet) | planned (row O) |

### BK and F13: backups

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-BK-I1 | I | An attacker reads a backup in Object Storage. | The job encrypts the backup with an age public key. Only Oleh has the private key. | ADR 0009, backups 3 | planned (row K2) |
| TM-BK-D1 | D | Backups are lost with the Oracle account. | Oleh copies one backup per week to his own machine. The restore test runs before the M2 close. | ADR 0009, backups 5 and 6 | planned (row K2) |

### CI and F14: images and packages

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-CI-T1 | T | A changed image runs on the remote host. | The compose file pins each image by digest. Release images have Sigstore attestations. | U4, U3, ADR 0010 (row N) | planned (rows N and K1) |
| TM-CI-T2 | T | A bad dependency or action enters a build. | Dependencies are locked. Actions are pinned to a commit SHA. Scans run on every PR. | C1, C2, C4 | mitigated |
| TM-CI-E1 | E | A CI job pushes to `main` or spends money. | Workflows have `contents: read`. `ci-ok` is required. No job can spend money. | C2, C3, C5 | mitigated |

### HOST: the remote host as a whole

| Id | STRIDE | Threat | Mitigation | Covered by | Status |
| --- | --- | --- | --- | --- | --- |
| TM-HOST-E1 | E | An attacker gets root on the remote host. | Only 4 ports are open, and SSH accepts keys only. After an attack, Oleh revokes the intermediate CA, changes the secrets and restores to a new VM. | T1, ADR 0007, keys and trust 3; ADR 0009 | accepted: the remote host holds every service in M2. |
| TM-HOST-D1 | D | Oracle reclaims the VM or closes the account. | The playbook restores from backup to a new VM. Oleh then changes DNS at deSEC. | ADR 0009, consequences | accepted: the remote host is a single point of failure in M2. |
| TM-HOST-I1 | I | Oracle reads the disks of the VM. | The database holds no personal data. Backups are encrypted. | P1, ADR 0009, backups 3 | accepted: Dolen trusts Oracle as its host provider. |

## Out of scope for M2

- User accounts, login, OpenFGA and the web UI (M3).
- Web push (M3).
- Power node identity and Dolen hardware (hardware steps H1 and H2).
- Families joining (end of M3).

## Approval

- [ ] Oleh approves this threat model and the accepted threats. Date and commit:
