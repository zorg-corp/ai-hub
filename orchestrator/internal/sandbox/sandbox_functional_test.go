package sandbox_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/sandbox"
)

func TestCreateProvisionsBranchAndWorktree(t *testing.T) {
	t.Parallel()
	repository := initRepository(t)
	wt := sandbox.GitWorktreeSandbox{RepoRoot: repository, BaseBranch: "main", KeepBranch: true}

	spec, err := wt.Create(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("create worktree: %v", err)
	}
	if spec.Sprint != "sprint-01" {
		t.Fatalf("sprint = %q, want %q", spec.Sprint, "sprint-01")
	}
	if spec.Task != "0001" {
		t.Fatalf("task = %q, want %q", spec.Task, "0001")
	}
	if spec.Branch != "feat/sprint-01/0001" {
		t.Fatalf("branch = %q, want %q", spec.Branch, "feat/sprint-01/0001")
	}
	wantPath := filepath.Join(repository, ".worktrees", "wt-sprint-01-0001")
	if spec.Path != wantPath {
		t.Fatalf("path = %q, want %q", spec.Path, wantPath)
	}
	if got := readFile(t, filepath.Join(spec.Path, "README.md")); got != "seed\n" {
		t.Fatalf("worktree content = %q, want %q", got, "seed\n")
	}
	if !branchExists(t, repository, spec.Branch) {
		t.Fatalf("branch %s was not created", spec.Branch)
	}
	base := runGit(t, repository, "rev-parse", "main")
	branch := runGit(t, repository, "rev-parse", spec.Branch)
	if base != branch {
		t.Fatalf("branch commit = %s, want base commit %s", branch, base)
	}
	if got := runGit(t, repository, "rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Fatalf("repository branch = %q, want %q", got, "main")
	}
	if got := readFile(t, filepath.Join(repository, "README.md")); got != "seed\n" {
		t.Fatalf("repository content = %q, want %q", got, "seed\n")
	}
}

func TestRemoveCleansWorktree(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		keepBranch bool
	}{
		{name: "removes task branch", keepBranch: false},
		{name: "keeps task branch", keepBranch: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repository := initRepository(t)
			base := runGit(t, repository, "rev-parse", "main")
			runGit(t, repository, "branch", "sprint/sprint-01", base)
			wt := sandbox.GitWorktreeSandbox{RepoRoot: repository, BaseBranch: "main", KeepBranch: tc.keepBranch}
			spec, err := wt.Create(t.Context(), "sprint-01", "0001")
			if err != nil {
				t.Fatalf("create worktree: %v", err)
			}
			if err := wt.Remove(t.Context(), spec); err != nil {
				t.Fatalf("remove worktree: %v", err)
			}
			if _, err := os.Stat(spec.Path); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("worktree path still exists: %v", err)
			}
			if got := branchExists(t, repository, spec.Branch); got != tc.keepBranch {
				t.Fatalf("branch exists = %t, want %t", got, tc.keepBranch)
			}
			if got := runGit(t, repository, "rev-parse", "main"); got != base {
				t.Fatalf("base branch moved from %s to %s", base, got)
			}
			if !branchExists(t, repository, "sprint/sprint-01") {
				t.Fatal("sprint branch was removed")
			}
			if got := runGit(t, repository, "status", "--porcelain"); got != "" {
				t.Fatalf("repository is dirty: %q", got)
			}
			if got := runGit(t, repository, "rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
				t.Fatalf("repository branch = %q, want %q", got, "main")
			}
			worktrees := runGit(t, repository, "worktree", "list", "--porcelain")
			if strings.Contains(worktrees, spec.Path) {
				t.Fatalf("worktree list still contains %s:\n%s", spec.Path, worktrees)
			}
			runGit(t, repository, "fsck", "--no-progress", "--strict")
		})
	}
}
