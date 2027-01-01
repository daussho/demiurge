package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	sq "github.com/Masterminds/squirrel"
)

type Session struct {
	ID               int64  `json:"id"`
	TaskID           int64  `json:"task_id"`
	InstanceKey      string `json:"instance_key"`
	ExternalID       string `json:"external_id"`
	WorkingDirectory string `json:"working_directory"`
	State            string `json:"state"`
}

const sessionColumns = "id, task_id, instance_key, external_id, working_directory, state"

func scanSession(row scanner) (Session, error) {
	var s Session
	err := row.Scan(&s.ID, &s.TaskID, &s.InstanceKey, &s.ExternalID, &s.WorkingDirectory, &s.State)
	return s, err
}

func (s *Store) Sessions(ctx context.Context, taskID int64) ([]Session, error) {
	if _, err := s.Task(ctx, taskID); err != nil {
		return nil, err
	}
	return list(ctx, s.db, sq.Select(sessionColumns).From("sessions").Where(sq.Eq{"task_id": taskID}).OrderBy("id"), scanSession)
}

func (s *Store) Workspace(ctx context.Context, id int64) (Workspace, error) {
	return scanWorkspace(sq.Select("id", "name", "root_dir").From("workspaces").Where(sq.Eq{"id": id}).RunWith(s.db).QueryRowContext(ctx))
}

// ReserveSession persists the idempotency key before the upstream create call.
// For start, an existing session (including an unfinished attempt) is reused.
func (s *Store) ReserveSession(ctx context.Context, taskID int64, key, externalID, directory string, reuse bool) (Session, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	if _, err := taskByID(ctx, tx, taskID); err != nil {
		return Session{}, err
	}
	if reuse {
		existing, err := scanSession(sq.Select(sessionColumns).From("sessions").Where(sq.Eq{"task_id": taskID}).OrderBy("id").Limit(1).RunWith(tx).QueryRowContext(ctx))
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Session{}, err
		}
	}
	session, err := scanSession(sq.Insert("sessions").Columns("task_id", "instance_key", "external_id", "working_directory", "state").
		Values(taskID, key, externalID, directory, "PENDING").Suffix("RETURNING " + sessionColumns).RunWith(tx).QueryRowContext(ctx))
	if err != nil {
		return Session{}, constraint(err)
	}
	return session, tx.Commit()
}

func (s *Store) ConfirmSession(ctx context.Context, session Session, start bool) (Session, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	current, err := scanSession(sq.Select(sessionColumns).From("sessions").Where(sq.Eq{"id": session.ID}).RunWith(tx).QueryRowContext(ctx))
	if err != nil {
		return Session{}, err
	}
	if current.State == "PENDING" {
		current, err = scanSession(sq.Update("sessions").Set("state", "BOUND").Set("working_directory", session.WorkingDirectory).
			Where(sq.Eq{"id": session.ID}).Suffix("RETURNING " + sessionColumns).RunWith(tx).QueryRowContext(ctx))
		if err != nil {
			return Session{}, err
		}
		if err := logActivity(ctx, tx, current.TaskID, "session_bound", map[string]string{"session_id": current.ExternalID}); err != nil {
			return Session{}, err
		}
	}
	if start {
		task, err := taskByID(ctx, tx, current.TaskID)
		if err != nil {
			return Session{}, err
		}
		if task.Lifecycle != "TODO" && task.Lifecycle != "IN_PROGRESS" {
			return Session{}, fmt.Errorf("%w: start requires TODO or IN_PROGRESS", ErrInvalid)
		}
		if task.Lifecycle == "TODO" {
			if _, err := sq.Update("tasks").Set("lifecycle", "IN_PROGRESS").Where(sq.Eq{"id": task.ID}).RunWith(tx).ExecContext(ctx); err != nil {
				return Session{}, err
			}
			if err := logActivity(ctx, tx, task.ID, "lifecycle_changed", map[string]string{"from": "TODO", "to": "IN_PROGRESS"}); err != nil {
				return Session{}, err
			}
		}
	}
	return current, tx.Commit()
}
