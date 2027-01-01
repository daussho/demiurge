# OpenCode V2 integration PoC

Validated against locally installed OpenCode **v2.6.7**, using a temporary,
isolated server and temporary XDG data directories. No existing user sessions
were modified.

- `opencode serve --hostname 127.0.0.1 --port <port>` starts a local HTTP server
  and emits a generated server password.
- HTTP Basic authentication with user `opencode` and the generated password
  worked for `/api/info` and the session routes.
- `POST /api/session` accepts `id`, `title`, and
  `location: { "directory": "<absolute path>" }`. Two distinct directories
  were created on the same server.
- Session create and get responses are wrapped in `data`. Repeating create
  with the same explicit ID returned the existing session.
- `GET /api/session/{sessionID}` returned the session with its actual location.

These checks do not finish M0: event delivery and ordering, current session ID
injection, reconnect snapshots, external viewer routing and authenticated
session links still need validation. The API client is not yet wired into the
daemon or UI. An application-level create flow must persist the generated ID
before sending the upstream request and must recover after interrupted attempts.
