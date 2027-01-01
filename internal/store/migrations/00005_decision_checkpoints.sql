-- +goose Up
CREATE TABLE task_decision_revisions (
    task_id INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL DEFAULT 0
);
INSERT INTO task_decision_revisions (task_id) SELECT id FROM tasks;
-- +goose StatementBegin
CREATE TRIGGER task_decision_revision_insert AFTER INSERT ON tasks BEGIN
    INSERT INTO task_decision_revisions (task_id) VALUES (NEW.id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER task_decision_revision_update AFTER UPDATE ON tasks BEGIN
    UPDATE task_decision_revisions SET revision = revision + 1 WHERE task_id = NEW.id;
END;
-- +goose StatementEnd
CREATE TABLE decision_checkpoints (
    id INTEGER PRIMARY KEY,
    session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    turn_id TEXT NOT NULL,
    task_revision INTEGER NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('NEEDS_INPUT', 'RESULT_READY', 'NO_ACTION', 'UNKNOWN')),
    model TEXT NOT NULL,
    confidence REAL NOT NULL CHECK (confidence >= 0 AND confidence <= 1),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (session_id, turn_id, task_revision)
);

-- +goose Down
DROP TABLE decision_checkpoints;
DROP TRIGGER task_decision_revision_update;
DROP TRIGGER task_decision_revision_insert;
DROP TABLE task_decision_revisions;
