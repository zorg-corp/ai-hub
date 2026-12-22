package merge

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newMemoryRepository(t *testing.T) string {
	t.Helper()
	repository := t.TempDir()
	runMemoryFixtureGit(t, repository, "init", "-b", "main")
	runMemoryFixtureGit(t, repository, "config", "user.name", "Memory Test")
	runMemoryFixtureGit(t, repository, "config", "user.email", "memory@example.com")
	writeMemoryFixture(t, filepath.Join(repository, "code.txt"), "seed\n")
	writeMemoryFixture(t, filepath.Join(repository, memoryPath, "knowledge-graph.jsonl"), "graph\n")
	runMemoryFixtureGit(t, repository, "add", ".")
	runMemoryFixtureGit(t, repository, "commit", "-m", "init")
	return repository
}

func runMemoryFixtureGit(t *testing.T, dir string, args ...string) string {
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

func writeMemoryFixture(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create directory for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestIsDirtyIgnoresMemoryChanges(t *testing.T) {
	repository := newMemoryRepository(t)
	queue, err := New(Config{RepoRoot: repository, BaseBranch: "main"})
	if err != nil {
		t.Fatalf("create merge queue: %v", err)
	}
	graphPath := filepath.Join(repository, memoryPath, "knowledge-graph.jsonl")
	writeMemoryFixture(t, graphPath, "graph updated\n")
	writeMemoryFixture(t, filepath.Join(repository, memoryPath, "notes.jsonl"), "note\n")
	runMemoryFixtureGit(t, repository, "add", filepath.Join(memoryPath, "knowledge-graph.jsonl"))
	dirty, err := queue.isDirty(t.Context(), repository)
	if err != nil {
		t.Fatalf("check dirty state: %v", err)
	}
	if dirty {
		t.Fatal("memory changes reported as dirty worktree")
	}
	writeMemoryFixture(t, filepath.Join(repository, "code.txt"), "updated\n")
	dirty, err = queue.isDirty(t.Context(), repository)
	if err != nil {
		t.Fatalf("check dirty state after code change: %v", err)
	}
	if !dirty {
		t.Fatal("code change was not reported as dirty worktree")
	}
}

func TestCommitTaskChangesExcludesMemoryGraph(t *testing.T) {
	repository := newMemoryRepository(t)
	queue, err := New(Config{RepoRoot: repository, BaseBranch: "main", AllowLocalCommits: true})
	if err != nil {
		t.Fatalf("create merge queue: %v", err)
	}
	graphPath := filepath.Join(repository, memoryPath, "knowledge-graph.jsonl")
	writeMemoryFixture(t, graphPath, "graph updated\n")
	runMemoryFixtureGit(t, repository, "add", filepath.Join(memoryPath, "knowledge-graph.jsonl"))
	writeMemoryFixture(t, filepath.Join(repository, "code.txt"), "updated\n")
	if err := queue.commitTaskChanges(t.Context(), repository, "sprint-01", "0001"); err != nil {
		t.Fatalf("commit task changes: %v", err)
	}
	if got := runMemoryFixtureGit(t, repository, "show", "HEAD:"+filepath.Join(memoryPath, "knowledge-graph.jsonl")); got != "graph" {
		t.Fatalf("memory graph in commit = %q, want %q", got, "graph")
	}
	if got := runMemoryFixtureGit(t, repository, "show", "HEAD:code.txt"); got != "updated" {
		t.Fatalf("code file in commit = %q, want %q", got, "updated")
	}
	if got := runMemoryFixtureGit(t, repository, "status", "--porcelain"); got != "" {
		t.Fatalf("worktree is dirty after commit: %q", got)
	}
}
