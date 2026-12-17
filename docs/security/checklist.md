# Security checklist

Walked by Oleh at every milestone close ([process.md](../process.md), Security screening). An agent keeps this file current; only Oleh ticks it.

## How to walk it

1. Copy the "Walk record" block at the bottom into the milestone's close PR description, or into an issue.
2. For each item, run the check and tick it, or file a finding.
3. **Status** is what is expected at this milestone:
   - **in place**: must hold now. If it does not, that is a finding.
   - **M1 limit**: knowingly absent for now. Confirm it is still contained (local only, dev credentials only) and still planned. It becomes **in place** by the milestone named.
   - **n/a yet**: the feature does not exist. Confirm it still does not exist; the item turns on when it does.
4. One issue per finding: label `type:security` plus an `area:` label, title `security: <short claim>`. Never paste a real credential, IP or personal detail into an issue.

Gates in the "Must be in place by" column are requirements, not plans: if work in a later milestone reaches the gate without the item done, it stops until it is.

## 1. Personal data

| # | Check | How to verify | Status | Must be in place by |
| --- | --- | --- | --- | --- |
| P1 | No personal data in the database: no names, emails, street addresses, home IPs, MACs, SSIDs, geolocation | Read `backend/migrations/*.sql`; every column is an opaque id, a measurement, or a time | in place | now |
| P2 | Hub and node ids are opaque generated ids, never a name or a place (`Hub/Kitchen` is rejected) | `api/v0/schemas/`, `api/README.md`; `go test ./internal/telemetry/domain/` runs the invalid examples | in place | now |
| P3 | Check targets are public hosts only; the agent refuses LAN, loopback, link-local, CGNAT, ULA targets | `agent/README.md` config section; agent config tests | in place | now |
| P4 | Logs never contain payloads, `DATABASE_URL`, MQTT passwords | Grep `slog`/`tracing` calls in the diff since last walk; `make up && make logs` and read a minute of output | in place | now |
| P5 | No user accounts, contact details or notification targets (phone, Telegram chat id) stored | Migrations; grep for `email`, `phone`, `chat` | n/a yet | Telegram alerts (M2): ADR on where chat ids live, retention, deletion |
| P6 | Telemetry retention defined and enforced | `backend/README.md` says not implemented | M1 limit | before any real household data, at latest the first remote deployment |
| P7 | Test fixtures and docs hold no real household data | Grep `api/v0/examples`, `backend/test`, `docs` for real IPs, names, addresses | in place | now |

## 2. Authentication and authorization

| # | Check | How to verify | Status | Must be in place by |
| --- | --- | --- | --- | --- |
| A1 | Mosquitto refuses anonymous clients | `deploy/compose/mosquitto/mosquitto.conf` has `allow_anonymous false`; `mosquitto_sub -h 127.0.0.1 -t '#' -C 1 -W 3` without `-u` is refused | in place | now |
| A2 | One shared MQTT dev credential; no per-device credentials, no ACLs (any client can publish as any hub) | `mosquitto.conf`, ADR 0002 | M1 limit | before remote hosting (ADR 0002 requires an ADR first) |
| A3 | Backend HTTP API (`/alerts`, `/hubs`, `/healthz`) has no authentication | `backend/internal/*/ports/http.go` | M1 limit | before the backend listens on anything but localhost |
| A4 | Backend HTTP responses never echo input or internal errors | `alerting/ports/http.go` (400 and 500 bodies are fixed strings) | in place | now |
| A5 | Containers run as non-root | `USER nonroot` in `backend/Dockerfile` and `agent/Dockerfile` | in place | now |

## 3. Secrets

| # | Check | How to verify | Status | Must be in place by |
| --- | --- | --- | --- | --- |
| S1 | No secret in git history | `go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --redact .`; CI `gitleaks` job green | in place | now |
| S2 | `.env` is gitignored; `.env.example` holds only public `*-dev-only` values | `.gitignore`; `git ls-files | grep -E '\.env'` lists only `.env.example` | in place | now |
| S3 | Real secrets only as SOPS + age `deploy/secrets/*.enc.yaml`; the age key is only with Oleh, never in the repo, CI or an agent session | `.gitignore` rules for `deploy/secrets/`, `*.age`, `*.key`; `ls deploy/secrets` | n/a yet (no real secret exists) | first real secret |
| S4 | Credentials come from env, never flags or URLs (keeps them out of `ps` and logs) | `backend/README.md` (`MQTT_URL` has no credentials), `agent/README.md`, simulator README | in place | now |
| S5 | No paid API key or AI service anywhere, CI included | `.github/workflows/`, `.env.example` | in place | now |
| S6 | Broker password file is built inside the container, not written to the repo | `deploy/compose/mosquitto/entrypoint.sh` | in place | now |

## 4. Device pairing

