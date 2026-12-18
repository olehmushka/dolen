# Dolen

Quiet home power and network monitoring, "hidden until it matters". Monorepo: Go backend, Rust home agent, shared contracts, docs.

## Read first

- `docs/process.md`: how work flows, decision rights, conventions. Binding.
- `docs/milestones/` : the current milestone (M1: `m01.md`).
- `docs/adr/`: accepted decisions. Do not contradict an accepted ADR without asking.
- The GitHub issue you were given: it is your brief. Read only the files it names, plus these.

## Layout

```
api/        contracts shared by Go and Rust (MQTT topics, schemas)
backend/    Go module; internal/<context>/{domain,app,ports,adapters}, module.go per context
agent/      Rust home agent, Cargo workspace in crates/
firmware/   reserved for ESP32 firmware
deploy/     compose stack, infra as code (humans run anything real)
scripts/    dev helpers and simulators
docs/       vision, process, milestones, adr, playbooks, security
```

## Go rules

- Hexagonal, Three Dots Labs naming: `ports` = inbound (HTTP, MQTT subscribers), `adapters` = outbound (Postgres, publishers).
- `domain` imports nothing from outer layers. `app` declares the interfaces it needs.
- Dependency injection with uber.fx only: one `fx.Module` per bounded context in `module.go`; `cmd/server/main.go` does wiring only.
- Errors wrapped with context; no panics outside `main`.

## Workflow rules

- Branch per issue, no slashes: `m01-<issue>-<slug>`. Never commit to `main`.
- Conventional Commits with scope: `feat(backend):`, `fix(agent):`, `docs:`, `chore(ci):`.
- Push your branch and open a **draft** PR using the template. Oleh marks ready and merges.
- Run `/security-review` on your diff before asking for review; note findings in the PR.
- End by commenting a 3-line summary on the issue.
- Ask one batched question when something is ambiguous.
- New spec text (briefs, ADRs, milestone docs) follows "Writing specs" in `docs/process.md` and the terms in `docs/glossary.md`. Do not rewrite old docs.

## Never

- Touch personal data, real infrastructure, secrets, money, or make product decisions. Ask Oleh.
- Commit secrets. Only SOPS-encrypted `deploy/secrets/*.enc.yaml` files may hold them.
- Spend money or add a paid service or API key. No AI or Claude review job in CI; `/security-review` stays manual in your thread.

## Commands

Filled in as the stack lands (issues for CI, compose, platform, agent skeleton).

- Local stack (step-ca, Postgres, Mosquitto on mTLS, backend; agent off until row G): `make up`, `make logs`, `make down` (`V=1` deletes data). `make up` makes the throwaway dev CA in gitignored `deploy/dev-ca/`. Revocation test: `make ca-revoke-test`. See `deploy/README.md`.
- Backend: `http://127.0.0.1:8080/healthz`; env vars and migrations in `backend/README.md`. Go tests: `cd backend && go test -race ./...`.
- Admin CLI: `docker compose -f deploy/compose/compose.yaml --env-file .env exec backend dolenctl <create-home|create-group|list-homes>`; see `backend/README.md`, homes.
- Agent: `cd agent && cargo test --locked && cargo clippy --locked --all-targets -- -D warnings`; config and aarch64 cross-build (`make agent-aarch64`) in `agent/README.md`.
- Simulated power node: `make sim-outage` (one outage and restore), `make sim-power` (readings, o/r on stdin); see `scripts/sim-power-node/README.md`.
- Tests: `make test` (compose config, `api/validate.py`, simulator tests, Go and Rust tests when present).
- E2E: `make e2e` (Docker needed): `backend/test/` integration tests, MQTT → Postgres → alert, on throwaway containers.
- Fresh machine: `docs/playbooks/bootstrap.md`. Milestone-close security walk: `docs/security/checklist.md`.
- Release: tag `backend-vX.Y.Z` / `agent-vX.Y.Z` (Oleh only) runs `.github/workflows/release.yml`: multi-arch GHCR images, Sigstore attestations. Dry run: `gh workflow run release.yml`. Verify: `docs/playbooks/release.md`.
- CI: `.github/workflows/ci.yml`; `ci-ok` is the required check. Go/Rust jobs skip until `backend/go.mod` / `agent/Cargo.toml` exist.
- Secret scan locally: `go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --redact .`
- Lint workflows: `go run github.com/rhysd/actionlint/cmd/actionlint@latest`
