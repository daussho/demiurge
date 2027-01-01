-- +goose Up
CREATE TABLE sessions (
    id INTEGER PRIMARY KEY,
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    instance_key TEXT NOT NULL,
    external_id TEXT NOT NULL,
    working_directory TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('PENDING', 'BOUND')),
    UNIQUE (instance_key, external_id)
);
CREATE INDEX sessions_task ON sessions(task_id, id);

-- +goose Down
DROP TABLE sessions;
