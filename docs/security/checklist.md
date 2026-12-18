# Security checklist

Walked by Oleh at every milestone close ([process.md](../process.md), Security screening). An agent keeps this file current; only Oleh ticks it.

## How to walk it

1. Copy the "Walk record" block at the bottom into the milestone's close PR description, or into an issue.
2. For each item, run the check and tick it, or file a finding.
3. **Status** is what is expected at this milestone:
   - **in place**: must hold now. If it does not, that is a finding.
   - **M1 limit**: knowingly absent for now. Confirm it is still contained (local only, dev credentials only) and still planned. It becomes **in place** by the milestone named.
   - **n/a yet**: the feature does not exist. Confirm it still does not exist; the item turns on when it does.
4. **ETSI EN 303 645** names the provision of ETSI EN 303 645 V3.1.3 (2024-09) that the item helps to meet, or "none". An item that helps to meet more than one provision names the closest one.
5. One issue per finding: label `type:security` plus an `area:` label, title `security: <short claim>`. Never paste a real credential, IP or personal detail into an issue.

Gates in the "Must be in place by" column are requirements, not plans: if work in a later milestone reaches the gate without the item done, it stops until it is.

## 1. Personal data

| # | Check | How to verify | ETSI EN 303 645 | Status | Must be in place by |
| --- | --- | --- | --- | --- | --- |
| P1 | No personal data in the database: no names, emails, street addresses, home IPs, MACs, SSIDs, geolocation. Homes and home groups have no name and no address (ADR 0006) | Read `backend/migrations/*.sql`; every column is an opaque id, a measurement, or a time | 6-6 | in place | now |
| P2 | Hub and node ids are opaque generated ids, never a name or a place (`Hub/Kitchen` is rejected) | `api/v0/schemas/`, `api/README.md`; `go test ./internal/telemetry/domain/` runs the invalid examples | 6-4 | in place | now |
| P3 | Check targets are public hosts only; the agent refuses LAN, loopback, link-local, CGNAT, ULA targets | `agent/README.md` config section; agent config tests | none | in place | now |
| P4 | Logs never contain payloads, `DATABASE_URL`, MQTT passwords | Grep `slog`/`tracing` calls in the diff since last walk; `make up && make logs` and read a minute of output | 5.4-1 | in place | now |
| P5 | No user accounts or contact details are stored. The only notification target is the ntfy topic name of a home; no phone number, email or device token (ADR 0008) | Migrations; grep for `email`, `phone`, `token`, `chat` | 6-6 | n/a yet | ntfy alerts (row H): the backend deletes the ntfy topic name with its home |
| P6 | Telemetry retention defined and enforced: 13 months, configurable; alerts stay until their home is deleted | `backend/README.md` says not implemented | 6-6 | M1 limit | before any real home data, at latest the first deploy to the remote host (row J, ADR 0009) |
| P7 | Test fixtures and docs hold no real household data | Grep `api/v0/examples`, `backend/test`, `docs` for real IPs, names, addresses | none | in place | now |

## 2. Authentication and authorization

