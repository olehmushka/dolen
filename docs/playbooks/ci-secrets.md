# CI secrets

Human-run. Agents never see or handle these values.

## CLAUDE_CODE_OAUTH_TOKEN

Used by `.github/workflows/claude-review.yml`: a Claude security review of the PR diff, using the Claude subscription (0 USD extra).

**When it runs**: on PRs that are not drafts: when marked ready, opened as ready, reopened, or on a new push to a ready PR. Drafts never run it.

**Without the secret**: the job succeeds with the notice "CLAUDE_CODE_OAUTH_TOKEN is not set; skipping…" in the run summary.

**Not a required check**: it stays out of `ci-ok`, so a usage limit or outage never blocks a merge. If it fails, rely on the blocking checks (gitleaks, govulncheck, gosec, cargo audit) and the agent's `/security-review` notes in the PR.

### Create and add

1. On your machine, signed in with your Pro or Max account:
   ```sh
   claude setup-token
   ```
   Copy the token it prints.
2. Add it as a repository Actions secret, reading from stdin so it stays out of shell history:
   ```sh
   gh secret set CLAUDE_CODE_OAUTH_TOKEN
   # paste the token, press Enter, then Ctrl-D
   ```
   Or: repo **Settings → Secrets and variables → Actions → New repository secret**.
3. Never paste the token into an issue, PR, chat or agent thread, or any file in the repo.

### Verify

1. Mark any draft PR ready (or push to a ready PR).
2. In **Actions → claude-review**, the `security-review` job runs the "Claude security review" step (not the skip step).
3. The PR gets a comment starting with `## Claude security review`, plus inline comments for High/Medium findings.

### Rotate or revoke

- The token expires (about one year). When the job starts failing on auth, repeat **Create and add**; `gh secret set` overwrites the old value.
- If the token may have leaked: revoke it from your Claude account settings, then `gh secret delete CLAUDE_CODE_OAUTH_TOKEN` or set a new one.
- Record rotations in your own notes, not in the repo.
