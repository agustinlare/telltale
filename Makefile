IMAGE   ?= ghcr.io/agustinlare/telltale
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
CHART   := charts/telltale
GOLANGCI_LINT_VERSION ?= v2.5.0

.PHONY: help fmt vet lint test cover build run docker-build docker-lint helm-lint helm-test helm-template certs ci clean

help: ## Show targets
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

fmt: ## Format code
	gofmt -w cmd internal

vet: ## go vet
	go vet ./...

lint: ## golangci-lint (pinned version via go run)
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run

test: ## Unit and HTTP integration tests with the race detector
	go test -race -count=1 -coverpkg=./internal/... -coverprofile=coverage.out ./...

cover: test ## Coverage summary
	go tool cover -func=coverage.out | tail -1

build: ## Build bin/telltale
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/telltale ./cmd/telltale

run: build ## Run locally over plain HTTP (TLS_DISABLED) with a generic webhook
	TLS_DISABLED=true LOG_FORMAT=text LISTEN_ADDR=127.0.0.1:8443 \
	TRANSPORT_TYPE=webhook WEBHOOK_URL=$${WEBHOOK_URL:-http://127.0.0.1:9/} ./bin/telltale

docker-build: ## Build the container image
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) .

docker-lint: ## Lint the Dockerfile with hadolint
	docker run --rm -i hadolint/hadolint < Dockerfile

helm-lint: ## helm lint with every CI values file
	@for f in $(CHART)/ci/*-values.yaml; do helm lint --strict $(CHART) -f $$f || exit 1; done

helm-test: ## helm-unittest (Helm 4: helm plugin install --verify=false https://github.com/helm-unittest/helm-unittest)
	helm unittest $(CHART)

helm-template: ## Render manifests (plain YAML alternative to helm install)
	helm template telltale $(CHART) -n telltale -f $(CHART)/ci/mail-values.yaml

certs: ## Dev-only self-signed certs for tls.mode=manual
	hack/generate-certs.sh

ci: vet lint test build helm-lint helm-test ## Everything CI runs, except the image build

clean:
	rm -rf bin coverage.out
