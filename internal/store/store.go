package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/pressly/goose/v3"
	"modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrInvalid  = errors.New("invalid input")
	ErrConflict = errors.New("conflict")
)

type Store struct{ db *sql.DB }

type Workspace struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	RootDir string `json:"root_dir"`
}

type Project struct {
	ID          int64  `json:"id"`
	WorkspaceID int64  `json:"workspace_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Task struct {
	ID          int64  `json:"id"`
	WorkspaceID int64  `json:"workspace_id"`
	ProjectID   *int64 `json:"project_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Lifecycle   string `json:"lifecycle"`
}

type TaskPatch struct {
	Title       *string         `json:"title"`
	Description *string         `json:"description"`
	Lifecycle   *string         `json:"lifecycle"`
	ProjectID   json.RawMessage `json:"project_id"`
}

type Activity struct {
	ID        int64           `json:"id"`
	Actor     string          `json:"actor"`
	Kind      string          `json:"kind"`
	Details   json.RawMessage `json:"details"`
	CreatedAt string          `json:"created_at"`
}

func Open(ctx context.Context, path string) (*Store, error) {
	_, statErr := os.Stat(path)
	existed := statErr == nil
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: path}
	dsn.RawQuery = url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(ON)", "journal_mode(WAL)"}}.Encode()
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	// Serialize transactions to avoid SQLite read-to-write upgrade races.
	db.SetMaxOpenConns(1)
	migrationFiles, err := fs.Sub(migrations, "migrations")
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, migrationFiles)
	if err == nil {
		var pending bool
		pending, err = provider.HasPending(ctx)
		if err == nil && existed && pending {
			err = backup(ctx, db, path)
		}
	}
	if err == nil {
		_, err = provider.Up(ctx)
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func backup(ctx context.Context, db *sql.DB, path string) error {
	name := fmt.Sprintf("%s.before-migration-%s", path, time.Now().UTC().Format("20060102T150405.000000000"))
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return conn.Raw(func(raw any) error {
		source, ok := raw.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("SQLite backup is unavailable")
		}
		b, err := source.NewBackup(name)
		if err != nil {
			return err
		}
		_, stepErr := b.Step(-1)
		finishErr := b.Finish()
		if stepErr != nil {
			return stepErr
		}
		return finishErr
	})
}

func (s *Store) Close() error { return s.db.Close() }

func constraint(err error) error {
	var sqliteError *sqlite.Error
	if errors.As(err, &sqliteError) {
		switch sqliteError.Code() {
		case 2067:
			return fmt.Errorf("%w: value already exists", ErrConflict)
		case 787:
			return fmt.Errorf("%w: workspace or project does not match", ErrInvalid)
		}
	}
	return err
}

type scanner interface{ Scan(...any) error }

func list[T any](ctx context.Context, db *sql.DB, query sq.SelectBuilder, scan func(scanner) (T, error)) ([]T, error) {
	rows, err := query.RunWith(db).QueryContext(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	values := make([]T, 0)
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func scanWorkspace(row scanner) (Workspace, error) {
	var w Workspace
	err := row.Scan(&w.ID, &w.Name, &w.RootDir)
	return w, err
}

func (s *Store) Workspaces(ctx context.Context) ([]Workspace, error) {
	return list(ctx, s.db, sq.Select("id", "name", "root_dir").From("workspaces").OrderBy("id"), scanWorkspace)
}

func workspaceValues(w Workspace) (Workspace, error) {
	w.Name = strings.TrimSpace(w.Name)
	if w.Name == "" || !filepath.IsAbs(w.RootDir) {
		return w, fmt.Errorf("%w: name and an absolute root directory are required", ErrInvalid)
	}
	root, err := filepath.EvalSymlinks(w.RootDir)
	if err != nil {
		return w, fmt.Errorf("%w: root directory is not accessible", ErrInvalid)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return w, fmt.Errorf("%w: root must be a directory", ErrInvalid)
	}
	w.RootDir = root
	return w, nil
}

func (s *Store) CreateWorkspace(ctx context.Context, w Workspace) (Workspace, error) {
	w, err := workspaceValues(w)
	if err != nil {
		return w, err
	}
	row := sq.Insert("workspaces").Columns("name", "root_dir").Values(w.Name, w.RootDir).
		Suffix("RETURNING id, name, root_dir").RunWith(s.db).QueryRowContext(ctx)
	w, err = scanWorkspace(row)
	return w, constraint(err)
}

func (s *Store) RenameWorkspace(ctx context.Context, id int64, name string) (Workspace, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Workspace{}, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	return scanWorkspace(sq.Update("workspaces").Set("name", name).Where(sq.Eq{"id": id}).
		Suffix("RETURNING id, name, root_dir").RunWith(s.db).QueryRowContext(ctx))
}

func scanProject(row scanner) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Description)
	return p, err
}

func (s *Store) Projects(ctx context.Context, workspace int64) ([]Project, error) {
	query := sq.Select("id", "workspace_id", "name", "description").From("projects").OrderBy("id")
	if workspace != 0 {
		query = query.Where(sq.Eq{"workspace_id": workspace})
	}
	return list(ctx, s.db, query, scanProject)
}

func (s *Store) CreateProject(ctx context.Context, p Project) (Project, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return p, fmt.Errorf("%w: project name is required", ErrInvalid)
	}
	row := sq.Insert("projects").Columns("workspace_id", "name", "description").
		Values(p.WorkspaceID, p.Name, p.Description).Suffix("RETURNING id, workspace_id, name, description").
		RunWith(s.db).QueryRowContext(ctx)
	p, err := scanProject(row)
	return p, constraint(err)
}

const taskColumns = "id, workspace_id, project_id, title, description, lifecycle"

