# Agent workflow: spec-driven development for humans

How a person turns an idea into merged code with Claude agents. The full rules are in [process.md](../process.md); this page is the day-to-day loop.

Rule of thumb: **no issue, no code**. Every piece of work starts as an issue with a brief, and one issue maps to one thread, one branch and one PR.

## 1. Spec (once per feature)

- A milestone is specced in `docs/milestones/mNN.md`, and every issue in it has a brief from the task form.
- For new work, write `Spec: <idea>` in the Claude project chat. A thread drafts the brief as an issue; approve or edit it before anyone codes.
- A brief is ready when it names the files to read, the acceptance criteria and the constraints.

## 2. Build (one issue = one thread)

- Name the issue; don't ask for "the next ticket". Choosing costs tokens and can pick a blocked issue.
- **Cloud thread** (default): in the project chat, write `Start #6 and #8`. Each gets its own thread, reads `CLAUDE.md` and the brief, works on branch `mNN-<issue>-<slug>` and opens a draft PR.
- **Your machine** (Docker, real network, hardware, your credentials): add `on my machine`. The thread runs through Remote Control in your approved `dolen` folder.
- **Terminal**: `cd dolen && claude`, then `Do issue #10, follow CLAUDE.md`.
- Run 2 or 3 threads at once, and only on issues whose "Needs" column in the milestone doc is merged.

Which issues need your machine: the Compose stack, integration and end-to-end tests, real "internet down" tests, and all hardware work. The rest runs in the cloud.

## 3. Review (your main time cost)

- Once a day, go through the draft PRs: read the diff and the `/security-review` findings in the PR description, mark ready, merge.
- Something wrong: comment on the PR. The thread watching it pushes the fix.
- Agents ask in one batched question; answer it in one reply. Don't chat in threads otherwise.

## 4. Close

- Each thread posts a 3-line summary on its issue. The next session reads that instead of the transcript.
- At milestone end: walk `docs/security/checklist.md`, tag the release by hand, add the retro to the milestone doc, update `process.md` if the loop changed.

## Cheat sheet

| You want | Write (project chat) |
| --- | --- |
| A new feature specced | `Spec: <idea>` |
| Work started | `Start #N` or `Start #N and #M` |
| Work on local Docker or hardware | `Start #N on my machine` |
| Status | `What's open in M1?` |
| A fix on a PR | Comment on the PR |
