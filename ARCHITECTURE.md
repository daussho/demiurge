# Demiurge — MVP architecture

The MVP is a local-first task manager. Tasks and their lifecycle belong to the user; OpenCode owns execution and conversation. See [TRD v0.4.1](docs/demiurge-v0.4.1-trd.html) for workflows and acceptance criteria.

## Stack and distribution

| Area | Decision |
| --- | --- |
| Backend | Go modular monolith; Chi (`github.com/go-chi/chi/v5`) for routing and middleware; standard `net/http` handlers for REST and SSE |
| Module and executable | `github.com/daussho/demiurge`; `demiurge` |
| Database | Centralized SQLite via `modernc.org/sqlite` without CGO; Squirrel for application queries; Goose for embedded versioned SQL migrations |
| Frontend | React, TypeScript, Vite, plain CSS, native `fetch` and `EventSource` |
| Packaging | One Go executable for daemon and CLI, embedding the built Vite SPA; no Node runtime required for users |
| Platforms | macOS and Linux, each on `arm64` and `amd64`; OpenCode is a separate runtime dependency for session features |

## Planned source layout

```text
cmd/demiurge/                 # daemon and CLI entry point
internal/
  config/                     # runtime paths and settings
  task/                       # workspaces, projects, tasks, lifecycle and activity
  store/
    migrations/               # embedded Goose SQL migrations
  httpapi/                    # REST, UI SSE and embedded SPA serving
  harness/                    # minimal execution-session behavior contract
  opencode/                   # OpenCode HTTP and event contracts
  monitor/                    # SSE reconciliation, session runtime and debounce
  decision/                   # direct model client and response validation
web/
  src/
    components/               # board, cards, detail and quick capture
    api.ts                    # browser REST/SSE client
    theme.css                 # app color tokens
  package.json
  vite.config.ts
skills/demiurge/              # agent guidance for the CLI
docs/                         # TRD and interactive visual reference
```

