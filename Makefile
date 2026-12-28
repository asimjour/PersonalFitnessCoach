export PATH := /usr/local/go/bin:$(HOME)/go/bin:$(PATH)

DATABASE_URL ?= postgres://spotter:spotter@localhost:5432/spotter?sslmode=disable
TEST_DATABASE_URL ?= postgres://spotter:spotter@localhost:5432/postgres?sslmode=disable
SPOTTER_VERSION ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
SPOTTER_ADMIN_EMAILS ?= admin@example.com
TICK_SECRET ?= local-tick-secret
PUBLIC_URL ?= http://localhost:5173

.PHONY: db-up db-down run sqlc openapi-sync openapi-check test scenarios lint fmt-check check seed ai-smoke web-dev web-check web-e2e

db-up:
	docker compose up -d --wait

db-down:
	docker compose down

run:
	cd server && \
	DATABASE_URL="$(DATABASE_URL)" \
	SPOTTER_ENV=local \
	SPOTTER_VERSION="$(SPOTTER_VERSION)" \
	SPOTTER_DEV_AUTH=1 \
	SPOTTER_CONTROLLABLE_CLOCK=1 \
	SPOTTER_ADMIN_EMAILS="$(SPOTTER_ADMIN_EMAILS)" \
	TICK_SECRET="$(TICK_SECRET)" \
	PUBLIC_URL="$(PUBLIC_URL)" \
	go run ./cmd/api

sqlc:
	cd server/internal/db && sqlc generate

openapi-sync:
	cp api/openapi.yaml server/internal/httpapi/openapi_embed.yaml

openapi-check:
	@diff -u api/openapi.yaml server/internal/httpapi/openapi_embed.yaml || (echo "ERROR: server/internal/httpapi/openapi_embed.yaml differs from api/openapi.yaml; run 'make openapi-sync'" >&2; exit 1)

fmt-check:
	@unformatted=$$(gofmt -l server); \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

lint: fmt-check openapi-check
	cd server && go vet ./...
	cd server && staticcheck ./...

test:
	cd server && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race -count=1 -p 1 $$(go list ./... | grep -v '/scenarios$$')

scenarios:
	cd server && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race -count=1 -p 1 ./scenarios/...

check: lint test scenarios

seed:
	cd server && go run ./cmd/spotter seed-demo --api http://localhost:8080

ai-smoke:
	cd server && go run ./cmd/aismoke

web-dev:
	cd web && npm run dev

web-check:
	cd web && npm run typecheck && npm run lint && npm run format:check && npm test && VITE_AUTH_MODE=firebase npm run build

web-e2e:
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" \
	SPOTTER_ADMIN_EMAILS="$(SPOTTER_ADMIN_EMAILS)" \
	TICK_SECRET="$(TICK_SECRET)" \
	bash web/e2e/run-e2e.sh
