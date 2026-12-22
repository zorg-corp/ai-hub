package merge_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/merge"
)

func TestMergeOutcomes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		setup        func(t *testing.T, sc *scenario) [][]string
		wantOutcome  merge.Outcome
		wantWorktree bool
		verify       func(t *testing.T, sc *scenario, result merge.Result)
	}{
		{
			name: "rebase and fast-forward",
			setup: func(t *testing.T, sc *scenario) [][]string {
				sc.commitTask(t, "task.txt", "task\n")
				sc.commitSprint(t, "sprint.txt", "sprint\n")
				return [][]string{{"git", "merge-base", "--is-ancestor", sc.sprintBranch, "HEAD"}}
			},
			wantOutcome:  merge.OutcomeMerged,
			wantWorktree: false,
			verify: func(t *testing.T, sc *scenario, result merge.Result) {
				t.Helper()
				sprintHead := runGit(t, sc.repo, "rev-parse", sc.sprintBranch)
				taskHead := runGit(t, sc.repo, "rev-parse", sc.taskBranch)
				if sprintHead != taskHead {
					t.Fatalf("sprint head = %s, want task head %s", sprintHead, taskHead)
				}
				if got := runGit(t, sc.repo, "show", sc.sprintBranch+":task.txt"); got != "task" {
					t.Fatalf("task file in sprint branch = %q", got)
				}
				if got := runGit(t, sc.repo, "show", sc.sprintBranch+":sprint.txt"); got != "sprint" {
					t.Fatalf("sprint file in sprint branch = %q", got)
				}
				parent := runGit(t, sc.repo, "rev-parse", sc.taskBranch+"^")
				sprintParent := runGit(t, sc.repo, "rev-parse", sc.sprintBranch+"^")
				if parent != sprintParent {
					t.Fatalf("task branch parent = %s, want rebased parent %s", parent, sprintParent)
				}
				if !worktreeRegistered(t, sc.repo, result.IntegrationPath) {
					t.Fatalf("integration worktree %s is not registered", result.IntegrationPath)
				}
				if got := runGit(t, result.IntegrationPath, "rev-parse", "--abbrev-ref", "HEAD"); got != sc.sprintBranch {
					t.Fatalf("integration branch = %q, want %q", got, sc.sprintBranch)
				}
				if got := runGit(t, result.IntegrationPath, "status", "--porcelain"); got != "" {
					t.Fatalf("integration worktree is dirty: %q", got)
				}
				if got := runGit(t, sc.repo, "rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
					t.Fatalf("main checkout branch = %q, want main", got)
				}
				lockPath := filepath.Join(sc.repo, ".ai-workspace", ".locks", "git-merge.lock")
				if _, err := os.Stat(lockPath); err != nil {
					t.Fatalf("merge lock file was not created: %v", err)
				}
			},
		},
		{
			name: "checks failure keeps history",
			setup: func(t *testing.T, sc *scenario) [][]string {
				sc.commitTask(t, "task.txt", "task\n")
				return [][]string{{"git", "rev-parse", "--verify", "refs/heads/merge-missing-ref"}}
			},
			wantOutcome:  merge.OutcomeRework,
			wantWorktree: true,
			verify: func(t *testing.T, sc *scenario, result merge.Result) {
				t.Helper()
				if got := runGit(t, sc.taskPath, "rev-parse", "HEAD"); got != sc.taskHead {
					t.Fatalf("task head = %s, want unchanged %s", got, sc.taskHead)
				}
				if got := runGit(t, sc.repo, "rev-parse", sc.sprintBranch); got != runGit(t, sc.repo, "rev-parse", "main") {
					t.Fatalf("sprint branch moved to %s", got)
				}
				if len(result.Checks) != 1 {
					t.Fatalf("checks = %d, want 1", len(result.Checks))
				}
				if result.Checks[0].ExitCode == 0 {
					t.Fatal("failing check reported exit code 0")
				}
				if !strings.Contains(result.Reason, "exited with code") {
					t.Fatalf("reason = %q, want check exit code", result.Reason)
				}
			},
		},
		{
			name: "rebase conflict aborts and keeps worktree",
			setup: func(t *testing.T, sc *scenario) [][]string {
				sc.commitTask(t, "README.md", "task\n")
				sc.commitSprint(t, "README.md", "sprint\n")
				return [][]string{{"git", "status", "--porcelain"}}
			},
			wantOutcome:  merge.OutcomeRework,
			wantWorktree: true,
			verify: func(t *testing.T, sc *scenario, result merge.Result) {
				t.Helper()
				if got := runGit(t, sc.taskPath, "rev-parse", "HEAD"); got != sc.taskHead {
					t.Fatalf("task head = %s, want unchanged %s", got, sc.taskHead)
				}
				if got := runGit(t, sc.taskPath, "status", "--porcelain"); got != "" {
					t.Fatalf("task worktree is dirty after abort: %q", got)
				}
				if gitOperationInProgress(t, sc.taskPath) {
					t.Fatal("rebase is still in progress")
				}
				if got := runGit(t, result.IntegrationPath, "status", "--porcelain"); got != "" {
					t.Fatalf("integration worktree is dirty after rebase failure: %q", got)
				}
				if gitOperationInProgress(t, result.IntegrationPath) {
					t.Fatal("integration worktree has an unfinished operation after rebase failure")
				}
				if got := runGit(t, sc.repo, "show", sc.sprintBranch+":README.md"); got != "sprint" {
					t.Fatalf("sprint content = %q, want sprint", got)
				}
				if !strings.Contains(result.Reason, "rebase") {
					t.Fatalf("reason = %q, want rebase failure", result.Reason)
				}
			},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sc := newScenario(t)
			checks := tc.setup(t, sc)
			queue := sc.queue(t, checks)
			result, err := queue.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.Outcome != tc.wantOutcome {
				t.Fatalf("outcome = %q, want %q (reason %q)", result.Outcome, tc.wantOutcome, result.Reason)
			}
			if result.TaskPath != sc.taskPath {
				t.Fatalf("task path = %q, want %q", result.TaskPath, sc.taskPath)
			}
			_, statErr := os.Stat(sc.taskPath)
			if tc.wantWorktree {
				if statErr != nil {
					t.Fatalf("task worktree was removed: %v", statErr)
				}
				if !worktreeRegistered(t, sc.repo, sc.taskPath) {
					t.Fatalf("task worktree %s is not registered", sc.taskPath)
				}
			} else {
				if !errors.Is(statErr, fs.ErrNotExist) {
					t.Fatalf("task worktree still exists: %v", statErr)
				}
				if worktreeRegistered(t, sc.repo, sc.taskPath) {
					t.Fatalf("task worktree %s is still registered", sc.taskPath)
				}
			}
			tc.verify(t, sc, result)
			runGit(t, sc.repo, "fsck", "--no-progress", "--strict")
		})
	}
}

