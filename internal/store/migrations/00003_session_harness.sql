-- +goose Up
CREATE TABLE sessions_new (
    id INTEGER PRIMARY KEY,
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    harness_type TEXT NOT NULL,
    instance_key TEXT NOT NULL,
    external_id TEXT NOT NULL,
    working_directory TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('PENDING', 'BOUND')),
    request_key TEXT UNIQUE,
    UNIQUE (harness_type, instance_key, external_id)
);
INSERT INTO sessions_new (id, task_id, harness_type, instance_key, external_id, working_directory, state)
SELECT id, task_id, 'opencode', instance_key, external_id, working_directory, state FROM sessions;
DROP TABLE sessions;
ALTER TABLE sessions_new RENAME TO sessions;
CREATE INDEX sessions_task ON sessions(task_id, id);
-- +goose StatementBegin
CREATE TRIGGER session_identity_immutable
BEFORE UPDATE OF harness_type, instance_key, external_id ON sessions
WHEN NEW.harness_type != OLD.harness_type OR NEW.instance_key != OLD.instance_key OR NEW.external_id != OLD.external_id
BEGIN
    SELECT RAISE(ABORT, 'session identity is immutable');
END;
-- +goose StatementEnd

-- +goose Down
-- The old uniqueness constraint cannot represent cross-harness identities.
-- Refuse downgrade rather than lose or conflate bindings.
SELECT RAISE(ABORT, 'session harness migration cannot be downgraded safely');
