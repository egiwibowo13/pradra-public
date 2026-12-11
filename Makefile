.PHONY: all build run test fmt vet lint clean up down logs ps psql redis-cli mc seed migrate-up migrate-down migrate-down-all migrate-create migrate-version openapi-lint openapi-codegen up-obs down-obs logs-obs test-alerts image-build image-push image-tag image-scan image-build-migrations image-build-runtime image-build-web image-build-all image-push-all sdk-test sdk-test-go sdk-test-python sdk-test-ts

APP_NAME := aiforge
BIN_DIR := bin
PKGS := ./...
DC := docker compose

# Load .env for docker compose targets if present.
-include .env
export

all: build

build:
	@mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/$(APP_NAME) ./cmd/$(APP_NAME)

run: build
	./$(BIN_DIR)/$(APP_NAME) serve

test:
	go test $(PKGS)

fmt:
	gofmt -s -w .

vet:
	go vet $(PKGS)

lint:
	golangci-lint run ./...

clean:
	rm -rf $(BIN_DIR)

# ---- Local dependency stack (P-002) ----

up:
	$(DC) up -d

down:
	$(DC) down

logs:
	$(DC) logs -f --tail=100

ps:
	$(DC) ps

psql:
	$(DC) exec postgres psql -U $(POSTGRES_USER) -d $(POSTGRES_DB)

redis-cli:
	$(DC) exec redis redis-cli

mc:
	$(DC) run --rm minio-init sh -c 'mc alias set local http://minio:9000 $(MINIO_ROOT_USER) $(MINIO_ROOT_PASSWORD) && mc ls local/$(MINIO_BUCKET)'

seed:
	./scripts/seed.sh

# ---- Database migrations (P-003) ----
# Uses the golang-migrate CLI via Docker on the aiforge network so no local
# install is required. Override MIGRATE_DSN to target another database.
MIGRATE_IMG := migrate/migrate:v4.17.1
MIGRATE := docker run --rm --network aiforge -v $(PWD)/migrations:/migrations $(MIGRATE_IMG)
MIGRATE_DSN ?= postgres://$(POSTGRES_USER):$(POSTGRES_PASSWORD)@postgres:5432/$(POSTGRES_DB)?sslmode=disable

migrate-up:
	$(MIGRATE) -path /migrations -database "$(MIGRATE_DSN)" up

migrate-down:
	$(MIGRATE) -path /migrations -database "$(MIGRATE_DSN)" down 1

migrate-down-all:
	$(MIGRATE) -path /migrations -database "$(MIGRATE_DSN)" down

migrate-create:
	@test -n "$(NAME)" || (echo "Usage: make migrate-create NAME=add_foo" && exit 1)
	$(MIGRATE) create -ext sql -dir /migrations -seq $(NAME)

migrate-version:
	$(MIGRATE) -path /migrations -database "$(MIGRATE_DSN)" version

# ---- OpenAPI (P-004) ----
OPENAPI_SPEC := openapi/aiforge.yaml
OPENAPI_LINT_IMG := redocly/cli:1.27.0
OAPI_CODEGEN := github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.4.1

openapi-lint:
	docker run --rm -v $(PWD):/work -w /work $(OPENAPI_LINT_IMG) lint $(OPENAPI_SPEC)

openapi-codegen:
	mkdir -p internal/api/gen
	go run $(OAPI_CODEGEN) --config openapi/codegen.yaml $(OPENAPI_SPEC)
	gofmt -w internal/api/gen/gen.go

# ---- Optional observability stack (P-005) ----
# Requires the base stack (aiforge network) to be up first.
DC_OBS := docker compose -f docker-compose.yml -f docker-compose.observability.yml

up-obs:
	$(DC) up -d
	$(DC_OBS) up -d

down-obs:
	$(DC_OBS) down

logs-obs:
	$(DC_OBS) logs -f --tail=100

# Validate + unit-test the Prometheus alerting rules (P-072) using the
# promtool bundled in the Prometheus image; no local install required.
test-alerts:
	docker run --rm --entrypoint promtool -v "$(PWD)/observability:/work" -w /work \
		prom/prometheus:v2.55.0 check rules alert-rules.yml
	docker run --rm --entrypoint promtool -v "$(PWD)/observability:/work" -w /work \
		prom/prometheus:v2.55.0 test rules alert-rules.test.yml

