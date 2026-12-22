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

func TestEnsureIsIdempotent(t *testing.T) {
	t.Parallel()
	repository := initRepository(t)
	wt := sandbox.GitWorktreeSandbox{RepoRoot: repository, BaseBranch: "main", KeepBranch: true}

	first, err := wt.Ensure(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("first ensure: %v", err)
	}
	marker := filepath.Join(first.Path, "marker.txt")
	writeFile(t, marker, "keep\n")
	head := runGit(t, repository, "rev-parse", first.Branch)

	second, err := wt.Ensure(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if second != first {
		t.Fatalf("second spec = %+v, want %+v", second, first)
	}
	if got := readFile(t, marker); got != "keep\n" {
		t.Fatalf("marker content = %q, want %q", got, "keep\n")
	}
	if got := runGit(t, repository, "rev-parse", first.Branch); got != head {
		t.Fatalf("branch moved from %s to %s", head, got)
	}
	if got := countPaths(worktreeListPaths(t, repository), first.Path); got != 1 {
		t.Fatalf("worktree %s registered %d times, want 1", first.Path, got)
	}
}

func TestEnsureRecreatesWorktreeAfterPrune(t *testing.T) {
	t.Parallel()
	repository := initRepository(t)
	wt := sandbox.GitWorktreeSandbox{RepoRoot: repository, BaseBranch: "main", KeepBranch: true}

	spec, err := wt.Ensure(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("ensure worktree: %v", err)
	}
	writeFile(t, filepath.Join(spec.Path, "task.txt"), "task\n")
	runGit(t, spec.Path, "add", "task.txt")
	runGit(t, spec.Path, "commit", "-m", "task work")
	branchHead := runGit(t, repository, "rev-parse", spec.Branch)
	if branchHead == runGit(t, repository, "rev-parse", "main") {
		t.Fatal("task branch did not advance beyond base")
	}

	if err := os.RemoveAll(spec.Path); err != nil {
		t.Fatalf("remove worktree directory: %v", err)
	}
	runGit(t, repository, "worktree", "prune")

	recreated, err := wt.Ensure(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("ensure after prune: %v", err)
	}
	if recreated != spec {
		t.Fatalf("recreated spec = %+v, want %+v", recreated, spec)
	}
	if !branchExists(t, repository, spec.Branch) {
		t.Fatalf("branch %s was not reused", spec.Branch)
	}
	if got := runGit(t, repository, "rev-parse", spec.Branch); got != branchHead {
		t.Fatalf("branch commit = %s, want reused %s", got, branchHead)
	}
	if got := runGit(t, recreated.Path, "rev-parse", "HEAD"); got != branchHead {
		t.Fatalf("worktree head = %s, want %s", got, branchHead)
	}
	if got := readFile(t, filepath.Join(recreated.Path, "task.txt")); got != "task\n" {
		t.Fatalf("worktree content = %q, want %q", got, "task\n")
	}
	if got := countPaths(worktreeListPaths(t, repository), spec.Path); got != 1 {
		t.Fatalf("worktree %s registered %d times, want 1", spec.Path, got)
	}
}

func TestEnsureLeavesNoGhostWorktrees(t *testing.T) {
	t.Parallel()
	repository := initRepository(t)
	wt := sandbox.GitWorktreeSandbox{RepoRoot: repository, BaseBranch: "main", KeepBranch: false}

	spec, err := wt.Ensure(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("ensure worktree: %v", err)
	}
	if err := wt.Remove(t.Context(), spec); err != nil {
		t.Fatalf("remove worktree: %v", err)
	}
	if _, err := os.Stat(spec.Path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("worktree path still exists: %v", err)
	}
	if got := countPaths(worktreeListPaths(t, repository), spec.Path); got != 0 {
		t.Fatalf("removed worktree %s is still registered %d times", spec.Path, got)
	}
	if branchExists(t, repository, spec.Branch) {
		t.Fatalf("branch %s was not deleted", spec.Branch)
	}

	recreated, err := wt.Ensure(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("ensure after removal: %v", err)
	}
	if recreated != spec {
		t.Fatalf("recreated spec = %+v, want %+v", recreated, spec)
	}
	if got := countPaths(worktreeListPaths(t, repository), spec.Path); got != 1 {
		t.Fatalf("worktree %s registered %d times, want 1", spec.Path, got)
	}
	if !branchExists(t, repository, spec.Branch) {
		t.Fatalf("branch %s was not recreated", spec.Branch)
	}
	if got := readFile(t, filepath.Join(recreated.Path, "README.md")); got != "seed\n" {
		t.Fatalf("worktree content = %q, want %q", got, "seed\n")
	}
}

func worktreeListPaths(t *testing.T, repository string) []string {
	t.Helper()
	var paths []string
	for _, line := range strings.Split(runGit(t, repository, "worktree", "list", "--porcelain"), "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			paths = append(paths, filepath.Clean(path))
		}
	}
	return paths
}

func countPaths(paths []string, target string) int {
	count := 0
	for _, path := range paths {
		if path == filepath.Clean(target) {
			count++
		}
	}
	return count
}
