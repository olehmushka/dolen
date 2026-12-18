# Dolen developer commands. Run `make` for the list.

COMPOSE ?= docker compose -f deploy/compose/compose.yaml --env-file .env

# step-ca runs as the host user, who owns deploy/dev-ca (scripts/dev-ca).
export DOLEN_UID := $(shell id -u)
export DOLEN_GID := $(shell id -g)
# Public dev hub id of the simulator certificate (scripts/dev-ca/common.sh).
DEV_HUB_ID := 019b3000-0000-7000-8000-00000000d001

.DEFAULT_GOAL := help
.PHONY: help up down logs test e2e agent-aarch64 sim-power sim-outage dev-ca dev-hub ca-revoke ca-revoke-test

help: ## List targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

.env:
	cp .env.example .env
	@echo "Created .env from .env.example (dev-only credentials)."

up: .env dev-ca ## Make the dev CA if needed; build and start step-ca, Postgres, Mosquitto (mTLS) and the backend
	$(COMPOSE) up -d --build --wait
	@$(MAKE) --no-print-directory dev-hub

dev-ca: ## Make the throwaway dev CA in deploy/dev-ca/ if there is none (needs Docker)
	@sh scripts/dev-ca/init.sh

# Until pairing (row F), add-hub puts the simulator's hub in the first home
# (the default home of migration 00006), so its messages are stored.
dev-hub: .env ## Add the simulator's dev hub to a home (runs again without harm)
	@home=$$($(COMPOSE) exec -T backend dolenctl list-homes | head -n 1 | cut -f 1); \
	if [ -z "$$home" ]; then home=$$($(COMPOSE) exec -T backend dolenctl create-home); fi; \
	$(COMPOSE) exec -T backend dolenctl add-hub --home "$$home" $(DEV_HUB_ID) >/dev/null && \
	echo "dev hub $(DEV_HUB_ID) is in home $$home"

ca-revoke: .env ## Revoke a dev certificate, restart the broker: CRT=deploy/dev-ca/... KEY=deploy/dev-ca/...
	@sh scripts/dev-ca/revoke.sh "$(CRT)" "$(KEY)"

ca-revoke-test: .env ## Revocation test on the running stack: revoke in step-ca, reload, restart
	@sh scripts/dev-ca/test-revoke.sh

down: .env ## Stop the stack (V=1 also deletes its data volumes; the dev CA stays)
	$(COMPOSE) down $(if $(V),--volumes)

logs: .env ## Follow logs of all services
	$(COMPOSE) logs -f

test: .env ## Validate compose and contracts; run Go and Rust tests once they exist
	$(COMPOSE) config -q
	@if command -v uv >/dev/null; then uv run api/validate.py; else python3 api/validate.py; fi
	@if command -v uv >/dev/null; then uv run scripts/sim-power-node/test_sim.py; else echo "skip sim-power-node tests: needs uv"; fi
	@if [ -f backend/go.mod ]; then cd backend && go test ./...; else echo "skip go: no backend/go.mod"; fi
	@if [ -f agent/Cargo.toml ]; then cd agent && cargo test --locked; else echo "skip rust: no agent/Cargo.toml"; fi

e2e: ## Integration tests on real Postgres and Mosquitto (mTLS): MQTT -> Postgres -> alert, ACLs, CRL (needs Docker)
	@docker info >/dev/null 2>&1 || { echo "make e2e needs a running Docker daemon" >&2; exit 1; }
	cd backend && go test -race -count=1 -v ./test/

agent-aarch64: ## Cross-build the agent for the Pi hub into agent/dist/ (Docker only)
	DOCKER_BUILDKIT=1 docker build --target aarch64 --output type=local,dest=agent/dist agent

# Dev-only simulated power node (#17). It connects over mTLS with the dev
# CA's simulator certificate (#53).
SIM := set -a && . ./.env && set +a && \
	MQTT_CA_FILE=deploy/dev-ca/sim/root_ca.crt MQTT_CERT_FILE=deploy/dev-ca/sim/sim.crt \
	MQTT_KEY_FILE=deploy/dev-ca/sim/sim.key uv run scripts/sim-power-node/sim.py

sim-power: .env ## Simulated power node: readings every 5 s; o/r + Enter for outage/restore
	$(SIM) run $(ARGS)

sim-outage: .env ## One simulated power outage and restore (default 20 s), then exit
	$(SIM) outage $(ARGS)
