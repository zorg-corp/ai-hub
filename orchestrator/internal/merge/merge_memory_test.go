package merge_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/merge"
)

const memoryGraphFile = ".ai-workspace/memory/knowledge-graph.jsonl"

func newMemoryScenario(t *testing.T) *scenario {
	t.Helper()
	repository := initRepository(t)
	graphPath := filepath.Join(repository, memoryGraphFile)
	if err := os.MkdirAll(filepath.Dir(graphPath), 0o755); err != nil {
		t.Fatalf("create memory directory: %v", err)
	}
	writeFile(t, graphPath, "graph\n")
	runGit(t, repository, "add", memoryGraphFile)
	runGit(t, repository, "commit", "-m", "memory graph")
	return newScenarioFor(t, repository, "0001")
}

func TestMergeCommitsTaskChangesWithoutMemoryGraph(t *testing.T) {
	t.Parallel()
	sc := newMemoryScenario(t)
	writeFile(t, filepath.Join(sc.taskPath, memoryGraphFile), "graph updated\n")
	writeFile(t, filepath.Join(sc.taskPath, "task.txt"), "task\n")
	queue := sc.queueAllowingLocalCommits(t, [][]string{{"git", "rev-parse", "--is-inside-work-tree"}})
	result, err := queue.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
	if err != nil {
		t.Fatalf("merge error = %v, want nil", err)
	}
	if result.Outcome != merge.OutcomeMerged {
		t.Fatalf("outcome = %q, want %q (reason %q)", result.Outcome, merge.OutcomeMerged, result.Reason)
	}
	if got := runGit(t, sc.repo, "show", sc.taskBranch+":task.txt"); got != "task" {
		t.Fatalf("code file in task branch = %q, want %q", got, "task")
	}
	if got := runGit(t, sc.repo, "show", sc.taskBranch+":"+memoryGraphFile); got != "graph" {
		t.Fatalf("memory graph in task branch = %q, want %q", got, "graph")
	}
	if _, statErr := os.Stat(sc.taskPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("task worktree still exists: %v", statErr)
	}
}

func TestMergeIgnoresDirtyMemoryGraph(t *testing.T) {
	t.Parallel()
	sc := newMemoryScenario(t)
	sc.commitTask(t, "task.txt", "task\n")
	writeFile(t, filepath.Join(sc.taskPath, memoryGraphFile), "graph updated\n")
	queue := sc.queue(t, [][]string{{"git", "rev-parse", "--is-inside-work-tree"}})
	result, err := queue.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
	if err != nil {
		t.Fatalf("merge error = %v, want nil", err)
	}
	if result.Outcome != merge.OutcomeMerged {
		t.Fatalf("outcome = %q, want %q (reason %q)", result.Outcome, merge.OutcomeMerged, result.Reason)
	}
	if got := runGit(t, sc.repo, "show", sc.sprintBranch+":task.txt"); got != "task" {
		t.Fatalf("code file in sprint branch = %q, want %q", got, "task")
	}
	if got := runGit(t, sc.repo, "show", sc.sprintBranch+":"+memoryGraphFile); got != "graph" {
		t.Fatalf("memory graph in sprint branch = %q, want %q", got, "graph")
	}
	if _, statErr := os.Stat(sc.taskPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("task worktree still exists: %v", statErr)
	}
}

func TestMergeRejectsCodeChangesWithDirtyMemoryGraph(t *testing.T) {
	t.Parallel()
	sc := newMemoryScenario(t)
	writeFile(t, filepath.Join(sc.taskPath, memoryGraphFile), "graph updated\n")
	writeFile(t, filepath.Join(sc.taskPath, "task.txt"), "task\n")
	queue := sc.queue(t, [][]string{{"git", "rev-parse", "--is-inside-work-tree"}})
	_, err := queue.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
	if !errors.Is(err, merge.ErrDirtyWorktree) {
		t.Fatalf("merge error = %v, want %v", err, merge.ErrDirtyWorktree)
	}
}