| # | Check | How to verify | Status | Must be in place by |
| --- | --- | --- | --- | --- |
| D1 | A hub or node auto-registers on its first message; the only gate is the broker password | `backend/README.md` devices section | M1 limit | before any hub outside Oleh's machine: a pairing ADR (claim code or per-device key) |
| D2 | Ids in the topic must equal ids in the payload | `telemetry/domain` tests, `backend/test/telemetry_ingest_test.go` (hub mismatch dropped) | in place | now |
| D3 | A node can only report under the hub it is paired with | Needs D1 | n/a yet | with pairing |
| D4 | Unpairing or revoking a device stops its messages being accepted | Needs D1 | n/a yet | with pairing |

## 5. Transport security (TLS)

| # | Check | How to verify | Status | Must be in place by |
| --- | --- | --- | --- | --- |
| T1 | All plain-text ports bind to `127.0.0.1` only | `deploy/compose/compose.yaml` `ports:`; `ss -tlnp` with the stack up shows no `0.0.0.0` for 5432, 1883, 8080 | in place | now |
| T2 | MQTT is plain text; the agent refuses `tls = true` | `agent/README.md`, ADR 0002 | M1 limit | Oracle staging or any non-loopback broker: TLS on, certificate verified, no plain listener |
| T3 | Backend can dial `tls://` brokers | `backend/README.md` `MQTT_URL` | in place (unused) | same as T2 |
| T4 | Postgres is reached with `sslmode=disable` | `DATABASE_URL` in `deploy/compose/compose.yaml` | M1 limit | Postgres on another host |
| T5 | HTTP API is plain text | compose | M1 limit | before A3 is lifted |

## 6. Update signing and releases

| # | Check | How to verify | Status | Must be in place by |
| --- | --- | --- | --- | --- |
| U1 | No self-update or OTA channel exists in the agent or firmware | Grep `agent/` and `firmware/` for download or update code | n/a yet | first update channel: artifacts signed by a key Oleh holds; the device verifies the signature (and refuses downgrades) before installing; ADR first |
| U2 | Release tags are created by Oleh only | `docs/process.md` Releases; branch protection | in place | now |
| U3 | Release artifacts have checksums, and signatures once U1 applies | `docs/playbooks/release.md` once it exists | n/a yet | first release that ships a binary off this machine |
| U4 | Base images pinned to exact versions | `FROM` lines in Dockerfiles; `image:` lines in compose | in place (tags) | digests before staging |

## 7. Untrusted input

| # | Check | How to verify | Status | Must be in place by |
| --- | --- | --- | --- | --- |
| I1 | MQTT payloads: 4 KiB cap, UTF-8, full schema check, lowercase UUIDv7 `msg_id`, rejected messages logged without payload | `telemetry/domain`; `backend/test/` (invalid input does not stop ingest) | in place | now |
| I2 | Ingest handler recovers from panics | `telemetry/ports/mqtt.go` | in place | now |
| I3 | SQL only through sqlc parameters, no string-built queries | `internal/*/adapters/queries.sql`; grep for `fmt.Sprintf` near `Exec`/`Query` | in place | now |
| I4 | Unbounded per-message state is capped (16 check targets per hub) | `alerting/domain/internet.go` `MaxTargetsPerHub` | in place | now |
| I5 | Duplicate or replayed messages are stored once and raise no alert change | `backend/test/alerting_e2e_test.go`, ADR 0005 | in place | now |
| I6 | Agent's offline buffer is bounded by count and age | `deploy/compose/agent/agent.toml` `[buffer]` | in place | now |

## 8. Supply chain and CI

| # | Check | How to verify | Status | Must be in place by |
| --- | --- | --- | --- | --- |
| C1 | `govulncheck`, `gosec`, `cargo audit`, `gitleaks` run on every PR and are green on `main` | `.github/workflows/ci.yml`; latest `main` run | in place | now |
| C2 | Third-party actions pinned to a commit SHA; `persist-credentials: false`; workflow `permissions: contents: read` | `ci.yml` | in place | now |
| C3 | `ci-ok` is required and merge to `main` is blocked without it | Repo settings, branch protection | in place | now |
| C4 | Dependencies locked: `go.sum`, `Cargo.lock` (`--locked` in CI) | Files exist; CI commands | in place | now |
| C5 | No CI job can spend money (no AI review, no paid services) | `ci.yml` | in place | now |

## Walk record

```markdown
Milestone: M_
Walked by: Oleh, YYYY-MM-DD, at commit <sha>
Sections: [ ] 1 personal data [ ] 2 auth [ ] 3 secrets [ ] 4 pairing [ ] 5 TLS [ ] 6 update signing [ ] 7 input [ ] 8 supply chain
Findings filed: #..., #...
M1 limits still accepted: A2, A3, D1, P6, T2, T4, T5 (strike any that are not)
```
