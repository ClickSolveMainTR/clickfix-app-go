SHELL := /bin/bash

ENV_FILE ?= $(firstword $(wildcard .env))
PROD_ENV_FILE ?= .env.server

define load_env
if [ -f "$(ENV_FILE)" ]; then \
	set -a; \
	while IFS= read -r line || [ -n "$$line" ]; do \
		case "$$line" in \#*|'') continue ;; esac; \
		if [[ "$$line" =~ ^([A-Za-z_][A-Za-z0-9_]*)=(.*)$$ ]]; then \
			export "$${BASH_REMATCH[1]}=$${BASH_REMATCH[2]}"; \
		fi; \
	done < "$(ENV_FILE)"; \
	set +a; \
fi;
endef

FRONTEND_PORT ?= 3000

.PHONY: infra infra-down infra-logs infra-ps migrate-up backend-dev frontend-dev collab-dev local-dev \
	free-dev-ports prod-config prod-up prod-down tools create-super-admin seed-demo search-reindex check-i18n

infra:
	@if [ -n "$(ENV_FILE)" ]; then \
		docker compose --env-file "$(ENV_FILE)" -f compose.local.yml up -d; \
	else \
		docker compose -f compose.local.yml up -d; \
	fi

infra-down:
	@if [ -n "$(ENV_FILE)" ]; then \
		docker compose --env-file "$(ENV_FILE)" -f compose.local.yml down; \
	else \
		docker compose -f compose.local.yml down; \
	fi

infra-logs:
	docker compose -f compose.local.yml logs -f

infra-ps:
	docker compose -f compose.local.yml ps

migrate-up:
	@$(load_env) $(MAKE) -C backend migrate-up

backend-dev:
	@$(load_env) $(MAKE) -C backend dev

frontend-dev:
	@$(load_env) \
	cd frontend && \
	if [ ! -d node_modules ]; then pnpm install; fi && \
	pnpm dev

# Live editing of texts (TMS-37); idle without COLLAB_SECRET.
collab-dev:
	@$(load_env) \
	cd frontend && \
	if [ ! -d node_modules ]; then pnpm install; fi && \
	pnpm collab:dev

# Host ports bound by air + Next.js. Leaves Docker-mapped infra ports alone.
free-dev-ports:
	@$(load_env) \
	free_listen_port() { \
		local port="$$1"; \
		if ! command -v lsof >/dev/null 2>&1; then \
			echo "lsof not found; skip :$$port"; \
			return 0; \
		fi; \
		local attempt pids pid comm ppid pcomm sig; \
		for attempt in 1 2; do \
			pids=$$(lsof -nP -iTCP:"$$port" -sTCP:LISTEN -t 2>/dev/null | sort -u); \
			if [ -z "$$pids" ]; then \
				if [ "$$attempt" -eq 1 ]; then echo ":$$port is free"; fi; \
				break; \
			fi; \
			for pid in $$pids; do \
				comm=$$(ps -o comm= -p "$$pid" 2>/dev/null | tr -d '[:space:]'); \
				case "$$comm" in \
					*docker*|*com.docker*|dockerd) echo "skipping docker on :$$port (pid $$pid)"; continue ;; \
				esac; \
				ppid=$$(ps -o ppid= -p "$$pid" 2>/dev/null | tr -d '[:space:]'); \
				pcomm=$$(ps -o comm= -p "$$ppid" 2>/dev/null | tr -d '[:space:]'); \
				sig="-TERM"; \
				if [ "$$attempt" -eq 2 ]; then sig="-KILL"; fi; \
				echo "freeing :$$port pid $$pid ($$comm) $$sig"; \
				case "$$pcomm" in \
					*air*|*next*|*node*|*pnpm*|*npm*) kill "$$sig" "$$ppid" 2>/dev/null || true ;; \
				esac; \
				kill "$$sig" "$$pid" 2>/dev/null || true; \
			done; \
			sleep 0.4; \
		done; \
	}; \
	http_addr="$${APP_HTTP_ADDR:-:8080}"; \
	backend_port="$${http_addr##*:}"; \
	frontend_port="$${PORT:-$(FRONTEND_PORT)}"; \
	echo "Checking host ports $$backend_port (api) and $$frontend_port (frontend)..."; \
	free_listen_port "$$backend_port"; \
	free_listen_port "$$frontend_port"

