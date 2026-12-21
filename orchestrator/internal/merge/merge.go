package merge

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/gitx"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/proc"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/sandbox"
)

const (
	worktreesDir        = ".worktrees"
	integrationName     = "_integration"
	lockName            = "git-merge.lock"
	lockRetryInterval   = 10 * time.Millisecond
	defaultCheckTimeout = 10 * time.Minute
)

var (
	ErrInvalidConfig       = errors.New("merge: invalid configuration")
	ErrInvalidRequest      = errors.New("merge: invalid request")
	ErrTaskWorktree        = errors.New("merge: task worktree unavailable")
	ErrIntegrationWorktree = errors.New("merge: integration worktree unavailable")
	ErrDirtyWorktree       = errors.New("merge: worktree is dirty")
	ErrOperationInProgress = errors.New("merge: git operation in progress")
	ErrMergeFailed         = errors.New("merge: fast-forward merge failed")
	ErrCleanup             = errors.New("merge: remove task worktree")
	ErrCheck               = errors.New("merge: run check")
)

var operationMarkers = []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD"}

type Outcome string

const (
	OutcomeMerged  Outcome = "merged"
	OutcomeRework  Outcome = "rework"
	OutcomeBlocked Outcome = "blocked"
)

type Config struct {
	RepoRoot         string
	WorkspaceRoot    string
	BaseBranch       string
	Checks           [][]string
	KeepTaskBranches bool
	EnvAllowlist     []string
	Env              []string
	KillGrace        time.Duration
	CheckTimeout     time.Duration
}

type Request struct {
	Sprint model.SprintID
	Task   model.TaskID
}

type CheckResult struct {
	Args     []string
	ExitCode int
	Stderr   string
}

type Result struct {
	Outcome         Outcome
	SprintBranch    string
	TaskBranch      string
	IntegrationPath string
	TaskPath        string
	Checks          []CheckResult
	Reason          string
}

type Queue struct {
	repoRoot         string
	workspaceRoot    string
	baseBranch       string
	checks           [][]string
	keepTaskBranches bool
	envAllowlist     []string
	env              []string
	killGrace        time.Duration
	checkTimeout     time.Duration
	mu               sync.Mutex
}

func New(config Config) (*Queue, error) {
	if strings.TrimSpace(config.RepoRoot) == "" {
		return nil, fmt.Errorf("%w: empty repository root", ErrInvalidConfig)
	}
	repoRoot, err := filepath.Abs(config.RepoRoot)
	if err != nil {
		return nil, fmt.Errorf("merge: resolve repository root: %w", err)
	}
	workspaceRoot := config.WorkspaceRoot
	if strings.TrimSpace(workspaceRoot) == "" {
		workspaceRoot = repoRoot
	}
	workspaceRoot, err = filepath.Abs(workspaceRoot)
	if err != nil {
		return nil, fmt.Errorf("merge: resolve workspace root: %w", err)
	}
	if err := validateBranch(config.BaseBranch); err != nil {
		return nil, fmt.Errorf("%w: base branch: %v", ErrInvalidConfig, err)
	}
	checks, err := validateChecks(config.Checks)
	if err != nil {
		return nil, err
	}
	checkTimeout := config.CheckTimeout
	if checkTimeout <= 0 {
		checkTimeout = defaultCheckTimeout
	}
	return &Queue{
		repoRoot:         repoRoot,
		workspaceRoot:    workspaceRoot,
		baseBranch:       config.BaseBranch,
		checks:           checks,
		keepTaskBranches: config.KeepTaskBranches,
		envAllowlist:     append([]string(nil), config.EnvAllowlist...),
		env:              append([]string(nil), config.Env...),
		killGrace:        config.KillGrace,
		checkTimeout:     checkTimeout,
	}, nil
}

func SprintBranch(sprint model.SprintID) (string, error) {
	if err := sprint.Validate(); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	return "sprint/" + string(sprint), nil
}

func IntegrationWorktreePath(repoRoot string) string {
	return filepath.Join(repoRoot, worktreesDir, integrationName)
}

