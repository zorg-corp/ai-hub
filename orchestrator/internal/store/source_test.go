package store_test

import (
	"context"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

func TestTasks(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		sprint  model.SprintID
		cancel  bool
		wantIDs []model.TaskID
		wantErr bool
	}{
		{
			name:    "parses valid tasks and ignores foreign files",
			sprint:  "sprint-01",
			wantIDs: []model.TaskID{"0001", "0002", "0003"},
		},
		{
			name:    "missing sprint gives empty set",
			sprint:  "sprint-02",
			wantIDs: []model.TaskID{},
		},
		{
			name:    "invalid sprint",
			sprint:  "sprint-1",
			wantErr: true,
		},
		{
			name:    "canceled context",
			sprint:  "sprint-01",
			cancel:  true,
			wantErr: true,
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			root := newWorkspace(t)
			source, err := store.NewFileTaskSource(root)
			if err != nil {
				t.Fatalf("new source: %v", err)
			}
			ctx := context.Background()
			if testCase.cancel {
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = canceled
			}
			tasks, err := source.Tasks(ctx, testCase.sprint)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("tasks: %v", err)
			}
			ids := make([]model.TaskID, 0, len(tasks))
			for _, task := range tasks {
				ids = append(ids, task.ID)
			}
			if len(ids) != len(testCase.wantIDs) {
				t.Fatalf("unexpected task count: want %v, got %v", testCase.wantIDs, ids)
			}
			for index := range ids {
				if ids[index] != testCase.wantIDs[index] {
					t.Fatalf("unexpected task order: want %v, got %v", testCase.wantIDs, ids)
				}
			}
			if len(testCase.wantIDs) == 0 {
				return
			}
			first := tasks[0]
			if first.Title != "Alpha task" || first.Role != model.RoleCoder || first.Status != model.StatusPending {
				t.Fatalf("unexpected first task: %#v", first)
			}
			if first.ReportPath != ".ai-workspace/reports/sprint-01/coder/0001-alpha.md" {
				t.Fatalf("unexpected report path: %q", first.ReportPath)
			}
			if first.StatementPath != ".ai-workspace/reports/sprint-01/statements/0001-statement.md" {
				t.Fatalf("unexpected statement path: %q", first.StatementPath)
			}
			second := tasks[1]
			if len(second.DependsOn) != 1 || second.DependsOn[0] != "0001" {
				t.Fatalf("unexpected dependencies: %#v", second.DependsOn)
			}
			third := tasks[2]
			if third.Role != model.RoleTester {
				t.Fatalf("unexpected role: %q", third.Role)
			}
			if len(third.DependsOn) != 1 || third.DependsOn[0] != "0002" {
				t.Fatalf("unexpected dependencies: %#v", third.DependsOn)
			}
		})
	}
}

func TestStatements(t *testing.T) {
	t.Parallel()
	root := newWorkspace(t)
	source, err := store.NewFileTaskSource(root)
	if err != nil {
		t.Fatalf("new source: %v", err)
	}
	statements, err := source.Statements(context.Background(), "sprint-01")
	if err != nil {
		t.Fatalf("statements: %v", err)
	}
	if len(statements) != 1 {
		t.Fatalf("unexpected statement count: %d", len(statements))
	}
	statement := statements[0]
	if statement.ID != "0001" || statement.Sprint != "sprint-01" {
		t.Fatalf("unexpected statement: %#v", statement)
	}
	if statement.Path != ".ai-workspace/reports/sprint-01/statements/0001-statement.md" {
		t.Fatalf("unexpected statement path: %q", statement.Path)
	}
	empty, err := source.Statements(context.Background(), "sprint-02")
	if err != nil {
		t.Fatalf("statements for missing sprint: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected no statements, got %d", len(empty))
	}
}