# Infra in Docker; backend (air) + frontend (pnpm) on the host. No app image builds.
local-dev: infra
	@echo "Waiting for postgres..."
	@for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do \
		docker compose -f compose.local.yml exec -T postgres pg_isready -U $${DB_USER:-app} -d $${DB_NAME:-app} >/dev/null 2>&1 && break; \
		sleep 1; \
	done
	@$(load_env) $(MAKE) -C backend migrate-up || true
	@$(MAKE) free-dev-ports
	@echo "Starting backend (air) + frontend (pnpm) + live editing — Ctrl+C stops all"
	@trap 'kill 0' INT TERM; \
	$(MAKE) backend-dev & \
	$(MAKE) frontend-dev & \
	$(MAKE) collab-dev & \
	wait

prod-config:
	docker compose --env-file $(PROD_ENV_FILE) -f compose.prod.yml config

prod-up:
	IMAGE_PULL_POLICY=missing docker compose --env-file $(PROD_ENV_FILE) -f compose.prod.yml -f compose.build.yml up -d --build

prod-down:
	docker compose --env-file $(PROD_ENV_FILE) -f compose.prod.yml down

tools:
	@echo "docker:  $$(docker version --format '{{.Server.Version}}' 2>&1)"
	@echo "compose: $$(docker compose version 2>&1)"
	@echo "env:     $(ENV_FILE)"
	@$(MAKE) -C backend tools

# Bootstrap platform super_admin (loads root .env). Override: SA_EMAIL SA_PASSWORD SA_NAME SA_SURNAME
SA_EMAIL    ?= admin@example.com
SA_PASSWORD ?= Password1
SA_NAME     ?= Platform
SA_SURNAME  ?= Admin

create-super-admin:
	@$(load_env) $(MAKE) -C backend create-super-admin \
		SA_EMAIL="$(SA_EMAIL)" \
		SA_PASSWORD="$(SA_PASSWORD)" \
		SA_NAME="$(SA_NAME)" \
		SA_SURNAME="$(SA_SURNAME)"

seed-demo:
	@$(load_env) $(MAKE) -C backend seed-demo ARGS="$(ARGS)"

search-reindex:
	@$(load_env) $(MAKE) -C backend search-reindex ARGS="$(ARGS)"

check-i18n:
	node scripts/check-i18n.mjs

.PHONY: sdks sdks-check guide-examples guide-examples-check
sdks:
	cd sdks && pnpm install --frozen-lockfile && pnpm generate

# Generated SDK files, guide pages and the public text check (no CF-<n>
# references, English mirrored Markdown; sdks/scripts/public-text.mjs) are current.
sdks-check:
	cd sdks && pnpm install --frozen-lockfile && pnpm check && node examples/run.mjs --check && node examples/sync-docs.mjs --check

# Integration guide samples (sdks/examples, not mirrored): compiled, type-checked and run.
# Runnable example apps live in ClickSolveMainTR/clickfix-examples.
# Without CLICKFIX_BASE_URL a stub API stands in; set it (plus the keys in
# sdks/examples/README.md) to run them against a local backend.
guide-examples:
	cd sdks && pnpm install --frozen-lockfile && pnpm build && node examples/run.mjs

guide-examples-check:
	cd sdks && pnpm install --frozen-lockfile && pnpm build && node examples/run.mjs --check && node examples/sync-docs.mjs --check

# Masaüstü uygulamaları (desktop/, CF-232). Ön koşullar: desktop/README.md.
.PHONY: desktop-dev-agent desktop-dev-support desktop-check
desktop-dev-agent:
	cd desktop && pnpm install && pnpm dev:agent

desktop-dev-support:
	cd desktop && pnpm install && pnpm dev:support

# CI'daki desktop işiyle aynı betik. DESKTOP_TAURI_BUILD=1 ile tauri build --no-bundle da çalışır.
desktop-check:
	desktop/scripts/check.sh