func (queue *Queue) Merge(ctx context.Context, request Request) (Result, error) {
	if ctx == nil {
		return Result{}, fmt.Errorf("%w: nil context", ErrInvalidRequest)
	}
	if err := request.Sprint.Validate(); err != nil {
		return Result{}, fmt.Errorf("%w: sprint: %v", ErrInvalidRequest, err)
	}
	if err := request.Task.Validate(); err != nil {
		return Result{}, fmt.Errorf("%w: task: %v", ErrInvalidRequest, err)
	}
	taskBranch, err := sandbox.BranchName(request.Sprint, request.Task)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	taskPath, err := sandbox.WorktreePath(queue.repoRoot, request.Sprint, request.Task)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	sprintBranch, err := SprintBranch(request.Sprint)
	if err != nil {
		return Result{}, err
	}
	result := Result{
		SprintBranch:    sprintBranch,
		TaskBranch:      taskBranch,
		IntegrationPath: IntegrationWorktreePath(queue.repoRoot),
		TaskPath:        taskPath,
	}
	queue.mu.Lock()
	defer queue.mu.Unlock()
	release, err := queue.acquireLock(ctx)
	if err != nil {
		return blocked(result, err)
	}
	defer release()
	return queue.merge(ctx, request, result)
}

func (queue *Queue) merge(ctx context.Context, request Request, result Result) (Result, error) {
	if err := queue.requireTaskWorktree(ctx, result.TaskPath, result.TaskBranch); err != nil {
		return blocked(result, err)
	}
	if err := queue.prepareIntegration(ctx, result.IntegrationPath, result.SprintBranch); err != nil {
		return blocked(result, err)
	}
	if _, err := queue.gitIn(result.TaskPath).Run(ctx, "rebase", result.SprintBranch); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return blocked(result, fmt.Errorf("merge: rebase %s: %w", result.TaskBranch, ctxErr))
		}
		reason := fmt.Sprintf("rebase %s onto %s failed: %v", result.TaskBranch, result.SprintBranch, err)
		if _, abortErr := queue.gitIn(result.TaskPath).Run(ctx, "rebase", "--abort"); abortErr != nil {
			reason = fmt.Sprintf("%s; rebase --abort failed: %v", reason, abortErr)
		}
		result.Outcome = OutcomeRework
		result.Reason = reason
		return result, nil
	}
	checks, failure := queue.runChecks(ctx, result.TaskPath)
	result.Checks = checks
	if failure != nil {
		if ctx.Err() != nil || errors.Is(failure, ErrCheck) {
			return blocked(result, failure)
		}
		result.Outcome = OutcomeRework
		result.Reason = failure.Error()
		return result, nil
	}
	if err := queue.requireClean(ctx, result.IntegrationPath); err != nil {
		return blocked(result, err)
	}
	if _, err := queue.gitIn(result.IntegrationPath).Run(ctx, "merge", "--ff-only", result.TaskBranch); err != nil {
		return blocked(result, fmt.Errorf("%w: %w", ErrMergeFailed, err))
	}
	result.Outcome = OutcomeMerged
	if err := queue.removeTaskWorktree(ctx, request); err != nil {
		return blocked(result, err)
	}
	return result, nil
}

func (queue *Queue) runChecks(ctx context.Context, dir string) ([]CheckResult, error) {
	results := make([]CheckResult, 0, len(queue.checks))
	for _, check := range queue.checks {
		checkCtx, cancel := context.WithTimeout(ctx, queue.checkTimeout)
		output, err := proc.Run(checkCtx, proc.Command{
			Name:         check[0],
			Args:         append([]string(nil), check[1:]...),
			Dir:          dir,
			EnvAllowlist: queue.envAllowlist,
			Env:          queue.env,
			KillGrace:    queue.killGrace,
		})
		cancel()
		current := CheckResult{
			Args:     append([]string(nil), check...),
			ExitCode: output.ExitCode,
			Stderr:   strings.TrimSpace(string(output.Stderr)),
		}
		results = append(results, current)
		if err == nil {
			continue
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return results, fmt.Errorf("%w: checks canceled: %w", ErrCheck, ctxErr)
		}
		var exitErr *proc.ExitError
		if !errors.As(err, &exitErr) {
			return results, fmt.Errorf("%w %s: %w", ErrCheck, strings.Join(check, " "), err)
		}
		return results, fmt.Errorf("check %s exited with code %d: %s", strings.Join(check, " "), output.ExitCode, current.Stderr)
	}
	return results, nil
}

