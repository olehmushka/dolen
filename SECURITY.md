# Security policy

Dolen monitors home power and network. This file tells you how to report a vulnerability, and what Dolen does with your report.

## Report a vulnerability

1. Open the **Security** tab of this repository.
2. Select **Report a vulnerability**. The direct link is [new private vulnerability report](../../security/advisories/new).
3. Describe the problem, the affected version or commit, and the steps to reproduce it.

GitHub private vulnerability reporting is the only way to report. Do not open a public issue, pull request or discussion for a vulnerability. Do not put real credentials, IP addresses or personal data in a report.

## What Dolen promises

- The maintainer acknowledges your report within 7 days.
- The maintainer tells you if the report is accepted or declined, and why.
- The maintainer keeps you informed until the fix is released.
- The maintainer publishes a GitHub security advisory for an accepted report after the fix. You are credited in it if you want.

## Supported versions

Only the latest release tag of each component gets security fixes: the latest `backend-v*` tag and the latest `agent-v*` tag. Older tags and the `main` branch between releases get no fixes.

## Scope

In scope:

- The code in this repository: backend, home agent, contracts in `api/`, scripts.
- The deploy files in `deploy/`: compose stack, broker, `step-ca`, ntfy and Caddy configuration.
- Release images, packages and their attestations.

Out of scope:

- Services that Dolen does not run, for example GitHub, Oracle Cloud, deSEC, Let's Encrypt, ntfy.sh and Apple push. Report those to their owners.
- Denial of service by traffic floods.
- Social engineering, and physical attacks on a home or a device.
- Findings that need root on the machine that runs the home agent.

## Safe harbour

Dolen does not take legal action against you for security research that follows this policy in good faith. Test only on your own installation of Dolen, with your own data. Do not access, change or delete data of other people, and stop when you reach such data. Do not degrade a service for other people. Give the maintainer a reasonable time to fix the problem before you disclose it in public.