| # | Check | How to verify | ETSI EN 303 645 | Status | Must be in place by |
| --- | --- | --- | --- | --- | --- |
| A1 | Mosquitto refuses anonymous clients | `deploy/compose/mosquitto/mosquitto.conf` has `allow_anonymous false` and `require_certificate true`; `make e2e` tests `TestBrokerRefusesNoCert` and `TestBrokerRefusesOtherCA` pass | 5.5-4 | in place | now |
| A2 | Each client has its own certificate from the Dolen CA, and no client has a shared MQTT password. The certificate common name is the MQTT username. The ACL lets a hub write only to `dolen/v0/<hub_id>/#` and read nothing. Only `svc-backend` reads `dolen/v0/+/#` | `deploy/compose/mosquitto/mosquitto.conf` and `acl`; `make e2e` tests `TestHubCannotPublishToOtherHub` and `TestDeviceCannotSubscribe` pass (ADR 0007, #53) | 5.1-2A | in place in the local stack (dev CA); the home agent connects with row G | the remote host with the first deploy (row K1) |
| A3 | Backend HTTP API (`/alerts`, `/hubs`, `/healthz`) has no authentication | `backend/internal/*/ports/http.go` | 5.5-5 | M1 limit | before the backend listens on anything but localhost |
| A4 | Backend HTTP responses never echo input or internal errors | `alerting/ports/http.go` (400 and 500 bodies are fixed strings) | 5.6-2 | in place | now |
| A5 | Containers run as non-root | `USER nonroot` in `backend/Dockerfile` and `agent/Dockerfile` | 5.6-7 | in place | now |
| A6 | Tenant isolation: every table with `home_id` has row-level security enabled and forced; `dolen_app` does not own the tables and has no `BYPASSRLS`; a query without a home set returns no rows | `ENABLE` and `FORCE ROW LEVEL SECURITY` in `backend/migrations/*.sql`; `\du dolen_app` in `psql`; the CI test for a query without a home is green (ADR 0006) | none | n/a yet | with row-level security (row D), before the first deploy to the remote host |
| A7 | ntfy refuses anonymous clients (`auth-default-access: deny-all`); the backend token can only write to home topics | ntfy `server.yml`; `ntfy access` shows write-only access for the backend user; a publish without a token is refused (ADR 0008) | 5.5-4 | n/a yet | with ntfy (row H) |

## 3. Secrets

| # | Check | How to verify | ETSI EN 303 645 | Status | Must be in place by |
| --- | --- | --- | --- | --- | --- |
| S1 | No secret in git history | `go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --redact .`; CI `gitleaks` job green | 5.4-3 | in place | now |
| S2 | `.env` is gitignored; `.env.example` holds only public `*-dev-only` values | `.gitignore`; `git ls-files | grep -E '\.env'` lists only `.env.example` | 5.4-3 | in place | now |
| S3 | Real secrets only as SOPS + age `deploy/secrets/*.enc.yaml`; the age key is only with Oleh, never in the repo, CI or an agent session. The intermediate CA key password and the ntfy backend token are such secrets | `.gitignore` rules for `deploy/secrets/`, `*.age`, `*.key`; `ls deploy/secrets` | 5.5-8 | n/a yet (no real secret exists) | first real secret: the intermediate CA password (ADR 0007, row E) |
| S4 | Credentials come from env, never flags or URLs (keeps them out of `ps` and logs) | `backend/README.md` (`MQTT_URL` has no credentials), `agent/README.md`, simulator README | 5.5-8 | in place | now |
| S5 | No paid API key or AI service anywhere, CI included | `.github/workflows/`, `.env.example` | none | in place | now |
| S6 | The broker has no password file (since #53). Dev CA keys exist only in `deploy/dev-ca/`, which git ignores | `.gitignore` has `/deploy/dev-ca/`; `git ls-files deploy/dev-ca` prints nothing; gitleaks (S1) is green | 5.4-3 | in place | now |

## 4. Device pairing

| # | Check | How to verify | ETSI EN 303 645 | Status | Must be in place by |
| --- | --- | --- | --- | --- | --- |
| D1 | A hub or node auto-registers on its first message; the only gate is the broker password | `backend/README.md` devices section | 5.5-5 | M1 limit | before any hub outside Oleh's machine: claim code pairing; the backend gives the `hub_id` and ignores names in the CSR (ADR 0007, rows F and G) |
| D2 | Ids in the topic must equal ids in the payload | `telemetry/domain` tests, `backend/test/telemetry_ingest_test.go` (hub mismatch dropped) | 5.13-1B | in place | now |
| D3 | A power node can only report under the hub it is paired with | Needs D1. In M2 a power node sends through its hub and has no device certificate (ADR 0007) | 5.5-4 | n/a yet | hardware step H2: a new ADR on power node identity |
| D4 | Revoking a device stops its messages being accepted: the admin command `revoke` revokes the certificate in `step-ca`, the broker loads the CRL, and the backend drops messages from a revoked hub | ADR 0007; `make ca-revoke-test` on the dev stack and the `make e2e` test `TestRevokedCertRefused` pass. A reload (SIGHUP) refuses new connections, but only a restart drops an open session (#53) | 5.5-8 | broker part in place (row E); `dolenctl revoke` and the backend check not yet | with pairing (row F) |

## 5. Transport security (TLS)

| # | Check | How to verify | ETSI EN 303 645 | Status | Must be in place by |
| --- | --- | --- | --- | --- | --- |
| T1 | All plain-text ports bind to `127.0.0.1` only. On the remote host, the Oracle security list and the host firewall allow only TCP 22, 443, 8883 and 9000 | `deploy/compose/compose.yaml` `ports:`; `ss -tlnp` with the stack up shows no `0.0.0.0` for 5432, 8883, 8080, 9000; on the remote host Oleh runs `ss -tlnp` and reads the firewall rules | 5.6-1 | in place | now; the remote host part with the first deploy (row K1, ADR 0009) |
| T2 | The broker has one MQTT listener, on 8883, with TLS 1.2 or newer and `require_certificate true`. It has no plain-text listener | `deploy/compose/mosquitto/mosquitto.conf`; `openssl s_client -connect 127.0.0.1:8883` with no client certificate is refused (ADR 0007, #53) | 5.5-1 | in place in the local stack; the M1 home agent cannot use TLS until row G, so its compose service is off | the remote host with the first deploy (row K1) |
| T3 | The backend connects to the broker over mTLS as `svc-backend`. It trusts only the root in `MQTT_CA_FILE` | `backend/README.md` (`MQTT_URL`, `MQTT_CA_FILE`, `MQTT_CERT_FILE`, `MQTT_KEY_FILE`); `make e2e` | 5.5-1 | in place | now |
| T4 | Postgres is reached with `sslmode=disable` | `DATABASE_URL` in `deploy/compose/compose.yaml` | 5.5-1 | M1 limit | Postgres on another host. On the remote host Postgres binds only to the internal Docker network (ADR 0009) |
| T5 | HTTP API is plain text | compose | 5.8-1 | M1 limit | before A3 is lifted. Public endpoints (enrol API, ntfy) use TLS through Caddy on 443; the HTTP API stays private, behind an SSH tunnel (ADR 0009) |

## 6. Update signing and releases

| # | Check | How to verify | ETSI EN 303 645 | Status | Must be in place by |
| --- | --- | --- | --- | --- | --- |
| U1 | No self-update or OTA channel exists in the agent or firmware | Grep `agent/` and `firmware/` for download or update code | 5.3-10 | n/a yet | first update channel: artifacts signed by a key Oleh holds; the device verifies the signature (and refuses downgrades) before installing; ADR first |
| U2 | Release tags are created by Oleh only | `docs/process.md` Releases; branch protection | none | in place | now |
| U3 | Release artifacts have checksums and signatures. Release images have Sigstore provenance and SBOM attestations, and their digests are in the release notes (ADR 0010) | `.github/workflows/release.yml`; the verify steps in `docs/playbooks/release.md` pass with `gh attestation verify` | 5.3-9 | in place for images (#57); not yet for packages | images: first release tag. Packages: row I1. An update channel on a device still needs U1 |
| U4 | Base images pinned to exact versions | `FROM` lines in Dockerfiles; `image:` lines in compose; release notes give each image digest (ADR 0010) | 5.6-9 | in place (tags); release digests in place (#57) | digests before staging: the compose file on the remote host pins each image by the digest from the release notes (ADR 0009, row K1) |

## 7. Untrusted input

| # | Check | How to verify | ETSI EN 303 645 | Status | Must be in place by |
| --- | --- | --- | --- | --- | --- |
| I1 | MQTT payloads: 4 KiB cap, UTF-8, full schema check, lowercase UUIDv7 `msg_id`, rejected messages logged without payload | `telemetry/domain`; `backend/test/` (invalid input does not stop ingest) | 5.13-1B | in place | now |
| I2 | Ingest handler recovers from panics | `telemetry/ports/mqtt.go` | 5.9-1 | in place | now |
| I3 | SQL only through sqlc parameters, no string-built queries | `internal/*/adapters/queries.sql`; grep for `fmt.Sprintf` near `Exec`/`Query` | 5.13-1 | in place | now |
| I4 | Unbounded per-message state is capped (16 check targets per hub) | `alerting/domain/internet.go` `MaxTargetsPerHub` | 5.13-1B | in place | now |
| I5 | Duplicate or replayed messages are stored once and raise no alert change | `backend/test/alerting_e2e_test.go`, ADR 0005 | 5.13-1B | in place | now |
| I6 | Agent's offline buffer is bounded by count and age | `deploy/compose/agent/agent.toml` `[buffer]` | 5.9-2 | in place | now |

## 8. Supply chain and CI

| # | Check | How to verify | ETSI EN 303 645 | Status | Must be in place by |
| --- | --- | --- | --- | --- | --- |
| C1 | `govulncheck`, `gosec`, `cargo audit`, `gitleaks` run on every PR and are green on `main` | `.github/workflows/ci.yml`; latest `main` run | 5.2-3 | in place | now |
| C2 | Third-party actions pinned to a commit SHA; `persist-credentials: false`; workflow `permissions: contents: read` | `ci.yml` | 5.6-9 | in place | now |
| C3 | `ci-ok` is required and merge to `main` is blocked without it | Repo settings, branch protection | 5.6-9 | in place | now |
| C4 | Dependencies locked: `go.sum`, `Cargo.lock` (`--locked` in CI) | Files exist; CI commands | 5.6-9 | in place | now |
| C5 | No CI job can spend money (no AI review, no paid services) | `ci.yml` | none | in place | now |

## ETSI provisions that no item covers yet

These provisions of ETSI EN 303 645 V3.1.3 have no checklist item. "In M2" means an M2 row or doc meets it, and an item may follow. This table also gives the reasons that provision 5.0-1 asks for.

| Provision | Topic | Decision | Reason |
| --- | --- | --- | --- |
| 5.0-1 | Reasons for provisions not met | in M2 | This table and the checklist record the reasons. |
| 5.1-1, 5.1-2 | Unique device passwords | not applicable | No device has a password. A device uses a device certificate (ADR 0007). |
| 5.1-3, 5.1-4, 5.1-5 | User authentication | later | M2 has no user login. The M3 login ADR covers passkeys and Google login. |
| 5.2-1 | Public vulnerability disclosure policy | in M2 | `SECURITY.md` names GitHub private vulnerability reporting (row B). |
| 5.2-2 | Act on reports in time | in M2 | `SECURITY.md` promises an acknowledgement within 7 days. |
| 5.3-1 to 5.3-8, 5.3-4A, 5.3-4B, 5.3-6A, 5.3-6B, 5.3-11, 5.3-12 | Update mechanism | later | No update channel exists. Item U1 needs an ADR before one exists. |
| 5.3-13 | Published support period | in M2 | `SECURITY.md` says that only the latest tag gets fixes. |
| 5.3-14, 5.3-15, 5.3-15A, 5.3-15B | Devices that cannot update | not applicable | The home agent can get a new version. |
| 5.3-16 | Model designation | later | Hardware step H1 gives the Pi hub a label. |
| 5.4-2 | Hard-coded device identity | not applicable | The home agent creates its key on the device. Nothing is hard-coded (ADR 0007). |
| 5.4-4 | Unique critical security parameters per device | in M2 | Each hub has its own key pair and device certificate (rows E and G). |
| 5.5-2 | Reviewed cryptography implementations | in M2 | Rows E and G use standard TLS libraries. Dolen writes no cryptography of its own. |
| 5.5-3 | Cryptography can change | later | A new release changes algorithms. An update channel waits for U1. |
| 5.5-6, 5.5-7 | Critical security parameters in transit | in M2 | Enrolment uses HTTPS; renewal uses mTLS (rows F and G). |
| 5.6-3, 5.6-4, 5.6-4A, 5.6-4B, 5.6-8 | Physical and debug interfaces, memory access control | later | M2 has no Dolen hardware. Hardware steps H1 and H2 cover them. |
| 5.6-5 | Only needed services | in M2 | The remote host runs only the compose stack (row K1, T1). |
| 5.6-6 | Minimal code | later | Review the home agent features at the M3 close. |
| 5.7-1, 5.7-2 | Secure boot | later | Dolen does not control the boot of a family's Linux machine. Hardware step H1 decides for the Pi hub. |
| 5.8-2 | Sensitive personal data in transit | in M2 | Every link to the remote host uses TLS (T2, T5). |
| 5.8-3 | External sensing documented | later | The power node documentation in hardware step H2 covers it. |
| 5.9-3 | Stable network connection | in M2 | The home agent reconnects with backoff after a renewal or a broker restart (row G). |
| 5.10-1 | Telemetry checked for security anomalies | later | M2 has only the hub silent alert. An anomaly check is a later item. |
| 5.11-1 to 5.11-4 | Users delete their data | later | M2 has no users. The M3 login ADR covers deletion of a home and its data. |
| 5.12-1, 5.12-2 | Easy and secure installation | in M2 | The install script installs the home agent with one command (row I2). |
| 5.12-3 | Guidance to check the setup | later | Add a check command to the home agent after row I2. |
| 5.13-1A | Input through user interfaces | in M2 | The admin web page checks its input (row O). |
| 6-1, 6-2, 6-3, 6-3A, 6-3B, 6-5 | Information and consent on personal data | later | M2 stores no personal data (P1). M3 adds users and a privacy notice. |
| 6-7 | Data only for aggregates | later | Reports in M4 compute aggregates. |
| 6-8 | Anonymization | not applicable | Device data has no personal data to remove (P1, P2). |

## Walk record

```markdown
Milestone: M_
Walked by: Oleh, YYYY-MM-DD, at commit <sha>
Sections: [ ] 1 personal data [ ] 2 auth [ ] 3 secrets [ ] 4 pairing [ ] 5 TLS [ ] 6 update signing [ ] 7 input [ ] 8 supply chain
Findings filed: #..., #...
M1 limits still accepted: A2, A3, D1, P6, T2, T4, T5 (strike any that are not)
```
