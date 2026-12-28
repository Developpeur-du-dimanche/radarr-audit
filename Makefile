.PHONY: dev dev-api dev-web fake test lint build docker

BIN := bin/radarr-audit$(shell go env GOEXE)

dev: web/node_modules ## backend (configuré par l'environnement) + Vite avec proxy
	$(MAKE) -j2 dev-api dev-web

dev-api:
	go run ./cmd/radarr-audit

dev-web:
	npm --prefix web run dev

fake: ## faux Radarr : fixtures et téléchargements simulés
	go run ./cmd/fake-radarr

web/node_modules: web/package-lock.json
	npm --prefix web ci

test: web/node_modules
	go test -race ./...
	npm --prefix web test

lint: web/node_modules
	go vet ./...
	golangci-lint run
	npm --prefix web run check

build: web/node_modules ## frontend puis binaire
	npm --prefix web run build
	CGO_ENABLED=0 go build -trimpath -o $(BIN) ./cmd/radarr-audit

docker: ## image locale
	docker build -t radarr-audit:local .
