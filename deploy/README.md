# deploy

Infrastructure as code and the local Docker Compose stack. Anything that touches real infrastructure is run by a human only. Secrets: SOPS + age, `deploy/secrets/*.enc.yaml`; the age key never enters the repo or agent sessions.

## Local stack

`deploy/compose/compose.yaml` runs `step-ca` (the dev CA, [ADR 0007](../docs/adr/0007-device-identity-and-pairing.md)), Postgres ([ADR 0001](../docs/adr/0001-storage-postgres.md)), Mosquitto ([ADR 0002](../docs/adr/0002-mqtt-broker-mosquitto.md)) and the Go backend for development. The broker accepts only mTLS clients, as on the remote host.

Needs Docker with Compose v2 and `make`. New machine: follow [docs/playbooks/bootstrap.md](../docs/playbooks/bootstrap.md). From the repo root:

```sh
make up      # first run: copies .env.example to .env, makes the dev CA, builds the backend, waits until all services are up, adds the dev hub
make logs    # follow logs
make down    # stop, keep data
make down V=1  # stop and delete the data volumes; the dev CA stays
make test    # compose config, api contract examples, Go and Rust tests when present
make e2e     # integration tests on throwaway containers: MQTT over mTLS -> Postgres -> alert, topic ACLs, CRL
```

| Service | Host address | Credentials |
| --- | --- | --- |
| `step-ca` 0.31 | `https://127.0.0.1:${STEP_CA_PORT:-9000}` | the dev CA in `deploy/dev-ca/step/` |
| Postgres 19 | `127.0.0.1:${POSTGRES_PORT:-5432}`, database `dolen` | `POSTGRES_USER` / `POSTGRES_PASSWORD` in `.env` |
| Mosquitto 2.1 | `127.0.0.1:${MQTT_TLS_PORT:-8883}`, MQTT over mTLS only | a client certificate from the dev CA; no passwords |
| Backend | `http://127.0.0.1:${BACKEND_PORT:-8080}`, `GET /healthz` (200 ok, 503 if Postgres is down) | none in M1; MQTT as `svc-backend` |
| Agent | off: profile `agent` | the M1 agent has no TLS; row G (#55) gives it a certificate and turns it on |

Ports bind to localhost only. If a port is taken, change `POSTGRES_PORT`, `MQTT_TLS_PORT`, `STEP_CA_PORT` or `BACKEND_PORT` in `.env`. An `.env` from M1 still holds `MQTT_USER`, `MQTT_PASSWORD` and `MQTT_PORT`; the stack ignores them.

The values in `.env.example` are dev-only and public. Never reuse them anywhere real.

### Dev CA and mTLS

`make up` runs `scripts/dev-ca/init.sh` when `deploy/dev-ca/` has no CA. The script runs in the `step-ca` image, so the host needs only Docker. It does these steps:

1. It creates a root CA and an intermediate CA, then deletes the root key.
2. It issues the certificates below, each with a CRL distribution point.
3. It writes the first CRL to `deploy/dev-ca/crl/crl.pem`.

| File in `deploy/dev-ca/` | Common name | Used by |
| --- | --- | --- |
| `broker/broker.crt` | `mosquitto` (SANs `mosquitto`, `localhost`, `127.0.0.1`) | the broker's server certificate |
| `broker/svc-health.crt` | `svc-health` | the broker healthcheck; reads only `$SYS/broker/uptime` |
| `backend/svc-backend.crt` | `svc-backend` | the backend; reads `dolen/v0/+/#` |
| `sim/sim.crt` | `019b3000-0000-7000-8000-00000000d001` (the dev hub id) | the simulator; writes `dolen/v0/<dev hub id>/#` |

Git ignores `deploy/dev-ca/`. The folder has mode `0700`; the files in it are readable, because the containers run as other users. Dev certificates are valid for one year. To get a new dev CA, stop the stack, delete `deploy/dev-ca/` and run `make up`.

The broker config is `compose/mosquitto/mosquitto.conf` and the topic ACL is `compose/mosquitto/acl`. The certificate common name is the MQTT username. A hub may write only below its own `hub_id`, and no hub may read.

`make up` also runs `make dev-hub`: `dolenctl add-hub` puts the dev hub in the first home, so the simulator's messages are stored. Pairing (row F) will replace this.

Watch the messages as `svc-backend`:

```sh
docker run --rm --network dolen_default -v "$PWD/deploy/dev-ca:/c:ro" eclipse-mosquitto:2.1.4-alpine \
  mosquitto_sub -h mosquitto -p 8883 --cafile /c/backend/root_ca.crt \
  --cert /c/backend/svc-backend.crt --key /c/backend/svc-backend.key -t 'dolen/v0/#' -v
```

### Revocation

```sh
make ca-revoke CRT=deploy/dev-ca/sim/sim.crt KEY=deploy/dev-ca/sim/sim.key   # revoke, write the CRL, restart the broker
make ca-revoke-test                                                           # the revocation test on the running stack
sh scripts/dev-ca/crl.sh                                                      # write the CRL again and restart the broker
```

`make ca-revoke-test` issues a throwaway certificate, revokes it in `step-ca`, writes the CRL and sends SIGHUP to the broker. Then it restarts the broker. Result (#53): after the reload, the broker refuses a new connection with the revoked certificate, but an open session stays. Only a restart drops the session. So `revoke.sh` and `crl.sh` restart the broker, as ADR 0007 says. Other clients reconnect.

The CRL is valid for one year in the dev stack (`crl.cacheDuration` in `deploy/dev-ca/step/config/ca.json`). OpenSSL refuses every client when the CRL has expired. The remote host (row K1) must write the CRL again before it expires.
