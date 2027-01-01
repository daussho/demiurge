CGO_ENABLED ?= 0
export CGO_ENABLED
BUN ?= bun
GO ?= go

LLAMA_CPP_DIR ?= $(HOME)/.local/opt/llama.cpp
LLAMA_MODEL ?= $(HOME)/.local/share/demiurge/models/Qwen3-4B-Q4_K_M.gguf
LLAMA_PORT ?= 8081
LLAMA_GPU_LAYERS ?= 99
LLAMA_CTX_SIZE ?= 4096

.PHONY: build web run run-llamacpp test coverage

build: web
	$(GO) build -o demiurge ./cmd/demiurge

web:
	$(BUN) install --cwd web --frozen-lockfile
	cd web && $(BUN) run --bun build

run: build
	./demiurge serve

run-llamacpp:
	test -x "$(LLAMA_CPP_DIR)/build/bin/llama-server" || (echo "llama-server not found under $(LLAMA_CPP_DIR)" >&2; exit 1)
	test -f "$(LLAMA_MODEL)" || (echo "model not found: $(LLAMA_MODEL)" >&2; exit 1)
	LD_LIBRARY_PATH="$(LLAMA_CPP_DIR)/build/bin$${LD_LIBRARY_PATH:+:$${LD_LIBRARY_PATH}}" \
		"$(LLAMA_CPP_DIR)/build/bin/llama-server" \
		--model "$(LLAMA_MODEL)" \
		--host 127.0.0.1 \
		--port "$(LLAMA_PORT)" \
		--n-gpu-layers "$(LLAMA_GPU_LAYERS)" \
		--ctx-size "$(LLAMA_CTX_SIZE)"

test:
	$(GO) test ./...

coverage:
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out
	@$(GO) tool cover -func=coverage.out | awk '/^total:/ { ok = 1; if ($$NF + 0 <= 50) exit 1 } END { if (!ok) exit 1 }'
