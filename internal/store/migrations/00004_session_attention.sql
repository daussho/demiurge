-- +goose Up
CREATE TABLE session_attention_requests (
    session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('PERMISSION', 'FORM')),
    request_id TEXT NOT NULL,
    PRIMARY KEY (session_id, kind, request_id)
);

-- +goose Down
DROP TABLE session_attention_requests;
