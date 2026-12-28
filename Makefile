.PHONY: dev fake test lint build

# Les cibles frontend arrivent en phase 3, `docker` en phase 5.

BIN := bin/radarr-audit$(shell go env GOEXE)

dev: ## backend, configuré par l'environnement
	go run ./cmd/radarr-audit

fake: ## faux Radarr en lecture seule, sur les fixtures
	go run ./cmd/fake-radarr

test:
	go test -race ./...

lint:
	go vet ./...
	golangci-lint run

build:
	CGO_ENABLED=0 go build -trimpath -o $(BIN) ./cmd/radarr-audit
