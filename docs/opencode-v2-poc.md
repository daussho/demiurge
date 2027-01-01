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
- Authenticated `POST /api/pair` returned a single-use code. A browser-style
  request to `/auth/connect/{code}` redirected to the OpenCode web app with
  a pairing fragment. The UI uses this flow without exposing the server password.
- The isolated server returned an idle snapshot using `/api/session/active`
  and per-session `/permission` and `/form` endpoints. Creating and cancelling
  a form delivered corresponding events on the authenticated global stream,
  and the pending form appeared in the snapshot.

These checks do not finish M0: event delivery across clients and ordering,
current session ID injection and reconnect snapshots still need validation. The viewer supplies
the session ID through OpenCode's web query parameter alongside the pairing
fragment. Browser end-to-end verification is still required.
