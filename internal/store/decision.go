package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"

	sq "github.com/Masterminds/squirrel"
)

type DecisionCheckpoint struct {
	TurnID       string  `json:"turn_id"`
	TaskRevision int64   `json:"task_revision"`
	Outcome      string  `json:"outcome"`
	Model        string  `json:"model"`
	Confidence   float64 `json:"confidence"`
}

func (s *Store) LatestDecision(ctx context.Context, sessionID int64) (DecisionCheckpoint, error) {
	var checkpoint DecisionCheckpoint
	err := sq.Select("turn_id", "task_revision", "outcome", "model", "confidence").From("decision_checkpoints").
		Where(sq.Eq{"session_id": sessionID}).OrderBy("id DESC").Limit(1).RunWith(s.db).QueryRowContext(ctx).
		Scan(&checkpoint.TurnID, &checkpoint.TaskRevision, &checkpoint.Outcome, &checkpoint.Model, &checkpoint.Confidence)
	return checkpoint, err
}

// DecisionTask returns the task and its monotonic revision for a bound session.
func (s *Store) DecisionTask(ctx context.Context, sessionID int64) (Task, int64, error) {
	var t Task
	var revision int64
	err := sq.Select("t.id", "t.workspace_id", "t.project_id", "t.title", "t.description", "t.lifecycle", "r.revision").
		From("sessions AS s").Join("tasks AS t ON t.id = s.task_id").
		Join("task_decision_revisions AS r ON r.task_id = t.id").
		Where(sq.Eq{"s.id": sessionID, "s.state": "BOUND"}).RunWith(s.db).QueryRowContext(ctx).
		Scan(&t.ID, &t.WorkspaceID, &t.ProjectID, &t.Title, &t.Description, &t.Lifecycle, &revision)
	return t, revision, err
}

// SaveDecision records a checkpoint and activity atomically only if the task
// remains active at the same revision. It does not establish turn freshness:
// callers must independently guard against new work and disconnection.
func (s *Store) SaveDecision(ctx context.Context, sessionID, revision int64, turnID, outcome, model string, confidence float64) (bool, error) {
	return s.saveDecision(ctx, sessionID, revision, turnID, outcome, model, confidence, false)
}

// ReplaceDecision records an explicit user-requested re-evaluation for the
// same task revision and turn, replacing the prior model result atomically.
func (s *Store) ReplaceDecision(ctx context.Context, sessionID, revision int64, turnID, outcome, model string, confidence float64) (bool, error) {
	return s.saveDecision(ctx, sessionID, revision, turnID, outcome, model, confidence, true)
}

func (s *Store) saveDecision(ctx context.Context, sessionID, revision int64, turnID, outcome, model string, confidence float64, replace bool) (bool, error) {
	switch outcome {
	case "NEEDS_INPUT", "RESULT_READY", "NO_ACTION", "UNKNOWN":
	default:
		return false, fmt.Errorf("%w: invalid decision outcome", ErrInvalid)
	}
	if strings.TrimSpace(turnID) == "" || len(turnID) > 256 || strings.TrimSpace(model) == "" || len(model) > 256 ||
		math.IsNaN(confidence) || math.IsInf(confidence, 0) || confidence < 0 || confidence > 1 {
		return false, fmt.Errorf("%w: invalid decision checkpoint", ErrInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var taskID int64
	err = sq.Select("t.id").From("sessions AS s").Join("tasks AS t ON t.id = s.task_id").
		Join("task_decision_revisions AS r ON r.task_id = t.id").
		Where(sq.Eq{"s.id": sessionID, "s.state": "BOUND", "t.lifecycle": "IN_PROGRESS", "r.revision": revision}).
		RunWith(tx).QueryRowContext(ctx).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	query := sq.Insert("decision_checkpoints").Columns("session_id", "turn_id", "task_revision", "outcome", "model", "confidence").
		Values(sessionID, turnID, revision, outcome, model, confidence)
	if replace {
		query = query.Suffix(`ON CONFLICT(session_id, turn_id, task_revision) DO UPDATE SET
			outcome = excluded.outcome, model = excluded.model, confidence = excluded.confidence`)
	} else {
		query = query.Suffix("ON CONFLICT(session_id, turn_id, task_revision) DO NOTHING")
	}
	result, err := query.RunWith(tx).ExecContext(ctx)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return false, err
	}
	actorCtx := context.WithValue(ctx, actorKey{}, "decision")
	if err := logActivity(actorCtx, tx, taskID, "decision_evaluated", map[string]string{
		"turn_id": turnID, "outcome": outcome, "model": model,
	}); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
