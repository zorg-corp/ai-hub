package sandbox_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/sandbox"
)

func TestBranchName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		sprint  model.SprintID
		task    model.TaskID
		want    string
		wantErr error
	}{
		{name: "valid", sprint: "sprint-01", task: "0001", want: "feat/sprint-01/0001"},
		{name: "long identifiers", sprint: "sprint-123", task: "123456", want: "feat/sprint-123/123456"},
		{name: "short sprint", sprint: "sprint-1", task: "0001", wantErr: sandbox.ErrInvalidSprint},
		{name: "sprint traversal", sprint: "sprint-01/../sprint-02", task: "0001", wantErr: sandbox.ErrInvalidSprint},
		{name: "sprint space", sprint: "sprint-01 ", task: "0001", wantErr: sandbox.ErrInvalidSprint},
		{name: "short task", sprint: "sprint-01", task: "001", wantErr: sandbox.ErrInvalidTask},
		{name: "empty task", sprint: "sprint-01", task: "", wantErr: sandbox.ErrInvalidTask},
		{name: "task traversal", sprint: "sprint-01", task: "../0001", wantErr: sandbox.ErrInvalidTask},
		{name: "task equals sprint", sprint: "sprint-01", task: "sprint-01", wantErr: sandbox.ErrInvalidTask},
		{name: "foreign sprint", sprint: "sprint-01", task: "sprint-02/0001", wantErr: sandbox.ErrForeignSprint},
		{name: "foreign sprint prefix", sprint: "sprint-01", task: "sprint-010/0001", wantErr: sandbox.ErrForeignSprint},
		{name: "same sprint reference", sprint: "sprint-01", task: "sprint-01/0001", wantErr: sandbox.ErrInvalidTask},
		{name: "shell metacharacters", sprint: "sprint-01", task: "0001;rm -rf /", wantErr: sandbox.ErrInvalidTask},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := sandbox.BranchName(tc.sprint, tc.task)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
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

func TestWorktreeNameAndPath(t *testing.T) {
	t.Parallel()
	repository := t.TempDir()
	cases := []struct {
		name    string
		sprint  model.SprintID
		task    model.TaskID
		want    string
		wantErr error
	}{
		{name: "valid", sprint: "sprint-01", task: "0001", want: "wt-sprint-01-0001"},
		{name: "long identifiers", sprint: "sprint-123", task: "123456", want: "wt-sprint-123-123456"},
		{name: "invalid sprint", sprint: "sprint-1", task: "0001", wantErr: sandbox.ErrInvalidSprint},
		{name: "task traversal", sprint: "sprint-01", task: "../../0001", wantErr: sandbox.ErrInvalidTask},
		{name: "foreign sprint", sprint: "sprint-01", task: "sprint-02/0001", wantErr: sandbox.ErrForeignSprint},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			name, err := sandbox.WorktreeName(tc.sprint, tc.task)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("name error = %v, want %v", err, tc.wantErr)
				}
				if _, pathErr := sandbox.WorktreePath(repository, tc.sprint, tc.task); !errors.Is(pathErr, tc.wantErr) {
					t.Fatalf("path error = %v, want %v", pathErr, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected name error: %v", err)
			}
			if name != tc.want {
				t.Fatalf("name = %q, want %q", name, tc.want)
			}
			path, err := sandbox.WorktreePath(repository, tc.sprint, tc.task)
			if err != nil {
				t.Fatalf("unexpected path error: %v", err)
			}
			wantPath := filepath.Join(repository, ".worktrees", tc.want)
			if path != wantPath {
				t.Fatalf("path = %q, want %q", path, wantPath)
			}
		})
	}
}

func TestWorktreePathRejectsEmptyRoot(t *testing.T) {
	t.Parallel()
	if _, err := sandbox.WorktreePath("  ", "sprint-01", "0001"); !errors.Is(err, sandbox.ErrInvalidRepoRoot) {
		t.Fatalf("error = %v, want %v", err, sandbox.ErrInvalidRepoRoot)
	}
}

func TestCreateRejectsExistingState(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		prepare func(t *testing.T, repository string, path string)
		wantErr error
		verify  func(t *testing.T, repository string, path string)
	}{
		{
			name: "existing branch",
			prepare: func(t *testing.T, repository string, path string) {
				runGit(t, repository, "branch", "feat/sprint-01/0001")
			},
			wantErr: sandbox.ErrBranchExists,
			verify: func(t *testing.T, repository string, path string) {
				if !branchExists(t, repository, "feat/sprint-01/0001") {
					t.Fatal("existing branch was removed")
				}
				if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("worktree path unexpectedly exists: %v", err)
				}
			},
		},
		{
			name: "existing directory",
			prepare: func(t *testing.T, repository string, path string) {
				if err := os.MkdirAll(path, 0o755); err != nil {
					t.Fatalf("create directory: %v", err)
				}
				writeFile(t, filepath.Join(path, "marker.txt"), "keep\n")
			},
			wantErr: sandbox.ErrPathExists,
			verify: func(t *testing.T, repository string, path string) {
				if got := readFile(t, filepath.Join(path, "marker.txt")); got != "keep\n" {
					t.Fatalf("marker content = %q, want %q", got, "keep\n")
				}
				if branchExists(t, repository, "feat/sprint-01/0001") {
					t.Fatal("branch was created despite path conflict")
				}
			},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repository := initRepository(t)
			path := filepath.Join(repository, ".worktrees", "wt-sprint-01-0001")
			tc.prepare(t, repository, path)
			wt := sandbox.GitWorktreeSandbox{RepoRoot: repository, BaseBranch: "main", KeepBranch: true}
			if _, err := wt.Create(t.Context(), "sprint-01", "0001"); !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			tc.verify(t, repository, path)
		})
	}
}

func TestCreateRejectsInvalidBaseBranch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		baseBranch string
	}{
		{name: "empty", baseBranch: ""},
		{name: "option injection", baseBranch: "--force"},
		{name: "space", baseBranch: "main branch"},
		{name: "revision syntax", baseBranch: "main~1"},
		{name: "traversal", baseBranch: "../main"},
		{name: "trailing slash", baseBranch: "main/"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wt := sandbox.GitWorktreeSandbox{RepoRoot: t.TempDir(), BaseBranch: tc.baseBranch, KeepBranch: true}
			if _, err := wt.Create(t.Context(), "sprint-01", "0001"); !errors.Is(err, sandbox.ErrInvalidBase) {
				t.Fatalf("error = %v, want %v", err, sandbox.ErrInvalidBase)
			}
		})
	}
}

func TestCreateRepeatedDoesNotDamageWorktree(t *testing.T) {
	t.Parallel()
	repository := initRepository(t)
	wt := sandbox.GitWorktreeSandbox{RepoRoot: repository, BaseBranch: "main", KeepBranch: true}
	spec, err := wt.Create(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("create worktree: %v", err)
	}
	marker := filepath.Join(spec.Path, "marker.txt")
	writeFile(t, marker, "keep\n")
	commit := runGit(t, repository, "rev-parse", spec.Branch)

	if _, err := wt.Create(t.Context(), "sprint-01", "0001"); !errors.Is(err, sandbox.ErrBranchExists) {
		t.Fatalf("error = %v, want %v", err, sandbox.ErrBranchExists)
	}
	if got := readFile(t, marker); got != "keep\n" {
		t.Fatalf("marker content = %q, want %q", got, "keep\n")
	}
	if got := runGit(t, repository, "rev-parse", spec.Branch); got != commit {
		t.Fatalf("branch moved from %s to %s", commit, got)
	}
}
