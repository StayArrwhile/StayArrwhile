# StayArrwhile — developer commands (see CONTRIBUTING.md).
# Needs: Go 1.26+, Node 22+, make, and (for `make docker`) Docker.
# Code generators and linters install into $(GOBIN) with `make tools`.

SHELL       := /bin/sh
GO          ?= go
NPM         ?= npm
GOBIN       ?= $(shell $(GO) env GOPATH)/bin
# The release this tree is heading for. The owner chose v0.1.0 as the first
# tag: a pre-release for real-world testing (1.0 comes after that). Builds
# report the tag, or `git describe` after it (v0.2.6-3-g1a2b3c4); before any
# tag exists, RELEASE (with -dirty for uncommitted changes).
RELEASE     := v0.4.5
VERSION     ?= $(shell git describe --tags --match 'v[0-9]*' --dirty 2>/dev/null || echo $(RELEASE)$(git diff --quiet HEAD -- 2>/dev/null || echo -dirty))
COMMIT      ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
# The image's apk upgrade runs again on every build (deploy/Dockerfile).
PACKAGES_AS_OF ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS     := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)
DEV_CONFIG  ?= .dev
IMAGE       ?= stayarrwhile:$(VERSION)
EXE         := $(if $(filter Windows_NT,$(OS)),.exe,)
BIN         := bin/stayarrwhile$(EXE)

SQLC_VERSION         ?= v1.31.1
OAPI_CODEGEN_VERSION ?= v2.8.2
GOLANGCI_VERSION     ?= v2.15.0
AIR_VERSION          ?= v1.67.4
# The release's security checks (field notes F27): Go modules, so the module
# checksum database pins each version's exact source.
GOVULNCHECK_VERSION  ?= v1.10.0
OSV_SCANNER_VERSION  ?= v2.7.1

.PHONY: help hooks test-tools ci preflight security security-tools media stress tools web-deps dev dev-api dev-web test test-go test-web e2e lint lint-go lint-web lint-docs gen gen-check build docker docker-multi soak seed clean

help: ## List targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*## "}{printf "  %-10s %s\n", $$1, $$2}'

tools: ## Install sqlc, oapi-codegen, golangci-lint and air
	CGO_ENABLED=0 $(GO) install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)
	CGO_ENABLED=0 $(GO) install github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@$(OAPI_CODEGEN_VERSION)
	CGO_ENABLED=0 $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)
	CGO_ENABLED=0 $(GO) install github.com/air-verse/air@$(AIR_VERSION)

security-tools: ## Install govulncheck and OSV-Scanner (F27; the CI image has them, and Trivy and hadolint)
	CGO_ENABLED=0 $(GO) install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	CGO_ENABLED=0 $(GO) install github.com/google/osv-scanner/v2/cmd/osv-scanner@$(OSV_SCANNER_VERSION)

security: ## F27's code checks (deploy/ci-security.sh; make ci runs them): govulncheck, OSV, npm audit, Trivy, hadolint, the web bundle
	sh deploy/ci-security.sh

web-deps:
	cd web && $(NPM) ci --no-fund --no-audit

hooks: ## Install the git hooks (F35): the commit standard (commit-msg), the owner's details (pre-push)
	git config core.hooksPath tools/githooks
	@echo "git hooks from tools/githooks: commit-msg (the commit standard), pre-push (the owner's details)"

dev: hooks ## Go API with live reload + Vite dev server (proxies /api)
	@echo "API on http://127.0.0.1:6262 · web on http://localhost:5173 (open this one)"
	$(MAKE) -j2 dev-api dev-web

dev-api:
	STAYARR_DEV=1 STAYARR_CONFIG=$(DEV_CONFIG) STAYARR_MEDIA=$(DEV_CONFIG)/media STAYARR_BIND=127.0.0.1 \
		$(GOBIN)/air -c tools/.air.toml

dev-web:
	cd web && $(NPM) run dev

test: test-go test-web test-tools ## go test ./... + vitest + the git hooks' and CI scripts' tests

test-tools:
	node --test --test-timeout=60000 tools/githooks tools/ci

test-go:
	$(GO) test ./...

test-web:
	cd web && $(NPM) test

e2e: build ## Playwright: setup flow, axe-core on every route, phone layout
	cd web && npx playwright test

preflight: ## Minutes, before a release rehearsal: gen-check, lint, unit tests, browser specs for what changed (v0.4.0)
	node tools/preflight.mjs $(PREFLIGHT_ARGS)

lint: lint-go lint-web lint-docs ## golangci-lint + eslint + tsc --noEmit + prettier --check + the docs' links, anchors and pictures

lint-go:
	$(GOBIN)/golangci-lint run ./...

lint-web:
	cd web && $(NPM) run lint

lint-docs:
	node tools/ci/docs-check.mjs

gen: ## sqlc + OpenAPI → Go server types and TS client
	$(GOBIN)/sqlc generate -f internal/db/sqlc.yaml
	$(GOBIN)/oapi-codegen -config internal/api/oapi-codegen.yaml internal/api/openapi.yaml
	cd web && $(NPM) run gen
	gofmt -w internal/db/gen internal/api/gen

gen-check: gen ## Fail if generated code is out of date (CI)
	git diff --exit-code -- internal/db/gen internal/api/gen web/src/api/schema.d.ts

build: ## Web build embedded into the Go binary (bin/stayarrwhile)
	cd web && $(NPM) run build
	CGO_ENABLED=0 $(GO) build -tags webembed -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/stayarrwhile
	@ls -l $(BIN)

ci: ## Run the full CI pipeline locally in Docker (no cloud; from a linked worktree too)
	node tools/ci/git-context.mjs -f deploy/ci.Dockerfile --progress=plain -t stayarrwhile-ci .

media: build ## README screenshots on the demo fixtures (docs/brand/readme/screens; every release)
	cd web && E2E_MEDIA="$(CURDIR)/docs/brand/readme/screens" npx playwright test

STRESS_CPUS ?= 4
STRESS_ARGS ?= -n 10 -load 4
stress: ## Run the Go tests many times under -race, shuffled, on a starved CPU (on demand; results in .stress/)
	docker build -f deploy/stress.Dockerfile -t stayarrwhile-stress .
	mkdir -p .stress
	docker run --rm --name stayarr-stress --cpus $(STRESS_CPUS) -v "$(CURDIR)/.stress:/out" stayarrwhile-stress $(STRESS_ARGS)

docker: ## Build the image
	docker build -f deploy/Dockerfile --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg PACKAGES_AS_OF=$(PACKAGES_AS_OF) -t $(IMAGE) -t stayarrwhile:latest .

docker-multi: ## Build the image for linux/amd64 and linux/arm64 (buildx; nothing is pushed)
	docker buildx build -f deploy/Dockerfile --platform linux/amd64,linux/arm64 --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg PACKAGES_AS_OF=$(PACKAGES_AS_OF) -t $(IMAGE) .

soak: ## Start the 7-day soak against the fakes (deploy/soak; see docs/phases/phase-9-polish.md)
	SOAK_IMAGE=$(IMAGE) docker compose -f deploy/soak/docker-compose.yml -p stayarr-soak up -d

seed: ## Load docs/design/fixtures data into the dev DB (SEED_OWNER_PASSWORD creates owner "owner")
	STAYARR_DEV=1 STAYARR_CONFIG=$(DEV_CONFIG) STAYARR_MEDIA=$(DEV_CONFIG)/media \
		$(GO) run ./cmd/stayarrwhile seed --fixtures testdata/fixtures/fixtures.json

clean:
	rm -rf bin internal/webui/dist web/storybook-static web/test-results web/playwright-report
