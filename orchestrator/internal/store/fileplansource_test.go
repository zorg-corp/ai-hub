package store_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

func writePlanStatementFile(t *testing.T, root string, directory model.SprintID, header model.SprintID, statement model.TaskID) {
	t.Helper()
	dir := filepath.Join(root, ".ai-workspace", "reports", string(directory), "statements")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create statements directory: %v", err)
	}
	content := fmt.Sprintf("---\nsprint: %q\nstatement: %q\n---\n# Statement %s\n", string(header), string(statement), string(statement))
	path := filepath.Join(dir, string(statement)+"-statement.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write statement file: %v", err)
	}
}

func writePlanFeedbackFile(t *testing.T, root string, sprint model.SprintID, statement model.TaskID, name string, content string) {
	t.Helper()
	dir := filepath.Join(root, ".ai-workspace", "plan", string(sprint), string(statement))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create feedback directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write feedback file: %v", err)
	}
}

func feedbackJSON(id string, sprint model.SprintID, statement model.TaskID) string {
	return fmt.Sprintf(`{"feedback_id":%q,"sprint":%q,"statement":%q,"answers":{"q1":"postgres"},"prompt":"","approved":false}`+"\n", id, string(sprint), string(statement))
}

func TestFilePlanSourcePending(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		setup   func(t *testing.T, root string)
		wantErr bool
		verify  func(t *testing.T, commands []plan.Command)
	}{
		{
			name: "finds statements and feedback",
			setup: func(t *testing.T, root string) {
				writePlanStatementFile(t, root, "sprint-02", "sprint-02", "0001")
				writePlanFeedbackFile(t, root, "sprint-02", "0001", "feedback-0001.json", feedbackJSON("fb-1", "sprint-02", "0001"))
			},
			verify: func(t *testing.T, commands []plan.Command) {
				t.Helper()
				if len(commands) != 2 {
					t.Fatalf("command count = %d, want 2", len(commands))
				}
				statement := commands[0]
				if statement.Kind != plan.CommandStatement || statement.Sprint != "sprint-02" || statement.Statement != "0001" {
					t.Fatalf("unexpected statement command: %#v", statement)
				}
				if statement.Path != ".ai-workspace/reports/sprint-02/statements/0001-statement.md" {
					t.Fatalf("statement path = %q", statement.Path)
				}
				if statement.CommandID != "statement:sprint-02/0001" {
					t.Fatalf("statement command id = %q", statement.CommandID)
				}
				feedback := commands[1]
				if feedback.Kind != plan.CommandFeedback || feedback.Feedback == nil || feedback.Feedback.ID != "fb-1" {
					t.Fatalf("unexpected feedback command: %#v", feedback)
				}
				if feedback.Path != ".ai-workspace/plan/sprint-02/0001/feedback-0001.json" {
					t.Fatalf("feedback path = %q", feedback.Path)
				}
				if feedback.CommandID != "feedback:sprint-02/0001/fb-1" {
					t.Fatalf("feedback command id = %q", feedback.CommandID)
				}
			},
		},
		{
			name: "rejects feedback from another sprint",
			setup: func(t *testing.T, root string) {
				writePlanStatementFile(t, root, "sprint-02", "sprint-02", "0001")
				writePlanFeedbackFile(t, root, "sprint-02", "0001", "feedback-0001.json", feedbackJSON("fb-1", "sprint-01", "0001"))
			},
			wantErr: true,
		},
		{
			name: "rejects feedback for another statement",
			setup: func(t *testing.T, root string) {
				writePlanStatementFile(t, root, "sprint-02", "sprint-02", "0001")
				writePlanFeedbackFile(t, root, "sprint-02", "0001", "feedback-0001.json", feedbackJSON("fb-1", "sprint-02", "0002"))
			},
			wantErr: true,
		},
		{
			name: "rejects corrupted feedback",
			setup: func(t *testing.T, root string) {
				writePlanStatementFile(t, root, "sprint-02", "sprint-02", "0001")
				writePlanFeedbackFile(t, root, "sprint-02", "0001", "feedback-0001.json", `{"feedback_id":`)
			},
			wantErr: true,
		},
		{
			name: "rejects statement from another sprint",
			setup: func(t *testing.T, root string) {
				writePlanStatementFile(t, root, "sprint-02", "sprint-01", "0001")
			},
			wantErr: true,
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			testCase.setup(t, root)
			source, err := store.NewFilePlanSource(root)
			if err != nil {
				t.Fatalf("new plan source: %v", err)
			}
			commands, err := source.Pending(context.Background(), "sprint-02")
			if testCase.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("pending: %v", err)
			}
			testCase.verify(t, commands)
		})
	}
}

func TestFilePlanSourceWriteFeedback(t *testing.T) {
	t.Parallel()
	firstPath := ".ai-workspace/plan/sprint-02/0001/feedback-0001.json"
	secondPath := ".ai-workspace/plan/sprint-02/0001/feedback-0002.json"
	valid := plan.Feedback{ID: "fb-1", Sprint: "sprint-02", Statement: "0001", Answers: map[string]string{"q1": "postgres"}}
	cases := []struct {
		name      string
		feedbacks []plan.Feedback
		wantPaths []string
		wantFiles []string
		wantErr   bool
	}{
		{
			name: "repeated id is idempotent",
			feedbacks: []plan.Feedback{
				valid,
				valid,
			},
			wantPaths: []string{firstPath, firstPath},
			wantFiles: []string{"feedback-0001.json"},
		},
		{
			name: "distinct ids allocate new files",
			feedbacks: []plan.Feedback{
				valid,
				{ID: "fb-2", Sprint: "sprint-02", Statement: "0001", Approved: true},
			},
			wantPaths: []string{firstPath, secondPath},
			wantFiles: []string{"feedback-0001.json", "feedback-0002.json"},
		},
		{
			name:      "invalid sprint rejected",
			feedbacks: []plan.Feedback{{ID: "fb-1", Sprint: "sprint-2", Statement: "0001"}},
			wantErr:   true,
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			source, err := store.NewFilePlanSource(root)
			if err != nil {
				t.Fatalf("new plan source: %v", err)
			}
			paths := make([]string, 0, len(testCase.feedbacks))
			for _, feedback := range testCase.feedbacks {
				path, err := source.WriteFeedback(context.Background(), feedback)
				if testCase.wantErr {
					if err == nil {
						t.Fatal("expected error, got nil")
					}
					return
				}
				if err != nil {
					t.Fatalf("write feedback: %v", err)
				}
				paths = append(paths, path)
			}
			if !slices.Equal(paths, testCase.wantPaths) {
				t.Fatalf("paths = %v, want %v", paths, testCase.wantPaths)
			}
			dir := filepath.Join(root, ".ai-workspace", "plan", "sprint-02", "0001")
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatalf("read feedback directory: %v", err)
			}
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			slices.Sort(names)
			if !slices.Equal(names, testCase.wantFiles) {
				t.Fatalf("files = %v, want %v", names, testCase.wantFiles)
			}
		})
	}
}
