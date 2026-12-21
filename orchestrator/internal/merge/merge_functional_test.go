package merge_test

import (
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
