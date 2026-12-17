# Dolen developer commands. Run `make` for the list.

COMPOSE ?= docker compose -f deploy/compose/compose.yaml --env-file .env

.DEFAULT_GOAL := help
.PHONY: help up down logs test e2e agent-aarch64 sim-power sim-outage

help: ## List targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

.env:
	cp .env.example .env
	@echo "Created .env from .env.example (dev-only credentials)."

up: .env ## Build and start Postgres, Mosquitto, the backend and the agent
	$(COMPOSE) up -d --build --wait

down: .env ## Stop the stack (V=1 also deletes its data volumes)
	$(COMPOSE) down $(if $(V),--volumes)

logs: .env ## Follow logs of all services
	$(COMPOSE) logs -f

test: .env ## Validate compose and contracts; run Go and Rust tests once they exist
	$(COMPOSE) config -q
	@if command -v uv >/dev/null; then uv run api/validate.py; else python3 api/validate.py; fi
	@if command -v uv >/dev/null; then uv run scripts/sim-power-node/test_sim.py; else echo "skip sim-power-node tests: needs uv"; fi
	@if [ -f backend/go.mod ]; then cd backend && go test ./...; else echo "skip go: no backend/go.mod"; fi
	@if [ -f agent/Cargo.toml ]; then cd agent && cargo test --locked; else echo "skip rust: no agent/Cargo.toml"; fi

e2e: ## Integration tests on real Postgres and Mosquitto: MQTT -> Postgres -> alert (needs Docker)
	@docker info >/dev/null 2>&1 || { echo "make e2e needs a running Docker daemon" >&2; exit 1; }
	cd backend && go test -race -count=1 -v ./test/

agent-aarch64: ## Cross-build the agent for the Pi hub into agent/dist/ (Docker only)
	DOCKER_BUILDKIT=1 docker build --target aarch64 --output type=local,dest=agent/dist agent

# Dev-only simulated power node (#17); MQTT creds come from .env via the environment.
SIM := set -a && . ./.env && set +a && uv run scripts/sim-power-node/sim.py

sim-power: .env ## Simulated power node: readings every 5 s; o/r + Enter for outage/restore
	$(SIM) run $(ARGS)

sim-outage: .env ## One simulated power outage and restore (default 20 s), then exit
	$(SIM) outage $(ARGS)
