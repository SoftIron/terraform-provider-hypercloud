BINARY      := terraform-provider-hypercloud
VERSION     ?= dev
OS_ARCH     := $(shell go env GOOS)_$(shell go env GOARCH)
# Local plugin mirror layout: <host>/<namespace>/<type>/<version>/<os_arch>
HOSTNAME    := registry.terraform.io
NAMESPACE   := softiron
NAME        := hypercloud
PLUGIN_DIR  := $(HOME)/.terraform.d/plugins/$(HOSTNAME)/$(NAMESPACE)/$(NAME)/$(VERSION)/$(OS_ARCH)
EXPORT_DIR  := dist/public-export

.PHONY: default build test test-unit test-mock verify security fmt fmt-check vet docs docs-check \
        validate-examples export-public check-public-export production-readiness \
        testacc testacc-destructive cleanup-acc destructive-readiness \
        destructive-cleanup-dry-run destructive-cleanup install-local clean tidy

default: build

## build: compile the provider binary
build:
	go build -ldflags="-X main.version=$(VERSION)" -o $(BINARY) .

## test: run all unit + mock tests (no real cluster needed)
test:
	go test ./... -count=1

## test-unit: run provider-layer unit tests (schemas, plan helpers, models)
test-unit:
	go test ./internal/provider/... -count=1

## test-mock: run API-client tests against the local mock (httptest) server
test-mock:
	go test ./internal/client/... -count=1

## fmt: format Go and Terraform example files
fmt:
	gofmt -s -w .
	@command -v terraform >/dev/null 2>&1 && terraform fmt -recursive ./examples || echo "terraform not found; skipping terraform fmt"

## fmt-check: fail if any Go file is not gofmt-ed
fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed on:"; echo "$$out"; exit 1; fi

## vet: run go vet
vet:
	go vet ./...

## verify: run fast local validation that should pass before every PR
verify: fmt-check vet test
	@command -v terraform >/dev/null 2>&1 && terraform fmt -check -recursive ./examples || echo "terraform not found; skipping terraform fmt check"

## security: run local security scanners when installed
security:
	@command -v gosec >/dev/null 2>&1 && gosec -quiet ./... || echo "gosec not found; skipping"
	@command -v govulncheck >/dev/null 2>&1 && govulncheck ./... || echo "govulncheck not found; skipping"
	@command -v gitleaks >/dev/null 2>&1 && gitleaks detect --source . --redact --no-git || echo "gitleaks not found; skipping"
	go mod verify

## docs: generate provider documentation with tfplugindocs (uses templates/)
docs:
	go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@latest generate --provider-name hypercloud

## docs-check: fail if generated docs are out of date (works in any tree state)
docs-check:
	@rm -rf .docs-check && cp -R docs .docs-check
	@$(MAKE) docs >/dev/null
	@if diff -r .docs-check docs >/dev/null 2>&1; then \
		rm -rf .docs-check; echo "docs are up to date"; \
	else \
		diff -r .docs-check docs | head -40; rm -rf .docs-check; \
		echo "docs are stale: run 'make docs' and commit the result"; exit 1; \
	fi

## validate-examples: terraform fmt + validate every example against the locally built provider
validate-examples: build
	scripts/validate-examples.sh

## export-public: build the public-safe export tree in $(EXPORT_DIR)
export-public:
	@test -x scripts/export-public.sh || { echo "internal-only target: export tooling is not present in this tree"; exit 1; }
	scripts/export-public.sh $(EXPORT_DIR)

## check-public-export: leak-check the public export tree
check-public-export:
	@test -x scripts/check-public-export.sh || { echo "internal-only target: export tooling is not present in this tree"; exit 1; }
	scripts/check-public-export.sh $(EXPORT_DIR)