func TestMergeCommitsDirtyTaskWorktree(t *testing.T) {
	t.Parallel()
	sc := newScenario(t)
	writeFile(t, filepath.Join(sc.taskPath, "task.txt"), "task\n")
	queue := sc.queueAllowingLocalCommits(t, [][]string{{"git", "rev-parse", "--is-inside-work-tree"}})
	result, err := queue.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Outcome != merge.OutcomeMerged {
		t.Fatalf("outcome = %q, want %q (reason %q)", result.Outcome, merge.OutcomeMerged, result.Reason)
	}
	if got := runGit(t, sc.repo, "show", sc.sprintBranch+":task.txt"); got != "task" {
		t.Fatalf("sprint content = %q, want task", got)
	}
	if got := runGit(t, sc.repo, "log", "-1", "--format=%s", sc.taskBranch); got != "feat(sprint-01/0001): apply task changes" {
		t.Fatalf("commit subject = %q", got)
	}
	if _, statErr := os.Stat(sc.taskPath); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("task worktree still exists: %v", statErr)
	}
}

func TestMergeRejectsDirtyTaskWorktreeWithoutLocalCommits(t *testing.T) {
	t.Parallel()
	sc := newScenario(t)
	writeFile(t, filepath.Join(sc.taskPath, "task.txt"), "task\n")
	queue := sc.queue(t, [][]string{{"git", "rev-parse", "--is-inside-work-tree"}})
	_, err := queue.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
	if !errors.Is(err, merge.ErrDirtyWorktree) {
		t.Fatalf("merge error = %v, want %v", err, merge.ErrDirtyWorktree)
	}
}