func (queue *Queue) prepareIntegration(ctx context.Context, path string, branch string) error {
	exists, err := queue.branchExists(ctx, branch)
	if err != nil {
		return err
	}
	if !exists {
		if _, err := queue.git().Run(ctx, "branch", branch, queue.baseBranch); err != nil {
			return fmt.Errorf("%w: create branch %s: %w", ErrIntegrationWorktree, branch, err)
		}
	}
	registered, err := queue.worktreeList(ctx)
	if err != nil {
		return err
	}
	_, isRegistered := registered[filepath.Clean(path)]
	present, err := pathExists(path)
	if err != nil {
		return err
	}
	switch {
	case isRegistered && present:
		current, err := queue.gitIn(path).Run(ctx, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return fmt.Errorf("%w: inspect %s: %w", ErrIntegrationWorktree, path, err)
		}
		head := strings.TrimSpace(string(current.Stdout))
		if head != branch {
			return fmt.Errorf("%w: %s is checked out on %q, want %q", ErrIntegrationWorktree, path, head, branch)
		}
		return queue.requireClean(ctx, path)
	case isRegistered && !present:
		if _, err := queue.git().Run(ctx, "worktree", "prune"); err != nil {
			return fmt.Errorf("merge: prune worktrees: %w", err)
		}
	case !isRegistered && present:
		return fmt.Errorf("%w: %s exists but is not a registered worktree", ErrIntegrationWorktree, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("merge: create worktrees directory: %w", err)
	}
	if _, err := queue.git().Run(ctx, "worktree", "add", path, branch); err != nil {
		return fmt.Errorf("%w: add %s: %w", ErrIntegrationWorktree, path, err)
	}
	return queue.requireClean(ctx, path)
}

func (queue *Queue) removeTaskWorktree(ctx context.Context, request Request) error {
	worktrees := sandbox.GitWorktreeSandbox{
		RepoRoot:     queue.repoRoot,
		BaseBranch:   queue.baseBranch,
		KeepBranch:   queue.keepTaskBranches,
		EnvAllowlist: queue.envAllowlist,
		Env:          queue.env,
		KillGrace:    queue.killGrace,
	}
	if err := worktrees.Remove(ctx, sandbox.Spec{Sprint: request.Sprint, Task: request.Task}); err != nil {
		return fmt.Errorf("%w: %w", ErrCleanup, err)
	}
	return nil
}

func (queue *Queue) requireTaskWorktree(ctx context.Context, path string, branch string) error {
	registered, err := queue.worktreeList(ctx)
	if err != nil {
		return err
	}
	if _, ok := registered[filepath.Clean(path)]; !ok {
		return fmt.Errorf("%w: %s is not a registered worktree", ErrTaskWorktree, path)
	}
	present, err := pathExists(path)
	if err != nil {
		return err
	}
	if !present {
		return fmt.Errorf("%w: %s", ErrTaskWorktree, path)
	}
	current, err := queue.gitIn(path).Run(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return fmt.Errorf("%w: inspect %s: %w", ErrTaskWorktree, path, err)
	}
	head := strings.TrimSpace(string(current.Stdout))
	if head != branch {
		return fmt.Errorf("%w: %s is checked out on %q, want %q", ErrTaskWorktree, path, head, branch)
	}
	return queue.requireClean(ctx, path)
}

func (queue *Queue) requireClean(ctx context.Context, dir string) error {
	status, err := queue.gitIn(dir).Run(ctx, "status", "--porcelain")
	if err != nil {
		return fmt.Errorf("merge: status %s: %w", dir, err)
	}
	if strings.TrimSpace(string(status.Stdout)) != "" {
		return fmt.Errorf("%w: %s", ErrDirtyWorktree, dir)
	}
	for _, marker := range operationMarkers {
		resolved, err := queue.gitIn(dir).Run(ctx, "rev-parse", "--git-path", marker)
		if err != nil {
			return fmt.Errorf("merge: resolve git path %s: %w", marker, err)
		}
		markerPath := strings.TrimSpace(string(resolved.Stdout))
		if markerPath == "" {
			continue
		}
		if !filepath.IsAbs(markerPath) {
			markerPath = filepath.Join(dir, markerPath)
		}
		_, statErr := os.Stat(markerPath)
		switch {
		case statErr == nil:
			return fmt.Errorf("%w: %s in %s", ErrOperationInProgress, marker, dir)
		case !errors.Is(statErr, fs.ErrNotExist):
			return fmt.Errorf("merge: stat %s: %w", markerPath, statErr)
		}
	}
	return nil
}

func (queue *Queue) acquireLock(ctx context.Context) (func(), error) {
	path := queue.lockPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("merge: create lock directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("merge: open lock file: %w", err)
	}
	ticker := time.NewTicker(lockRetryInterval)
	defer ticker.Stop()
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = file.Close()
			return nil, fmt.Errorf("merge: acquire lock: %w", err)
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, fmt.Errorf("merge: acquire lock: %w", ctx.Err())
		case <-ticker.C:
		}
	}
	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}

