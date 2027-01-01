CGO_ENABLED ?= 0
export CGO_ENABLED
BUN ?= bun
GO ?= go

.PHONY: build web run test coverage

build: web
	$(GO) build -o demiurge ./cmd/demiurge

web:
	$(BUN) install --cwd web --frozen-lockfile
	cd web && $(BUN) run --bun build

run: build
	./demiurge serve

test:
	$(GO) test ./...

coverage:
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out
	@$(GO) tool cover -func=coverage.out | awk '/^total:/ { ok = 1; if ($$NF + 0 <= 50) exit 1 } END { if (!ok) exit 1 }'
