# Dolen work process v1

Agreed 2026-12-16. This file is the source of truth; it changes by pull request and is reviewed at each milestone close.

## Principles

Spend resources in this order: money first, then Oleh's time, then AI tokens.

1. **Write context once, read it many times.** Every person and agent starts from the same files (vision, milestone, brief, decisions).
2. **Nothing starts without a definition of done.** A task without acceptance criteria goes back to spec, not to an agent.
3. **Free tools first.** Tooling budget is 0 USD/month; paid only when a measured bottleneck appears.
4. **Humans own irreversible and value decisions; agents own reversible execution.**
5. **Small batches, short loops.** One milestone at a time, tasks sized to one agent session, merged often.
6. **The process itself is versioned** (this file).

## Tools

- **GitHub**: code, docs, issues, milestones, one Project board, Actions CI, releases.
- **Claude project**: coordinator chat, one thread per task, project memory.
- Out of the repo: secrets, personal data, money records.

## Value stream

One loop per milestone: spec → brief → build → test → security screening → review and merge → release → close.
Failed tests loop back to the agent's thread without Oleh; only review, merge and release need Oleh's time. The brief (issue) is the hand-off point.

## Roles and decision rights

Roles are hats; today Oleh wears all human hats.

| Role | Owns | Today |
| --- | --- | --- |
| Product owner | Vision, milestone scope, priorities, product decisions | Oleh |
| Tech lead | Architecture, ADRs, code review, merge | Oleh |
| Engineer | Briefs to code and tests | Claude threads |
| Security reviewer | Threat model, screening sign-off | Claude drafts, Oleh signs |
| Release manager | Release playbook, manual releases, infra | Oleh only |
| Coordinator | Routing, status, memory upkeep | Claude coordinator |

| Area | Agent may | Agent must ask | Human only |
| --- | --- | --- | --- |
| Code inside an approved brief | Write, test, commit, push a task branch, open a draft PR | Deviating from the brief or an ADR | Merge to `main` |
| Spec and docs | Draft, propose by PR | Changing scope | Approving scope |
| Personal data | Read schema docs only | Any access | All handling |
| Infrastructure and releases | Draft playbooks and scripts | Running anything against real infra | Every release |
| Money | Nothing | Any spend | All spend |
| Product decisions | List options with a recommendation | Always | Choosing |

## Token economy

1. One thread per issue. The thread reads the brief, `CLAUDE.md` and only the files the brief names.
2. `CLAUDE.md` stays under about 150 lines.
3. Briefs name the files to touch and the acceptance tests.
4. Agents batch ambiguous questions into one ask.
5. Default model and effort for routine coding; raise effort for architecture, security, or a fix failing twice.
6. No subagents or deep research unless the brief asks.
7. Tests: re-run only failing ones while fixing; full suite once before the PR.
8. Every thread ends with a PR or a doc plus a 3-line summary comment on the issue.

## Conventions

- **Monorepo**: Go backend (`backend/`), Rust agent (`agent/`), contracts (`api/`), firmware (`firmware/`), docs, deploy.
- **Go layout**: bounded context first (Three Dots Labs style): `domain`, `app`, `ports` (inbound), `adapters` (outbound), one `fx.Module` per context. Interfaces live in `app`, next to their users.
- **Branches**: one per task, no slashes: `m01-<issue-number>-<slug>`, e.g. `m01-42-mqtt-ingest`. Squash-merged into `main`.
- **Commits**: Conventional Commits with a component scope: `feat(agent):`, `fix(backend):`, `docs:`, `chore(ci):`.
- **Tags**: per component, `backend-v0.1.0`, `agent-v0.1.0`.
- **PRs**: draft by the agent, ready and merge by Oleh. Template: summary, linked issue, test evidence, security notes.
- **ADRs**: any costly-to-reverse choice gets a 1-page ADR in `docs/adr/` before code.
- **Milestone doc**: `docs/milestones/mNN.md`: goal, exit criteria, issues, risks; closed with a short retro.
- **Labels**: `type:feat|bug|chore|spec|security`, `area:backend|agent|firmware|infra|docs`, `agent-ok`, `human-only`. Milestones use GitHub milestones.

## Writing specs

New spec text uses a light form of Simplified Technical English (ASD-STE100 style), decided 2026-12-17. It applies to new briefs, ADRs and milestone docs. It does not apply to code, commit messages or chat. Do not rewrite existing docs to follow it.

1. Write one instruction in one sentence of 20 words or fewer.
2. Write descriptions in sentences of 25 words or fewer.
3. Use the active voice. Name who does the action.
4. Use only terms from [glossary.md](glossary.md). Give each word one meaning. Add new terms to the glossary in the same PR.
5. Use "must", "must not" and "may" as the glossary defines them. Do not use "should" in a requirement.
6. Write steps as a numbered list, one action per step.
7. Do not use idioms, slang or phrasal verbs when a single verb exists ("start", not "kick off").
8. Keep paragraphs to 6 sentences or fewer.

The writer checks the text before the PR. There is no CI check and no paid checker. The official ASD dictionary is not used: it has no software terms. Add a free linter (Vale) only if the style drifts.

## Releases

Manual and human-run, guided by `docs/playbooks/release.md` (agent drafts, Oleh rehearses once): preconditions, tag, pre-flight, deploy commands, verify, rollback, record in `docs/releases.md`. `docs/playbooks/bootstrap.md` covers a fresh environment.

Cadence while solo: milestone start (doc + briefs), daily as available (hand `agent-ok` issues to threads, review draft PRs), milestone end (security screening, release, retro, update this file).

## Infrastructure and secrets

- Local Docker Compose now; Oracle Cloud Always Free for staging when a device needs a remote backend.
- Secrets: SOPS + age in `deploy/secrets/*.enc.yaml`; the age key lives only with Oleh. CI secrets in GitHub Actions secrets. Agents never get the age key or production credentials.

## Security screening

- **Agent, during development**: `/security-review` on its diff before asking for review; findings in the PR.
- **CI, every PR**: `govulncheck`, `gosec`, `cargo audit`, `gitleaks`. No AI or Claude review job in CI: it could spend money (decided 2026-12-16).
- **Human, milestone close**: Oleh walks `docs/security/checklist.md`.

## Hardware (approved, not bought)

- Hub: Raspberry Pi Zero 2 W or Pi 4 with UPS HAT; runs the Rust agent (`aarch64-unknown-linux-gnu`).
- Power node: ESP32-C6 or C3 with a split-core CT clamp, MQTT to the hub.
- Safety: CT clamps go around one insulated wire. Anything that opens the electrical panel is an electrician's job, never an agent brief.
