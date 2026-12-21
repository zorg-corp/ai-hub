package merge_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/merge"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestNewValidatesConfig(t *testing.T) {
	t.Parallel()
	valid := merge.Config{
		RepoRoot:   t.TempDir(),
		BaseBranch: "main",
		Checks:     [][]string{{"go", "test", "./..."}},
	}
	cases := []struct {
		name    string
		config  merge.Config
		wantErr bool
	}{
		{name: "valid", config: valid},
		{name: "workspace defaults to repository", config: merge.Config{RepoRoot: valid.RepoRoot, BaseBranch: "main"}},
		{name: "empty repository root", config: merge.Config{BaseBranch: "main"}, wantErr: true},
		{name: "empty base branch", config: merge.Config{RepoRoot: valid.RepoRoot}, wantErr: true},
		{name: "base branch with option", config: merge.Config{RepoRoot: valid.RepoRoot, BaseBranch: "-main"}, wantErr: true},
		{name: "base branch with traversal", config: merge.Config{RepoRoot: valid.RepoRoot, BaseBranch: "main..other"}, wantErr: true},
		{name: "empty check", config: merge.Config{RepoRoot: valid.RepoRoot, BaseBranch: "main", Checks: [][]string{{}}}, wantErr: true},
		{name: "blank check command", config: merge.Config{RepoRoot: valid.RepoRoot, BaseBranch: "main", Checks: [][]string{{"  "}}}, wantErr: true},
		{name: "null byte in check", config: merge.Config{RepoRoot: valid.RepoRoot, BaseBranch: "main", Checks: [][]string{{"go", "test\x00"}}}, wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			queue, err := merge.New(tc.config)
			if tc.wantErr {
				if !errors.Is(err, merge.ErrInvalidConfig) {
					t.Fatalf("error = %v, want %v", err, merge.ErrInvalidConfig)
				}
				if queue != nil {
					t.Fatal("queue returned for invalid configuration")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if queue == nil {
				t.Fatal("queue is nil")
			}
		})
	}
}

func TestSprintBranch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		sprint  string
		want    string
		wantErr bool
	}{
		{name: "valid", sprint: "sprint-01", want: "sprint/sprint-01"},
		{name: "long number", sprint: "sprint-123", want: "sprint/sprint-123"},
		{name: "missing digits", sprint: "sprint-1", wantErr: true},
		{name: "traversal", sprint: "../sprint-01", wantErr: true},
		{name: "empty", sprint: "", wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := merge.SprintBranch(model.SprintID(tc.sprint))
			if tc.wantErr {
				if !errors.Is(err, merge.ErrInvalidRequest) {
					t.Fatalf("error = %v, want %v", err, merge.ErrInvalidRequest)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("branch = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIntegrationWorktreePath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	want := filepath.Join(root, ".worktrees", "_integration")
	if got := merge.IntegrationWorktreePath(root); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}