func (queue *Queue) lockPath() string {
	return filepath.Join(queue.workspaceRoot, ".ai-workspace", ".locks", lockName)
}

func (queue *Queue) branchExists(ctx context.Context, branch string) (bool, error) {
	_, err := queue.git().Run(ctx, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err == nil {
		return true, nil
	}
	var commandErr *gitx.CommandError
	if errors.As(err, &commandErr) && commandErr.Code == 1 {
		return false, nil
	}
	return false, fmt.Errorf("merge: check branch %s: %w", branch, err)
}

func (queue *Queue) worktreeList(ctx context.Context) (map[string]struct{}, error) {
	result, err := queue.git().Run(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("merge: list worktrees: %w", err)
	}
	paths := make(map[string]struct{})
	for _, line := range strings.Split(string(result.Stdout), "\n") {
		path, ok := strings.CutPrefix(line, "worktree ")
		if !ok {
			continue
		}
		paths[filepath.Clean(path)] = struct{}{}
	}
	return paths, nil
}

func (queue *Queue) git() gitx.Runner {
	return queue.gitIn(queue.repoRoot)
}

func (queue *Queue) gitIn(dir string) gitx.Runner {
	return gitx.Runner{
		Dir:          dir,
		EnvAllowlist: queue.envAllowlist,
		Env:          queue.env,
		KillGrace:    queue.killGrace,
	}
}

func validateChecks(checks [][]string) ([][]string, error) {
	result := make([][]string, len(checks))
	for index, check := range checks {
		if len(check) == 0 {
			return nil, fmt.Errorf("%w: checks[%d] must not be empty", ErrInvalidConfig, index)
		}
		if strings.TrimSpace(check[0]) == "" {
			return nil, fmt.Errorf("%w: checks[%d] command must not be empty", ErrInvalidConfig, index)
		}
		for _, arg := range check {
			if strings.ContainsRune(arg, '\x00') {
				return nil, fmt.Errorf("%w: checks[%d] contains a null byte", ErrInvalidConfig, index)
			}
		}
		result[index] = append([]string(nil), check...)
	}
	return result, nil
}

func validateBranch(branch string) error {
	if strings.TrimSpace(branch) == "" || strings.TrimSpace(branch) != branch {
		return fmt.Errorf("invalid branch %q", branch)
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") {
		return fmt.Errorf("invalid branch %q", branch)
	}
	if strings.Contains(branch, "..") || strings.Contains(branch, "//") || strings.Contains(branch, "@{") {
		return fmt.Errorf("invalid branch %q", branch)
	}
	if strings.ContainsAny(branch, " ~^:?*[\\") {
		return fmt.Errorf("invalid branch %q", branch)
	}
	for _, char := range branch {
		if char < 0x20 || char == 0x7f {
			return fmt.Errorf("invalid branch %q", branch)
		}
	}
	return nil
}

func pathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("merge: stat %s: %w", path, err)
}

func blocked(result Result, err error) (Result, error) {
	result.Outcome = OutcomeBlocked
	if result.Reason == "" {
		result.Reason = err.Error()
	}
	return result, err
}