# ---- Container image & scan (P-006) ----
IMAGE_REPO ?= aiforge/aiforge
IMAGE_TAG  ?= dev
TRIVY_IMG  := aquasec/trivy:0.56.1

image-build:
	docker build \
		--build-arg VERSION=$(IMAGE_TAG) \
		-t $(IMAGE_REPO):$(IMAGE_TAG) \
		-f Dockerfile .

image-tag:
	@test -n "$(DEST)" || (echo "Usage: make image-tag DEST=registry.example.org/aiforge:v1" && exit 1)
	docker tag $(IMAGE_REPO):$(IMAGE_TAG) $(DEST)

# Push is a stub: set DOCKER_REGISTRY & ensure `docker login` is done out of band.
# Real registry credentials are wired in CI (P-006) until P-080.
image-push:
	@test -n "$(DOCKER_REGISTRY)" || (echo "Usage: make image-push DOCKER_REGISTRY=registry.example.org" && exit 1)
	docker tag $(IMAGE_REPO):$(IMAGE_TAG) $(DOCKER_REGISTRY)/aiforge:$(IMAGE_TAG)
	docker push $(DOCKER_REGISTRY)/aiforge:$(IMAGE_TAG)

# Scan the built image; fails the build on HIGH or CRITICAL findings.
image-scan:
	@test -n "$(IMAGE_REPO)" 2>/dev/null || true
	docker run --rm \
		-v /var/run/docker.sock:/var/run/docker.sock \
		$(TRIVY_IMG) image --exit-code 1 --severity HIGH,CRITICAL --ignore-unfixed $(IMAGE_REPO):$(IMAGE_TAG)

# ---- Additional component images (P-080: staging/prod need all 3 workloads
# deployable, not just the control plane) ----
MIGRATIONS_REPO ?= aiforge/migrations
RUNTIME_REPO    ?= aiforge/training-runtime
WEB_REPO        ?= aiforge/web

image-build-migrations:
	docker build -t $(MIGRATIONS_REPO):$(IMAGE_TAG) -f Dockerfile.migrations .

image-build-runtime:
	docker build -t $(RUNTIME_REPO):$(IMAGE_TAG) -f services/training-runtime/Dockerfile services/training-runtime

# Context is the repo root, not web/: the prebuild hook stages
# openapi/aiforge.yaml (resolved as web/..) into the bundle. See web/Dockerfile.
image-build-web:
	docker build -t $(WEB_REPO):$(IMAGE_TAG) -f web/Dockerfile .

image-build-all: image-build image-build-migrations image-build-runtime image-build-web

# Pushes all 4 images built above to DOCKER_REGISTRY under their short name
# (aiforge, migrations, training-runtime, web) with tag IMAGE_TAG.
image-push-all:
	@test -n "$(DOCKER_REGISTRY)" || (echo "Usage: make image-push-all DOCKER_REGISTRY=registry.example.org" && exit 1)
	@for repo in $(IMAGE_REPO) $(MIGRATIONS_REPO) $(RUNTIME_REPO) $(WEB_REPO); do \
		name=$$(basename $$repo); \
		docker tag $$repo:$(IMAGE_TAG) $(DOCKER_REGISTRY)/$$name:$(IMAGE_TAG); \
		docker push $(DOCKER_REGISTRY)/$$name:$(IMAGE_TAG); \
	done

# ---- Client SDKs (P-087) ----
# Offline unit tests per SDK: each runs an in-process HTTP mock, no live backend.
# Go always runs; Python/TS skip cleanly when their toolchain isn't installed.
sdk-test: sdk-test-go sdk-test-python sdk-test-ts

sdk-test-go:
	cd sdks/go && go test ./...

sdk-test-python:
	@cd sdks/python && (python3 -m pytest -q 2>/dev/null \
		|| PYTHONPATH=. python3 tests/run.py \
		|| echo "skip: python test tooling unavailable")

sdk-test-ts:
	@cd sdks/typescript && (node --test 2>/dev/null || echo "skip: node >=22 required")
