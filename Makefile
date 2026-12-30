IMAGE ?= ghcr.io/ainsel-project/ainsel-plugin-github

.PHONY: test lint ui build image chart-lint docs-check run

## test: run the Go tests and the UI tests
test:
	go test ./...
	pnpm -C ui test

## lint: run the Go and UI static checks
lint:
	golangci-lint run ./...
	pnpm -C ui typecheck
	pnpm -C ui lint
	pnpm -C ui format:check

## ui: install UI dependencies and build the bundle
ui:
	pnpm -C ui install --frozen-lockfile && pnpm -C ui build

## build: build the plugin binary (needs the UI bundle embedded)
build: ui
	go build -o bin/plugin ./cmd/plugin

## image: build the container image
image:
	docker build -t $(IMAGE):dev .

## chart-lint: lint the Helm chart and check its render tests
chart-lint:
	bash chart/tests/render_test.sh

## docs-check: check the docs' version statements against ainsel-plugin.json
docs-check:
	bash scripts/check-docs-versions.sh

## run: run the plugin locally
run:
	go run ./cmd/plugin