func TestMergeSerializesConcurrentRequests(t *testing.T) {
	t.Parallel()
	repository := initRepository(t)
	scenarios := []*scenario{
		newScenarioFor(t, repository, "0001"),
		newScenarioFor(t, repository, "0002"),
		newScenarioFor(t, repository, "0003"),
	}
	contents := []string{"first", "second", "third"}
	for index, current := range scenarios {
		current.commitTask(t, contents[index]+".txt", contents[index]+"\n")
	}
	logPath := filepath.Join(t.TempDir(), "checks.log")
	executable := testExecutable(t)
	checks := [][]string{{executable, "-test.run=^TestMergeCheckRecorder$", "-test.count=1"}}
	shared := scenarios[0].queue(t, checks, "MERGE_CHECK_LOG="+logPath)
	separate := scenarios[2].queue(t, checks, "MERGE_CHECK_LOG="+logPath)
	queues := []*merge.Queue{shared, shared, separate}
	results := make([]merge.Result, len(scenarios))
	failures := make([]error, len(scenarios))
	var waitGroup sync.WaitGroup
	for index := range scenarios {
		index := index
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			results[index], failures[index] = queues[index].Merge(t.Context(), merge.Request{
				Sprint: "sprint-01",
				Task:   scenarios[index].task,
			})
		}()
	}
	waitGroup.Wait()
	for index := range scenarios {
		if failures[index] != nil {
			t.Fatalf("merge %s failed: %v", scenarios[index].task, failures[index])
		}
		if results[index].Outcome != merge.OutcomeMerged {
			t.Fatalf("merge %s outcome = %q, want %q", scenarios[index].task, results[index].Outcome, merge.OutcomeMerged)
		}
		if _, err := os.Stat(scenarios[index].taskPath); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("task worktree %s still exists: %v", scenarios[index].taskPath, err)
		}
	}
	for _, content := range contents {
		file := content + ".txt"
		if got := runGit(t, repository, "show", scenarios[0].sprintBranch+":"+file); got != content {
			t.Fatalf("%s in sprint branch = %q", file, got)
		}
	}
	lines := strings.Split(strings.TrimSpace(readFile(t, logPath)), "\n")
	want := []string{"start", "end", "start", "end", "start", "end"}
	if !slices.Equal(lines, want) {
		t.Fatalf("checks overlapped: %v", lines)
	}
}

func TestMergeCheckRecorder(t *testing.T) {
	logPath := os.Getenv("MERGE_CHECK_LOG")
	if logPath == "" {
		t.Skip("helper process only")
	}
	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open check log: %v", err)
	}
	if _, err := file.WriteString("start\n"); err != nil {
		t.Fatalf("write check log: %v", err)
	}
	if err := file.Sync(); err != nil {
		t.Fatalf("sync check log: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := file.WriteString("end\n"); err != nil {
		t.Fatalf("write check log: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close check log: %v", err)
	}
}

func TestMergeCancellationResetsIntegration(t *testing.T) {
	t.Parallel()
	sc := newScenario(t)
	sc.commitTask(t, "task.txt", "task\n")
	signal := filepath.Join(t.TempDir(), "check-started")
	integration := merge.IntegrationWorktreePath(sc.repo)
	executable := testExecutable(t)
	queue := sc.queue(t, [][]string{{executable, "-test.run=^TestMergeCheckBlock$", "-test.count=1"}},
		"MERGE_CHECK_BLOCK="+signal, "MERGE_CHECK_MARKER="+integration)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type outcome struct {
		result merge.Result
		err    error
	}
	completed := make(chan outcome, 1)
	go func() {
		result, err := queue.Merge(ctx, merge.Request{Sprint: "sprint-01", Task: sc.task})
		completed <- outcome{result: result, err: err}
	}()
	waitForFile(t, signal)
	if !gitOperationInProgress(t, integration) {
		t.Fatal("expected an unfinished operation in the integration worktree before cancellation")
	}
	cancel()
	first := <-completed
	if !errors.Is(first.err, context.Canceled) {
		t.Fatalf("merge error = %v, want context.Canceled", first.err)
	}
	if first.result.Outcome != merge.OutcomeBlocked {
		t.Fatalf("outcome = %q, want %q", first.result.Outcome, merge.OutcomeBlocked)
	}
	if _, statErr := os.Stat(integration); statErr == nil {
		if gitOperationInProgress(t, integration) {
			t.Fatal("integration worktree has an unfinished operation after cancellation")
		}
		if got := runGit(t, integration, "status", "--porcelain"); got != "" {
			t.Fatalf("integration worktree is dirty after cancellation: %q", got)
		}
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("integration worktree state is unexpected: %v", statErr)
	}
	retry := sc.queue(t, [][]string{{"git", "rev-parse", "--is-inside-work-tree"}})
	second, err := retry.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
	if err != nil {
		t.Fatalf("second merge: %v", err)
	}
	if second.Outcome != merge.OutcomeMerged {
		t.Fatalf("second outcome = %q, want %q (reason %q)", second.Outcome, merge.OutcomeMerged, second.Reason)
	}
	if got := runGit(t, sc.repo, "show", sc.sprintBranch+":task.txt"); got != "task" {
		t.Fatalf("sprint content = %q, want task", got)
	}
}

