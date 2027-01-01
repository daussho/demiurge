package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestTaskPersistenceAndHistory(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(root, "demiurge.db")
	s, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	work, err := s.CreateWorkspace(ctx, Workspace{Name: " Work ", RootDir: root})
	if err != nil || work.Name != "Work" {
		t.Fatalf("workspace = %+v, %v", work, err)
	}
	if _, err := s.CreateWorkspace(ctx, Workspace{Name: "Duplicate", RootDir: root}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate root: %v", err)
	}
	personal, err := s.CreateWorkspace(ctx, Workspace{Name: "Personal", RootDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.CreateProject(ctx, Project{Name: "Personal project", WorkspaceID: personal.ID})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.CreateTask(ctx, Task{Title: "A", WorkspaceID: work.ID})
	if err != nil || first.Lifecycle != "TODO" {
		t.Fatalf("task A = %+v, %v", first, err)
	}
	active := "IN_PROGRESS"
	if _, err := s.UpdateTask(ctx, first.ID, TaskPatch{Lifecycle: &active}); err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateTask(ctx, Task{Title: "B", WorkspaceID: work.ID})
	if err != nil || second.Lifecycle != "TODO" {
		t.Fatalf("task B = %+v, %v", second, err)
	}
	foreignProject, _ := json.Marshal(project.ID)
	title := "Rejected metadata"
	if _, err := s.UpdateTask(ctx, first.ID, TaskPatch{ProjectID: foreignProject, Title: &title}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-workspace project: %v", err)
	}
	derived := "NEED_REVIEW"
	if _, err := s.UpdateTask(ctx, first.ID, TaskPatch{Lifecycle: &derived}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("derived status accepted: %v", err)
	}
	if _, err := s.UpdateTask(ctx, first.ID, TaskPatch{Lifecycle: &active}); err != nil {
		t.Fatal(err)
	}
	history, err := s.Activities(ctx, first.ID)
	if err != nil || len(history) != 2 || history[0].Kind != "lifecycle_changed" {
		t.Fatalf("history = %+v, %v", history, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	tasks, err := reopened.Tasks(ctx, work.ID, 0)
	if err != nil || len(tasks) != 2 || tasks[0].Title != "B" || tasks[1].Title != "A" || tasks[1].Lifecycle != active {
		t.Fatalf("tasks after restart = %+v, %v", tasks, err)
	}
}