## production-readiness: run every public-safe release gate. Never runs
## destructive tests or touches a real cluster.
production-readiness:
	@set -e; \
	echo "==> gofmt check";        $(MAKE) fmt-check; \
	echo "==> go vet";             $(MAKE) vet; \
	echo "==> unit + mock tests";  $(MAKE) test; \
	echo "==> provider build";     $(MAKE) build; \
	echo "==> docs generation";    $(MAKE) docs-check; \
	echo "==> example validation"; $(MAKE) validate-examples; \
	echo "==> security scanners";  $(MAKE) security; \
	if [ -x scripts/export-public.sh ]; then \
		echo "==> public export";      $(MAKE) export-public; \
		echo "==> export leak check";  $(MAKE) check-public-export; \
	fi; \
	echo ""; echo "production-readiness: all public-safe gates passed."

# ---------------------------------------------------------------------------
# Internal-only targets. These depend on softiron-internal/, which is absent
# from the public export; they fail with a clear message there.
# ---------------------------------------------------------------------------

## testacc: run read-only acceptance tests (requires a lab cluster; see docs)
testacc:
	TF_ACC=1 HYPERCLOUD_ACC=1 go test ./internal/provider/ -v -count=1 -run 'TestAcc' -timeout 30m

## testacc-destructive: run destructive acceptance tests (internal-only)
testacc-destructive:
	@test -d softiron-internal/acceptance || { echo "internal-only target: softiron-internal/ is not present in this tree"; exit 1; }
	TF_ACC=1 HYPERCLOUD_ACC=1 HYPERCLOUD_ACC_DESTRUCTIVE=1 go test ./softiron-internal/acceptance/ -v -count=1 -run 'TestAcc' -timeout 120m

## cleanup-acc: dry-run cleanup of orphaned acceptance resources (internal-only)
cleanup-acc:
	@test -x softiron-internal/scripts/cleanup-destructive-tests.sh || { echo "internal-only target: softiron-internal/ is not present in this tree"; exit 1; }
	softiron-internal/scripts/cleanup-destructive-tests.sh --dry-run

## destructive-readiness: validate internal readiness assets without touching HyperCloud
destructive-readiness: test
	@test -d softiron-internal || { echo "internal-only target: softiron-internal/ is not present in this tree"; exit 1; }
	test -f softiron-internal/docs/destructive-test-readiness.md
	test -f softiron-internal/docs/destructive-test-lab-inputs.md
	test -f softiron-internal/docs/destructive-test-resource-shapes.md
	test -f softiron-internal/docs/destructive-test-ordering.md
	test -f softiron-internal/docs/destructive-test-exclusions.md
	test -f softiron-internal/docs/destructive-test-rehearsal.md
	test -f softiron-internal/docs/destructive-test-blockers.md
	test -f softiron-internal/docs/destructive-test-provider-readiness-audit.md
	test -f softiron-internal/env/destructive-tests.env.example
	test -f softiron-internal/fixtures/destructive-resource-shapes.example.yaml
	test -x softiron-internal/scripts/cleanup-destructive-tests.sh
	HYPERCLOUD_TEST_RESOURCE_PREFIX=tf-acc-readiness softiron-internal/scripts/cleanup-destructive-tests.sh --check-safety
	@echo "Remaining blockers:"
	@sed -n '/^## Current Blockers/,$$p' softiron-internal/docs/destructive-test-blockers.md

## destructive-cleanup-dry-run: discover matching internal destructive-test resources without deleting
destructive-cleanup-dry-run: cleanup-acc

## destructive-cleanup: delete matching internal destructive-test resources after explicit confirmation
destructive-cleanup:
	@test -x softiron-internal/scripts/cleanup-destructive-tests.sh || { echo "internal-only target: softiron-internal/ is not present in this tree"; exit 1; }
	softiron-internal/scripts/cleanup-destructive-tests.sh --delete --confirm-delete

## install-local: build and install into the local Terraform plugin mirror
install-local: build
	mkdir -p "$(PLUGIN_DIR)"
	cp $(BINARY) "$(PLUGIN_DIR)/$(BINARY)_v$(VERSION)"
	@echo "Installed to $(PLUGIN_DIR)"

## tidy: tidy go modules
tidy:
	go mod tidy

## clean: remove build artifacts
clean:
	rm -f $(BINARY)
	rm -rf dist bin
