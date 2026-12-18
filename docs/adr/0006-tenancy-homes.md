# ADR 0006: Tenancy with homes and home groups

- Status: accepted (by Oleh on 2026-12-18)
- Date: 2026-12-18
- Deciders: Oleh

## Context
M1 has one implicit tenant. All hubs, power nodes, messages and alerts share one set of tables. M2 adds a remote host, and M3 adds users and families. Each row of device data must belong to one home, and one home must never read another home's rows.

Oleh decided the names on 2026-12-18. The tenant is a **home**. A **home group** contains homes under one owner, and a home group may contain other home groups. Login in M3 is own passkeys plus Google login. The backend stores only Google's subject id, never a name or an email.

Constraints: 0 USD, Postgres 18 (ADR 0001), the hexagonal layout and uber.fx (`CLAUDE.md`). About 5 homes in year one, built to grow. Checklist item P1 forbids names, addresses and other personal data in the database.

## Options

Isolation of home data:
1. `home_id` column, filtered only in application code. Pros: simple, no Postgres features. Cons: one missing `WHERE` leaks data across homes; no test proves the absence of such a bug. Cost: free.
2. `home_id` column plus Postgres row-level security. Pros: the database refuses rows of other homes even when a query has a bug; one schema and one migration set. Cons: each transaction must set the home; cross-home jobs need a separate path. Cost: free.
3. One schema or one database per home. Pros: strong isolation. Cons: one migration run per home, more connections, harder cross-home jobs; too heavy for 5 homes. Cost: free, more operations work.

Authorization for users (M3):
1. Roles table in Postgres and checks in Go. Pros: no new service. Cons: nested home groups need recursive queries in every check; the rules spread through the code.
2. OpenFGA (relationship-based access control, Zanzibar model). Pros: nested groups and inherited roles are part of the model; a CNCF project; one `Check` call per decision; stores data in Postgres. Cons: one more service; its tuples must stay in sync with Postgres. Cost: free, Apache-2.0.
3. SpiceDB. Pros: same model, mature. Cons: same sync work; larger to operate on a small VM. Cost: free, Apache-2.0.
4. Casbin. Pros: a library, no service. Cons: policy files do not model nested groups well; the policy lives in each process.

## Decision
Option 2 for isolation, and OpenFGA for authorization in M3. Row-level security makes a cross-home leak a database error, not a silent bug.

Data model (row C):
1. The backend gives each home and each home group a UUIDv7 id from Postgres `uuidv7()`.
2. A home belongs to zero or one home group. A home group has zero or one parent home group.
3. The backend must refuse a parent link that makes a cycle, and nesting deeper than 4 levels.
4. Homes and home groups have no name and no address in M2 (checklist P1). The login ADR in M3 decides labels.
5. `hubs`, `nodes`, every telemetry table and `alerts` get `home_id uuid NOT NULL`, with a foreign key to `homes`.
6. The migration creates one home for existing dev rows. A message from a hub with no home is dropped and logged without its payload.

Row-level security (row D):
1. The backend connects as role `dolen_app`. This role does not own the tables and does not have `BYPASSRLS`.
2. Each table with `home_id` has `ENABLE ROW LEVEL SECURITY` and `FORCE ROW LEVEL SECURITY`.
3. The policy allows a row only when `home_id = current_setting('dolen.home_id', true)::uuid`.
4. The backend sets the home with `set_config('dolen.home_id', $1, true)` at the start of each transaction. The value ends with the transaction, so a pooled connection keeps no home.
5. The `platform` context gives one helper that opens a transaction for one home. Adapters must use it for every query on home data.
6. A query without a home set returns no rows. A CI test must prove this (M2 exit criterion).
7. Ingest finds the home of a hub with one `SECURITY DEFINER` function that returns only the `home_id`. Then ingest sets that home.
8. Jobs that act on all homes (the hub silent check, retention) run one transaction per home. Only migrations run as the table owner.

Authorization (M3, recorded now so M2 code does not block it):
1. The `app` layer declares an `Authorizer` port: `Check(ctx, subject, relation, object) (bool, error)`. The OpenFGA adapter implements it.
2. The model has the types `user`, `home_group` and `home`. A role on a home group applies to its homes and to its child groups.
3. OpenFGA stores its tuples in its own database on the same Postgres server.
4. Postgres stays the source of truth. When the backend changes a home, a group or a membership, it writes an outbox row in the same transaction.
5. One relay reads the outbox, writes the tuples to OpenFGA, and marks the row done. Writes are idempotent, so a retry is safe.
6. M2 has no users, so M2 has no `Authorizer` and no OpenFGA. Oleh uses admin commands on the remote host.

## Consequences
- Easier: one schema; a missing filter returns no rows instead of another home's rows; M3 adds users without a new data model.
- Harder: every adapter must open its transactions through the helper. A test with two homes must cover each new query (row D).
- Harder: the outbox relay in M3 is one more moving part. If it stops, permission changes wait, but no data leaks.
- Glossary: adds `home_id`, row-level security, outbox and `Authorizer`.
- Checklist: no item closes. Row B adds an item for tenant isolation (row-level security on, CI test green, `dolen_app` without `BYPASSRLS`). P1 now also covers homes and home groups.
- Revisit if one home needs data in another region, if homes reach the thousands, or if OpenFGA uses more memory than the remote host allows.
