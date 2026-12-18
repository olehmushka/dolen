# ADR 0009: Remote hosting on Oracle Cloud Always Free

- Status: accepted (by Oleh on 2026-12-18)
- Date: 2026-12-18
- Deciders: Oleh

## Context
M2 runs the backend on a remote host, so the home agent at Oleh's home reports to a host outside the home. A host in the home fails in the same power cut that Dolen must report. Hosting must be free (roadmap). Oleh decided on Oracle Cloud Always Free in an EU region, and accepts his card for signup (2026-12-18).

Oracle cut the Always Free Arm allowance on 2026-06-15. It is now 2 OCPUs and 12 GB memory in total ([Oracle docs](https://docs.oracle.com/en-us/iaas/Content/FreeTier/resourceref.htm)). Oracle may reclaim an Always Free VM that is idle for 7 days. Idle means CPU (95th percentile), network and memory use are all below 20%.

Rules from `CLAUDE.md`: Claude threads must not touch real infrastructure, secrets or money. Oleh runs every step on the remote host.

## Options
1. Oracle Cloud Always Free, Arm VM. Pros: 2 OCPUs, 12 GB, 200 GB block storage, 10 TB outbound per month, EU regions. Cons: limits can change without notice; idle VMs may be reclaimed; Arm images only. Cost: free.
2. Oracle Cloud Always Free, AMD micro VM. Pros: same account. Cons: 1 GB memory is too small for Postgres, the broker, `step-ca`, ntfy and the backend. Cost: free.
3. Google Cloud free e2-micro. Pros: stable free tier. Cons: US regions only, 1 GB memory. Cost: free.
4. AWS or Azure free tiers. Pros: large providers. Cons: 12 months or credits only, then paid. Rejected.
5. Small paid VPS in the EU. Pros: stable, simple. Cons: costs money every month. Rejected by the budget.
6. A machine at Oleh's home. Pros: no account. Cons: it fails in the same power cut as the hub. Rejected.

## Decision
Option 1: one Oracle Always Free Arm VM. It is the only free option with enough memory in an EU region.

Account and VM:
1. Oleh creates the account and selects an EU home region at signup. Oracle does not let him change the home region later.
2. The VM uses 1 OCPU and 6 GB memory, with Ubuntu LTS for Arm (Oleh agreed on 2026-12-18). A smaller VM makes normal use stay above the idle limits.
3. The playbook sets Postgres memory so that the VM uses more than 20% of its memory.
4. The boot volume is 50 GB. Data is on a separate block volume, inside the 200 GB limit.

Stack:
1. The VM runs the compose stack: Postgres, Mosquitto, the backend, `step-ca`, ntfy and Caddy.
2. CI builds multi-arch images (`amd64` and `arm64`) and pushes them to GitHub Container Registry. It is free for a public repo.
3. The compose file on the VM pins each image by digest (checklist U4).
4. Oleh deploys a release tag with the playbook steps. There is no automatic deploy.

Network and TLS:
1. The Oracle security list and the host firewall both allow only TCP 22, 443 and 8883, and 9000 for `step-ca`.
2. SSH accepts keys only. Password login and root login are off.
3. Caddy ends public TLS on 443 for the backend enrol API and for ntfy. It gets Let's Encrypt certificates with the TLS-ALPN challenge, so port 80 stays closed.
4. Public TLS needs a domain name. Dolen uses a free subdomain from deSEC (`dedyn.io`, a non-profit in Germany). Oleh decided this on 2026-12-18.
5. Mosquitto listens on 8883 with mTLS and a server certificate from the Dolen intermediate CA (ADR 0007).
6. `step-ca` listens on 9000 for renewal and the root certificate only. It has one provisioner, and only the backend holds its key.
7. Postgres, the backend HTTP port, the ntfy admin API and all other ports bind only to the internal Docker network or `127.0.0.1`.
8. `/alerts` and `/hubs` are not public in M2. Oleh reads them through an SSH tunnel until M3 adds login.

Secrets and backups:
1. Real secrets are SOPS files `deploy/secrets/*.enc.yaml`, encrypted to Oleh's age key (checklist S3). Oleh decrypts them on the VM during deploy.
2. Every night a job dumps Postgres (`pg_dump`) and copies the `step-ca` and ntfy data.
3. The job encrypts the backup with an age public key. Only Oleh has the private key, so the VM cannot read old backups.
4. The job uploads the backup to Oracle Object Storage (20 GB free). It keeps 14 daily backups.
5. Oleh copies one backup per week to his own machine, because a closed Oracle account loses everything in it.
6. The playbook has a restore test on a fresh stack. Oleh runs it before the M2 close (M2 exit criterion).

What a Claude thread may and must not do:
1. A Claude thread may write the playbook, compose files, Caddy and Mosquitto config, firewall rules and backup scripts.
2. A Claude thread may test all of these on a local stack with throwaway keys.
3. A Claude thread must not create an account, sign in to Oracle, run a command on the VM or change DNS.
4. A Claude thread must not hold an SSH key, an age key, a CA key, a real token or the VM address.
5. Oleh runs each playbook step and reports errors without secrets or addresses.

## Consequences
- Easier: one VM and one compose file, the same as the local stack; a restore needs only the playbook and the backup.
- Harder: Oracle can change the free limits again or reclaim the VM. The fallback is a restore from backup to a new VM, then a DNS change at deSEC.
- Harder: the remote host is a single point of failure. A check from outside the remote host is a later item.
- Glossary: adds remote host and playbook.
- Checklist: changes T1 (firewall and listeners on the remote host), T4 (Postgres stays on the internal network) and U4 (digests now).
- Checklist: changes A3 and T5 (the HTTP API stays private; public endpoints use TLS). S3 turns on with the first real secret.
- Checklist: P6 must be in place before the first deploy (row J).
- Revisit if Oracle reclaims the VM or changes the limits again. Revisit also if Oleh accepts a paid host, or the stack needs more memory.
