.DEFAULT_GOAL := help

VERSION := $(shell cat VERSION)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)

.PHONY: help
help: ## Affiche cette aide
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

.PHONY: up
up: ## Demarre Postgres + Redis pour le developpement
	docker compose -f docker-compose.dev.yml up -d

.PHONY: down
down: ## Arrete Postgres + Redis
	docker compose -f docker-compose.dev.yml down

.PHONY: dev-api
dev-api: ## API sur :8080, rechargement a chaud
	$(MAKE) -C api dev

.PHONY: dev-web
dev-web: ## Front sur :5173, proxy /api vers :8080
	cd web && npm run dev

.PHONY: create-admin
create-admin: ## Cree un compte admin en local, en interactif
	$(MAKE) -C api create-admin

.PHONY: check
check: ## Verification complete des deux cotes
	scripts/roadmap.sh --check
	$(MAKE) -C api check
	cd web && npm run check
	cd e2e && npm run check

# Parcours de bout en bout, contre l'image de production (docker-compose.e2e.yml).
# Valeurs de test, reprises dans e2e/support/env.ts : changer l'une, c'est
# changer l'autre.
E2E_COMPOSE        := docker compose -f docker-compose.e2e.yml
E2E_ADMIN_EMAIL    := admin@e2e.example.test
E2E_ADMIN_PASSWORD := mot-de-passe-e2e-factice

.PHONY: e2e
e2e: ## Parcours de bout en bout : pile neuve, parcours, puis arret de la pile
	@status=0; { $(MAKE) e2e-up && (cd e2e && npm test); } \
		|| { status=$$?; $(E2E_COMPOSE) logs --no-color --tail=200 server; }; \
		$(MAKE) e2e-down; exit $$status

.PHONY: e2e-up
e2e-up: ## Pile e2e neuve sur :8090 : image construite depuis les sources, base vide, compte admin
	$(E2E_COMPOSE) down -v --remove-orphans
	$(E2E_COMPOSE) up -d --wait $(if $(E2E_NO_BUILD),,--build)
	$(E2E_COMPOSE) exec -T -e SEED_PASSWORD=$(E2E_ADMIN_PASSWORD) server \
		seed -email=$(E2E_ADMIN_EMAIL) -firstname=Ada -lastname=Admin -role=admin

.PHONY: e2e-down
e2e-down: ## Arrete la pile e2e et efface ses donnees
	$(E2E_COMPOSE) down -v --remove-orphans

.PHONY: docker-build
docker-build: ## Construit l'image de production (tests inclus)
	docker build --build-arg SOURCE_COMMIT=$(COMMIT) -t piilot-app:$(VERSION) .

.PHONY: release
release: ## Publie une version : make release V=patch|minor|major|X.Y.Z [ARGS=--dry-run]
	@test -n "$(V)" || (echo "usage: make release V=patch|minor|major|X.Y.Z [ARGS=--dry-run]" && exit 1)
	scripts/release.sh $(V) $(ARGS)

.PHONY: roadmap
roadmap: ## Recalcule le statut des releases (ROADMAP.md et README) depuis VERSION
	scripts/roadmap.sh
