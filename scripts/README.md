# scripts

Developer helper scripts (simulators, codegen). No script here touches real infrastructure.

- [`sim-power-node/`](sim-power-node/): simulated power node; publishes v0 power readings and outages to the local broker (#17).
- [`dev-ca/`](dev-ca/): the throwaway dev CA for the local stack (#53): `init.sh` (run by `make up`), `crl.sh`, `revoke.sh`, `test-revoke.sh`. See [deploy/README.md](../deploy/README.md), dev CA and mTLS.