func scanTask(row scanner) (Task, error) {
	var t Task
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.ProjectID, &t.Title, &t.Description, &t.Lifecycle)
	return t, err
}

func (s *Store) Tasks(ctx context.Context, workspace, project int64) ([]Task, error) {
	query := sq.Select(taskColumns).From("tasks").OrderBy("id DESC")
	if workspace != 0 {
		query = query.Where(sq.Eq{"workspace_id": workspace})
	}
	if project != 0 {
		query = query.Where(sq.Eq{"project_id": project})
	}
	return list(ctx, s.db, query, scanTask)
}

func taskByID(ctx context.Context, db sq.BaseRunner, id int64) (Task, error) {
	return scanTask(sq.Select(taskColumns).From("tasks").Where(sq.Eq{"id": id}).RunWith(db).QueryRowContext(ctx))
}

func (s *Store) Task(ctx context.Context, id int64) (Task, error) {
	return taskByID(ctx, s.db, id)
}

type actorKey struct{}

// WithAgentActor marks activity produced through the restricted agent API.
func WithAgentActor(ctx context.Context) context.Context {
	return context.WithValue(ctx, actorKey{}, "agent")
}

func logActivity(ctx context.Context, tx *sql.Tx, id int64, kind string, details any) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return err
	}
	actor := "user"
	if value, ok := ctx.Value(actorKey{}).(string); ok {
		actor = value
	}
	_, err = sq.Insert("task_activities").Columns("task_id", "actor", "kind", "details_json").
		Values(id, actor, kind, string(payload)).RunWith(tx).ExecContext(ctx)
	return err
}

func (s *Store) CreateTask(ctx context.Context, t Task) (Task, error) {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return t, fmt.Errorf("%w: task title is required", ErrInvalid)
	}
	if t.Lifecycle != "" && t.Lifecycle != "TODO" {
		return t, fmt.Errorf("%w: new tasks start as TODO", ErrInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return t, err
	}
	defer func() { _ = tx.Rollback() }()
	t, err = scanTask(sq.Insert("tasks").Columns("workspace_id", "project_id", "title", "description").
		Values(t.WorkspaceID, t.ProjectID, t.Title, t.Description).Suffix("RETURNING " + taskColumns).
		RunWith(tx).QueryRowContext(ctx))
	if err != nil {
		return t, constraint(err)
	}
	if err := logActivity(ctx, tx, t.ID, "task_created", map[string]string{"title": t.Title}); err != nil {
		return t, err
	}
	return t, tx.Commit()
}

func validTransition(from, to string) bool {
	switch from {
	case "TODO":
		return to == "IN_PROGRESS" || to == "ON_HOLD" || to == "COMPLETED" || to == "CANCELLED"
	case "IN_PROGRESS":
		return to == "ON_HOLD" || to == "COMPLETED" || to == "CANCELLED"
	case "ON_HOLD", "COMPLETED", "CANCELLED":
		return to == "IN_PROGRESS"
	}
	return false
}

func (s *Store) UpdateTask(ctx context.Context, id int64, patch TaskPatch) (Task, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback() }()
	t, err := taskByID(ctx, tx, id)
	if err != nil {
		return t, err
	}
	metadata := map[string]any{}
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return t, fmt.Errorf("%w: task title is required", ErrInvalid)
		}
		if title != t.Title {
			metadata["title"] = title
		}
	}
	if patch.Description != nil && *patch.Description != t.Description {
		metadata["description"] = *patch.Description
	}
	if patch.ProjectID != nil {
		var project *int64
		if err := json.Unmarshal(patch.ProjectID, &project); err != nil {
			return t, fmt.Errorf("%w: project_id must be an integer or null", ErrInvalid)
		}
		if (project == nil) != (t.ProjectID == nil) || (project != nil && t.ProjectID != nil && *project != *t.ProjectID) {
			metadata["project_id"] = project
		}
	}
	lifecycleChanged := patch.Lifecycle != nil && *patch.Lifecycle != t.Lifecycle
	if lifecycleChanged && !validTransition(t.Lifecycle, *patch.Lifecycle) {
		return t, fmt.Errorf("%w: invalid lifecycle transition", ErrInvalid)
	}
	if len(metadata) == 0 && !lifecycleChanged {
		return t, nil
	}
	query := sq.Update("tasks").SetMap(metadata).Where(sq.Eq{"id": id})
	if lifecycleChanged {
		query = query.Set("lifecycle", *patch.Lifecycle)
	}
	updated, err := scanTask(query.Suffix("RETURNING " + taskColumns).RunWith(tx).QueryRowContext(ctx))
	if err != nil {
		return t, constraint(err)
	}
	if len(metadata) != 0 {
		if err := logActivity(ctx, tx, id, "metadata_changed", metadata); err != nil {
			return t, err
		}
	}
	if lifecycleChanged {
		if err := logActivity(ctx, tx, id, "lifecycle_changed", map[string]string{"from": t.Lifecycle, "to": updated.Lifecycle}); err != nil {
			return t, err
		}
	}
	return updated, tx.Commit()
}

func (s *Store) Activities(ctx context.Context, id int64) ([]Activity, error) {
	if _, err := s.Task(ctx, id); err != nil {
		return nil, err
	}
	query := sq.Select("id", "actor", "kind", "details_json", "created_at").From("task_activities").
		Where(sq.Eq{"task_id": id}).OrderBy("id DESC")
	return list(ctx, s.db, query, func(row scanner) (Activity, error) {
		var activity Activity
		var details string
		err := row.Scan(&activity.ID, &activity.Actor, &activity.Kind, &details, &activity.CreatedAt)
		activity.Details = json.RawMessage(details)
		return activity, err
	})
}
