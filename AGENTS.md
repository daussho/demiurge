# Demiurge — Project instructions

- Product requirements: [TRD v0.4.1](docs/demiurge-v0.4.1-trd.html). Project decisions: [ARCHITECTURE.md](ARCHITECTURE.md) and [DESIGN.md](DESIGN.md). Where the TRD offers alternatives or illustrative names and paths, follow these decision documents.
- Go module: `github.com/daussho/demiurge`. CLI and binary name: `demiurge`. Target macOS and Linux (`arm64` and `amd64`) from the start.
- Use the community `golang-standards/project-layout` as a guide: `cmd/demiurge` for the entry point and `internal/` for application code. Add directories as their features land.
- Use Chi (`github.com/go-chi/chi/v5`) in `internal/httpapi` for routing and middleware. Keep REST and SSE handlers on the standard `net/http` interfaces.
- Start all Demiurge API routes, including UI SSE, under `/api/v1/<domain>`. Keep backward-compatible changes in the same API version; introduce `/api/v2` for breaking contract changes. Use plural resource names, lowercase kebab-case segments, and nest related collections or actions under the relevant resource. Follow the route map in [ARCHITECTURE.md](ARCHITECTURE.md).
- Use Squirrel for application SQL queries and Goose for versioned SQL migrations. Keep SQLite access in the daemon; the CLI is a thin HTTP client.
- Keep task lifecycle user-owned. Agent commands may edit task metadata and bind sessions with scoped credentials. OpenCode events and the decision model may update runtime, attention, and checkpoints only.
- Depend on the small `internal/harness` behavior interface for execution-session operations; keep OpenCode details in its adapter. Add harness adapters without coupling task services to a specific vendor.
- Treat the interactive [terracotta preview](docs/demiurge-terracotta-preview.html) as the visual reference. In the app, define color values in `web/src/theme.css` and use semantic custom properties in components.
- Build the UI from reusable React components for shared controls and patterns. Reuse those components and semantic design tokens across screens; extend shared components instead of duplicating styling or behavior.
- Add tests with the first implementation slice. Before merging that slice and subsequent changes, run `go test -coverprofile=coverage.out ./...` and use `go tool cover -func=coverage.out` to verify aggregate Go statement coverage is **strictly greater than 50%**. Test behavior rather than inflating the percentage. Keep generated coverage out of Git.
- Prioritize tests for lifecycle ownership, derived board state, cross-workspace validation, and transactional activity logging. When monitoring lands, test debounce deduplication, stale-result rejection, and reconnect reconciliation. Smoke-test persistence across daemon restart on both target OSes.