This layout takes its cue from the community [Go project layout](https://github.com/golang-standards/project-layout). Create packages as features land.

## Local state

Use `~/.demiurge/` on both platforms. `DEMI_HOME` overrides the directory for testing or separate instances. The daemon creates the directory at startup with owner-only permissions.

| File | Contents |
| --- | --- |
| `demiurge.db` | Workspaces, projects, tasks, OpenCode session bindings, runtime snapshots, checkpoints, and significant activity |
| `config.yaml` | OpenCode connection settings, decision model and debounce, and local access settings |
| `agent-token` | Owner-only credential for agent CLI operations |
| `demiurge.db-wal`, `demiurge.db-shm` | SQLite-managed files in WAL mode |

Use SQLite foreign keys, a busy timeout, short transactions, and safe SQLite backups before schema upgrades. Record lifecycle changes and their activities in the same transaction. Read API keys from environment variables. OpenCode retains conversations; browser storage is not the source of truth for tasks.

## Service boundaries

- `demiurge serve` runs the daemon independently of the browser; `demiurge ui` opens its UI. The daemon binds to loopback by default. Validate Host and Origin, protect mutations against CSRF, and restrict agent CLI access with scoped credentials.
- The UI and CLI use the same task service through HTTP. Only user actions change task lifecycle. The board derives Needs Action and Needs Review from session state for active tasks.
- The agent CLI uses the owner-only `agent-token` file and a restricted API scope for task reads, capture, metadata edits and explicit session binding. Authenticated agent requests cannot alter lifecycle or start tasks, and activities record the agent actor. This is not a security boundary against arbitrary processes running as the same user: the local UI API remains available to that user.
- Keep harness-specific API details in adapters. The task-facing session workflow depends on a small `harness.Sessions` interface; OpenCode is the first adapter. Extend the interface only when an actual behavior needs it, and do not assume all harnesses expose identical monitoring events.
- A task can link multiple equally ranked sessions across harnesses. Each session is permanently bound to a harness type, harness instance, and external session ID, which together form the unique binding key. Use a new session to switch harnesses. The registry can hold multiple adapters; the current daemon configuration exposes only one OpenCode instance until additional adapters and configuration are implemented. This supersedes the TRD's decision against a generic adapter interface.
- Target OpenCode **v2.6.7** for the initial compatibility check. Validate authenticated access, multi-root routing, external viewer links and explicit session identity in the PoC. Start with an external viewer and require explicit binding for existing sessions.
- OpenCode settings live in `~/.demiurge/config.yaml` under `opencode.url` and `opencode.spawn_if_missing`. A newly created config enables auto-spawn at `http://127.0.0.1:4096`; set `spawn_if_missing: false` to connect only. `DEMI_OPENCODE_URL` overrides the URL and `DEMI_OPENCODE_PASSWORD` supplies credentials for an existing server. Restart Demiurge after changes. Auto-spawn starts a child only when the port is free, never takes ownership of an existing server, and stops only its own child. The task UI passes the linked session ID and a single-use pairing code to the OpenCode web viewer.
- Maintain one global upstream SSE connection per configured OpenCode server. Reconcile at startup and reconnect; no periodic polling. Deliver board updates to browsers on a separate UI SSE endpoint.
- Runtime and currently displayed permission/form observations are volatile and
  cleared on disconnect. Reconciliation buffers events while reading snapshots,
  and unverified sessions remain unknown. Confirmed attention request identities
  and their significant activities are stored transactionally; disconnect alone
  does not resolve them. These observations never alter lifecycle.
- Decision evaluation depends on a provider-neutral `Evaluator` interface.
  Adapters support typed decisions (Ollaya or OpenRouter Decisions API) and
  OpenAI-compatible chat completions with JSON Schema (local llama.cpp or
  compatible hosted APIs). Chat output is schema-validated and incomplete
  generations are rejected. No provider can use tools or generate task summaries.
  It evaluates at most the latest three completed user/assistant
  turns, bounded before inference. Disable evaluation by default; the sample
  configuration uses local `laya:multilingual` and a **60-second** per-session
  debounce. Explicit attention signals bypass inference. New work, disconnects,
  turn changes and lifecycle changes invalidate stale evaluations. Checkpoints
  are idempotent per session/turn and are stored with activity transactionally.
  They may derive Need Action or Need Review but never change lifecycle.

## HTTP endpoint convention

Mount the Demiurge API in Chi under `/api/v1` from the first release, then group routes by domain: `/api/v1/<domain>`. The path version tracks the API contract, independently of the app release version. Keep backward-compatible changes in the same version. Introduce `/api/v2` for breaking changes without changing the existing `/api/v1` contract.

Use plural names for resource collections, lowercase kebab-case for path segments, and `/{id}` for individual resources. Use `GET` for reads, `POST` for creation or explicit actions, and `PATCH` for partial updates. Use query parameters for collection filters. Paths below are relative to the API prefix.

| Domain | MVP routes |
| --- | --- |
| Workspaces | `GET /workspaces`, `POST /workspaces`, `PATCH /workspaces/{id}` |
| Projects | `GET /projects`, `POST /projects` |
| Tasks | `GET /tasks`, `POST /tasks`, `GET /tasks/{id}`, `PATCH /tasks/{id}` |
| Task execution and history | `POST /tasks/{id}/start`, `POST /tasks/{id}/sessions`, `POST /tasks/{id}/sessions/{sessionID}/decision/retry`, `GET /tasks/{id}/activities` |
| Sessions | `POST /sessions/{id}/ack`, `POST /sessions/{id}/abort` |
| Harness selection | `GET /harnesses`; `POST /tasks/{id}/sessions/new` with harness type, instance key and an idempotency request key; `POST /tasks/{id}/sessions/{sessionID}/retry` |
| Board | `GET /board/events` for UI SSE |
| Board monitoring | `GET /board/session-statuses` for session runtime and pending input counts |

Both the SPA and CLI use the same API prefix and routes. UI SSE follows the same prefix (`GET /api/v1/board/events`). This route map supersedes the illustrative paths in the TRD. SPA pages and assets stay outside the API prefix. Upstream OpenCode endpoints keep their own paths.

Agent command usage is documented by `demiurge help`. The concise guidance in
`skills/demiurge/SKILL.md` is embedded in the binary. Run `demiurge sync-skill` to install the global OpenCode skill; an
existing different file is preserved unless `--force` is supplied. OpenCode
project skills take precedence. Demiurge does not change OpenCode configuration.

## Verification

Run `make build` to build the Vite app and embed it in `./demiurge`. `make run` builds and starts the daemon at `http://127.0.0.1:7890`. Build tooling requires Go and Bun; Make uses `CGO_ENABLED=0` by default.

Require **more than 50% aggregate Go statement coverage** from the first implementation slice. `make test` runs Go tests and `make coverage` measures coverage and checks the threshold. Smoke-test daemon startup, UI serving, and task persistence after restart on macOS and Linux. Keep OpenCode integration validation tied to the pinned version.

### M2 status

M2 is closed by project owner decision. The user confirmed that opening the
linked session works. Remaining verification debt: exercise the installed skill
from a real OpenCode session, test interrupted retries and binding persistence
across daemon restart end-to-end, and smoke-test persistence on macOS. These
items have not been represented as passed; monitoring remains M3.
