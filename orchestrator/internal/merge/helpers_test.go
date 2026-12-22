package merge_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/merge"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/sandbox"
)

type scenario struct {
	repo         string
	task         model.TaskID
	sprintBranch string
	taskBranch   string
	taskPath     string
	taskHead     string
}

func newScenario(t *testing.T) *scenario {
	t.Helper()
	return newScenarioFor(t, initRepository(t), "0001")
}

func newScenarioFor(t *testing.T, repo string, task model.TaskID) *scenario {
	t.Helper()
	worktrees := sandbox.GitWorktreeSandbox{RepoRoot: repo, BaseBranch: "main", KeepBranch: true}
	spec, err := worktrees.Create(t.Context(), "sprint-01", task)
	if err != nil {
		t.Fatalf("create task worktree: %v", err)
	}
	return &scenario{
		repo:         repo,
		task:         task,
		sprintBranch: "sprint/sprint-01",
		taskBranch:   spec.Branch,
		taskPath:     spec.Path,
	}
}

func (sc *scenario) commitTask(t *testing.T, file string, content string) {
	t.Helper()
	writeFile(t, filepath.Join(sc.taskPath, file), content)
	runGit(t, sc.taskPath, "add", file)
	runGit(t, sc.taskPath, "commit", "-m", "task "+file)
	sc.taskHead = runGit(t, sc.taskPath, "rev-parse", "HEAD")
}

func (sc *scenario) commitSprint(t *testing.T, file string, content string) {
	t.Helper()
	if !branchExists(t, sc.repo, sc.sprintBranch) {
		runGit(t, sc.repo, "branch", sc.sprintBranch, "main")
	}
	helper := filepath.Join(t.TempDir(), "sprint-helper")
	runGit(t, sc.repo, "worktree", "add", helper, sc.sprintBranch)
	writeFile(t, filepath.Join(helper, file), content)
	runGit(t, helper, "add", file)
	runGit(t, helper, "commit", "-m", "sprint "+file)
	runGit(t, sc.repo, "worktree", "remove", helper)
}

func (sc *scenario) queue(t *testing.T, checks [][]string, environment ...string) *merge.Queue {
	t.Helper()
	return sc.queueWithBranchRetention(t, checks, true, environment...)
}

func (sc *scenario) queueWithBranchRetention(t *testing.T, checks [][]string, keepTaskBranches bool, environment ...string) *merge.Queue {
	t.Helper()
	queue, err := merge.New(merge.Config{
		RepoRoot:         sc.repo,
		WorkspaceRoot:    sc.repo,
		BaseBranch:       "main",
		Checks:           checks,
		KeepTaskBranches: keepTaskBranches,
		EnvAllowlist:     []string{"PATH", "HOME"},
		Env:              environment,
		KillGrace:        time.Second,
		CheckTimeout:     30 * time.Second,
	})
	if err != nil {
		t.Fatalf("create merge queue: %v", err)
	}
	return queue
}

func (sc *scenario) queueAllowingLocalCommits(t *testing.T, checks [][]string) *merge.Queue {
	t.Helper()
	queue, err := merge.New(merge.Config{
		RepoRoot:          sc.repo,
		WorkspaceRoot:     sc.repo,
		BaseBranch:        "main",
		Checks:            checks,
		KeepTaskBranches:  true,
		AllowLocalCommits: true,
		EnvAllowlist:      []string{"PATH", "HOME"},
		KillGrace:         time.Second,
		CheckTimeout:      30 * time.Second,
	})
	if err != nil {
		t.Fatalf("create merge queue: %v", err)
	}
	return queue
}

func initRepository(t *testing.T) string {
	t.Helper()
	repository := t.TempDir()
	runGit(t, repository, "init", "-b", "main")
	runGit(t, repository, "config", "user.name", "Merge Test")
	runGit(t, repository, "config", "user.email", "merge@example.com")
	writeFile(t, filepath.Join(repository, "README.md"), "seed\n")
	runGit(t, repository, "add", "README.md")
	runGit(t, repository, "commit", "-m", "init")
	return repository
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
	)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(stdout.String())
}

func branchExists(t *testing.T, repository string, branch string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	command.Dir = repository
	command.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
	)
	err := command.Run()
	if err == nil {
		return true
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false
	}
	t.Fatalf("check branch %s: %v", branch, err)
	return false
}

func worktreeRegistered(t *testing.T, repository string, path string) bool {
	t.Helper()
	for _, line := range strings.Split(runGit(t, repository, "worktree", "list", "--porcelain"), "\n") {
		if strings.TrimPrefix(line, "worktree ") == filepath.Clean(path) {
			return true
		}
	}
	return false
}

func gitOperationInProgress(t *testing.T, dir string) bool {
	t.Helper()
	for _, marker := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD"} {
		resolved := runGit(t, dir, "rev-parse", "--git-path", marker)
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(dir, resolved)
		}
		if _, err := os.Stat(resolved); err == nil {
			return true
		}
	}
	return false
}

func testExecutable(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	return path
}

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}
