package store

import (
	"context"
	"fmt"

	sq "github.com/Masterminds/squirrel"
)

type attentionKey struct{ kind, id string }

// SyncAttention commits the verified request set and its activity together.
// Repeated snapshots are idempotent; disconnect alone never resolves a request.
func (s *Store) SyncAttention(ctx context.Context, sessionID int64, permissions, forms []string) error {
	desired := map[attentionKey]bool{}
	for kind, ids := range map[string][]string{"PERMISSION": permissions, "FORM": forms} {
		for _, id := range ids {
			if id == "" {
				return fmt.Errorf("%w: empty request ID", ErrInvalid)
			}
			desired[attentionKey{kind, id}] = true
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	session, err := scanSession(sq.Select(sessionColumns).From("sessions").Where(sq.Eq{"id": sessionID, "state": "BOUND"}).RunWith(tx).QueryRowContext(ctx))
	if err != nil {
		return err
	}
	rows, err := sq.Select("kind", "request_id").From("session_attention_requests").Where(sq.Eq{"session_id": sessionID}).RunWith(tx).QueryContext(ctx)
	if err != nil {
		return err
	}
	current := map[attentionKey]bool{}
	for rows.Next() {
		var k attentionKey
		if err := rows.Scan(&k.kind, &k.id); err != nil {
			_ = rows.Close()
			return err
		}
		current[k] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	ctx = context.WithValue(ctx, actorKey{}, "monitor")
	logChange := func(k attentionKey, state string) error {
		return logActivity(ctx, tx, session.TaskID, "attention_changed", map[string]string{
			"harness_type": session.HarnessType, "instance_key": session.InstanceKey,
			"session_id": session.ExternalID, "request_kind": k.kind, "request_id": k.id, "state": state,
		})
	}
	for key := range current {
		if desired[key] {
			continue
		}
		_, err = sq.Delete("session_attention_requests").Where(sq.Eq{"session_id": sessionID, "kind": key.kind, "request_id": key.id}).RunWith(tx).ExecContext(ctx)
		if err != nil {
			return err
		}
		if err := logChange(key, "resolved"); err != nil {
			return err
		}
	}
	for key := range desired {
		if current[key] {
			continue
		}
		_, err = sq.Insert("session_attention_requests").Columns("session_id", "kind", "request_id").Values(sessionID, key.kind, key.id).RunWith(tx).ExecContext(ctx)
		if err != nil {
			return err
		}
		if err := logChange(key, "requested"); err != nil {
			return err
		}
	}
	return tx.Commit()
}
