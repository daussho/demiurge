# Demiurge

Demiurge is a local-first task board for tracking work alongside OpenCode
sessions. Tasks and their lifecycle stay user-owned; OpenCode owns execution and
conversation. The board observes sessions and can optionally classify recent
turns to surface **Need Action** or **Need Review**. Model results never complete
or otherwise change a task.

> **Early development:** interfaces and configuration may change. The project
> currently targets macOS and Linux (`arm64` and `amd64`); development and
> automated checks are primarily run on Linux.

## Features

- Workspaces, projects, tasks, explicit lifecycle controls, and an activity log.
- Bind one or more OpenCode sessions to a task; view runtime and pending input.
- Refresh-safe board selection with browser Back/Forward support.
- Optional typed-decision or OpenAI-compatible LLM evaluation of at most the
  three most recent completed turns.
- Toast and short sound notification when an observed session moves from
  **Running** to **Idle** or **Error**. Sound playback requires a prior browser
  interaction because of autoplay restrictions.
- Local SQLite storage and a Go daemon serving the embedded React UI and API.
- A restricted CLI for agents to read tasks, capture work, edit task metadata,
  and explicitly bind sessions.

Only the OpenCode harness is currently implemented. Session monitoring and
decision evaluation are advisory; users remain responsible for task lifecycle.

## Requirements

- Go version specified in [`go.mod`](go.mod) (currently Go 1.27).
- Bun for building the web UI.
- OpenCode for session features. Demiurge can start `opencode serve` when the
  configured port is free, or connect to an existing server.
- Optional: a local or hosted decision model. Decision evaluation is disabled
  by default.

## Quick start

Install the latest published release on Linux or macOS (`amd64`/`arm64`):

```sh
curl -fsSL https://github.com/daussho/demiurge/releases/latest/download/install.sh | sh
```

The installer puts `demiurge` in `~/.local/bin` by default. Set
`DEMIURGE_INSTALL_DIR` to choose another directory. Ensure the install
directory is on `PATH`, then start the daemon with `demiurge serve`. Releases
are created automatically after a successful CI run on `main`.
Release tags use `vYYYYMMDD.0.N` (for example, `v20270101.0.1`); the final
number increments for each release on the same UTC date.

To update an installed release later:

```sh
demiurge update
```

The updater verifies the release archive against its SHA-256 checksum and
replaces the installed executable. Restart any running daemon to use the new
version. Source builds report `dev`; use this command with a release-installed
binary.

### Build from source

```sh
git clone https://github.com/daussho/demiurge.git
cd demiurge
make build
./demiurge serve
```

The daemon listens on `127.0.0.1:7890`. In another terminal, open the UI:

```sh
./demiurge ui
```

`make run` builds the UI and binary, then starts the daemon in the foreground.
Press `Ctrl+C` to stop it.

The first start creates `~/.demiurge/config.yaml` and `~/.demiurge/demiurge.db`.
Set `DEMI_HOME` to use a different data directory.

## Configuration

OpenCode settings live under `opencode`:

```yaml
opencode:
  url: http://127.0.0.1:4096
  spawn_if_missing: true
```

Set `spawn_if_missing: false` to connect only to an existing server.
`DEMI_OPENCODE_URL` overrides `opencode.url`; `DEMI_OPENCODE_PASSWORD` supplies
the password for an existing OpenCode server. Restart Demiurge after changing
configuration.

### Decision models

Decision evaluation is opt-in. The provider setting selects an API/model
interface:

| `provider` | Interface | Example |
| --- | --- | --- |
| `ollaya` | Ollaya typed Decisions API | Local Ollaya service |
| `openrouter-decisions` | OpenRouter typed Decisions API (System 1) | TypeSafe Jev |
| `openai-compatible` | Chat Completions with JSON Schema | llama.cpp or OpenRouter chat models |

The old value `openrouter` is still accepted as an alias for
`openrouter-decisions`.

Example using llama.cpp at `127.0.0.1:8081`:

```yaml
decision:
  enabled: true
  provider: openai-compatible
  base_url: http://127.0.0.1:8081/v1
  model: local
  max_tokens: 1024
  thinking_mode: auto
  debounce_seconds: 60
```

For the default local llama.cpp paths, `make run-llamacpp` starts Qwen3-4B
Q4_K_M with Vulkan GPU offload on port 8081. Override the defaults if needed:

```sh
make run-llamacpp \
  LLAMA_CPP_DIR="$HOME/.local/opt/llama.cpp" \
  LLAMA_MODEL="$HOME/.local/share/demiurge/models/Qwen3-4B-Q4_K_M.gguf"
```

Example using OpenRouter's typed Decisions API:

```yaml
decision:
  enabled: true
  provider: openrouter-decisions
  model: typesafe/jev-1.16
  api_key_env: OPENROUTER_API_KEY
  debounce_seconds: 60
```

Export `OPENROUTER_API_KEY` in the daemon's environment; do not put secrets in
YAML. For OpenRouter's standard chat-completions API, use
`provider: openai-compatible`, `base_url: https://openrouter.ai/api/v1`, a
chat-capable model ID, and `api_key_env: OPENROUTER_API_KEY`.

When enabled, bounded task details and recent conversation excerpts are sent to
the configured provider. Hosted providers may incur cost. Confidence is
model-provided and is not calibrated. Incomplete or invalid structured
responses are rejected.

## CLI

Run `./demiurge help` for all commands. Common examples:

```sh
./demiurge workspace list
./demiurge task list --workspace 1
./demiurge task create --workspace 1 --title "Investigate issue"
./demiurge task update --id 42 --description "Agreed plan"
./demiurge harness list
```

Agent CLI commands require a running daemon and use an owner-only credential
stored under `DEMI_HOME` (default `~/.demiurge/agent-token`). The credential
does not authorize lifecycle changes or starting tasks. Do not share it.

## Development

```sh
make build
make test
go test -race ./...
make coverage
```

`make coverage` checks that aggregate Go statement coverage stays above 50%.
`make run-llamacpp` starts the optional local model server; it does not start the
Demiurge daemon.

For a sequential synthetic smoke test against an OpenAI-compatible model server:

```sh
python3 scripts/decision-smoke.py \
  --url http://127.0.0.1:8081/v1/chat/completions \
  --max-tokens 1024
```

The script tests synthetic happy paths and provider-error cases; it does not
send real task conversation data.

## API

The REST and UI event-stream API is rooted at `/api/v1`. The daemon binds to
loopback by default. See [`ARCHITECTURE.md`](ARCHITECTURE.md) for route
conventions and design boundaries.

## Project documents

- [Architecture and API map](ARCHITECTURE.md)
- [UI design reference](DESIGN.md)
- [Interactive terracotta preview](docs/demiurge-terracotta-preview.html)
- [Product requirements](docs/demiurge-v0.4.1-trd.html)
- [OpenCode integration notes](docs/opencode-v2-poc.md)

## License

Distributed under the [MIT License](LICENSE).