func TestMergeCheckBlock(t *testing.T) {
	signal := os.Getenv("MERGE_CHECK_BLOCK")
	if signal == "" {
		t.Skip("helper process only")
	}
	if target := os.Getenv("MERGE_CHECK_MARKER"); target != "" {
		head := runGit(t, target, "rev-parse", "HEAD")
		for _, name := range []string{"MERGE_HEAD", "ORIG_HEAD"} {
			path := runGit(t, target, "rev-parse", "--git-path", name)
			if !filepath.IsAbs(path) {
				path = filepath.Join(target, path)
			}
			writeFile(t, path, head+"\n")
		}
	}
	if err := os.WriteFile(signal, []byte("started\n"), 0o644); err != nil {
		t.Fatalf("write signal: %v", err)
	}
	time.Sleep(30 * time.Second)
}

func TestMergeTaskBranchRetention(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		keep bool
	}{
		{name: "deletes merged task branch", keep: false},
		{name: "keeps task branch", keep: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sc := newScenario(t)
			sc.commitTask(t, "task.txt", "task\n")
			queue := sc.queueWithBranchRetention(t, [][]string{{"git", "rev-parse", "--is-inside-work-tree"}}, tc.keep)
			result, err := queue.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result.Outcome != merge.OutcomeMerged {
				t.Fatalf("outcome = %q, want %q (reason %q)", result.Outcome, merge.OutcomeMerged, result.Reason)
			}
			if result.Reason != "" {
				t.Fatalf("reason = %q, want empty", result.Reason)
			}
			if _, statErr := os.Stat(sc.taskPath); !errors.Is(statErr, fs.ErrNotExist) {
				t.Fatalf("task worktree still exists: %v", statErr)
			}
			if got := branchExists(t, sc.repo, sc.taskBranch); got != tc.keep {
				t.Fatalf("task branch exists = %t, want %t", got, tc.keep)
			}
			if got := runGit(t, sc.repo, "show", sc.sprintBranch+":task.txt"); got != "task" {
				t.Fatalf("sprint content = %q, want task", got)
			}
		})
	}
}

func TestMergeCleanupFailureKeepsMergedOutcome(t *testing.T) {
	t.Parallel()
	sc := newScenario(t)
	sc.commitTask(t, "task.txt", "task\n")
	executable := testExecutable(t)
	queue := sc.queue(t, [][]string{{executable, "-test.run=^TestMergeCheckDirty$", "-test.count=1"}}, "MERGE_CHECK_DIRTY=1")
	result, err := queue.Merge(t.Context(), merge.Request{Sprint: "sprint-01", Task: sc.task})
	if err != nil {
		t.Fatalf("merge error = %v, want nil", err)
	}
	if result.Outcome != merge.OutcomeMerged {
		t.Fatalf("outcome = %q, want %q", result.Outcome, merge.OutcomeMerged)
	}
	if !strings.Contains(result.Reason, "cleanup") {
		t.Fatalf("reason = %q, want cleanup failure", result.Reason)
	}
	if got := runGit(t, sc.repo, "show", sc.sprintBranch+":task.txt"); got != "task" {
		t.Fatalf("sprint content = %q, want task", got)
	}
}

func TestMergeCheckDirty(t *testing.T) {
	if os.Getenv("MERGE_CHECK_DIRTY") == "" {
		t.Skip("helper process only")
	}
	if err := os.WriteFile("dirty.txt", []byte("dirty\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}
}
