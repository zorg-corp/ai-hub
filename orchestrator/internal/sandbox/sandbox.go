package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/gitx"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

const worktreesDir = ".worktrees"

var (
	ErrInvalidSprint   = errors.New("sandbox: invalid sprint id")
	ErrInvalidTask     = errors.New("sandbox: invalid task id")
	ErrForeignSprint   = errors.New("sandbox: task belongs to another sprint")
	ErrInvalidRepoRoot = errors.New("sandbox: invalid repository root")
	ErrInvalidBase     = errors.New("sandbox: invalid base branch")
	ErrBranchExists    = errors.New("sandbox: task branch already exists")
	ErrBranchMismatch  = errors.New("sandbox: worktree is checked out on another branch")
	ErrPathExists      = errors.New("sandbox: worktree path already exists")
	ErrPathNotWorktree = errors.New("sandbox: path is not a managed worktree")
)

type Spec struct {
	Sprint model.SprintID
	Task   model.TaskID
	Branch string
	Path   string
}

type Sandbox interface {
	Create(ctx context.Context, sprint model.SprintID, task model.TaskID) (Spec, error)
	Remove(ctx context.Context, spec Spec) error
}

type GitWorktreeSandbox struct {
	RepoRoot     string
	BaseBranch   string
	KeepBranch   bool
	EnvAllowlist []string
	Env          []string
	KillGrace    time.Duration
}

var _ Sandbox = GitWorktreeSandbox{}

func BranchName(sprint model.SprintID, task model.TaskID) (string, error) {
	if err := validateIDs(sprint, task); err != nil {
		return "", err
	}
	return "feat/" + string(sprint) + "/" + string(task), nil
}

func WorktreeName(sprint model.SprintID, task model.TaskID) (string, error) {
	if err := validateIDs(sprint, task); err != nil {
		return "", err
	}
	return "wt-" + string(sprint) + "-" + string(task), nil
}

func WorktreePath(repoRoot string, sprint model.SprintID, task model.TaskID) (string, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return "", fmt.Errorf("%w: empty path", ErrInvalidRepoRoot)
	}
	name, err := WorktreeName(sprint, task)
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", fmt.Errorf("sandbox: resolve repository root: %w", err)
	}
	base := filepath.Join(root, worktreesDir)
	path := filepath.Join(base, name)
	relative, err := filepath.Rel(base, path)
	if err != nil {
		return "", fmt.Errorf("sandbox: resolve worktree path: %w", err)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: path traversal", ErrInvalidTask)
	}
	return path, nil
}

func (sandbox GitWorktreeSandbox) Create(ctx context.Context, sprint model.SprintID, task model.TaskID) (Spec, error) {
	spec, err := sandbox.specFor(sprint, task)
	if err != nil {
		return Spec{}, err
	}
	exists, err := sandbox.branchExists(ctx, spec.Branch)
	if err != nil {
		return Spec{}, err
	}
	if exists {
		return Spec{}, fmt.Errorf("%w: %s", ErrBranchExists, spec.Branch)
	}
	registered, err := sandbox.worktreeList(ctx)
	if err != nil {
		return Spec{}, err
	}
	if _, ok := registered[filepath.Clean(spec.Path)]; ok {
		return Spec{}, fmt.Errorf("%w: %s", ErrPathExists, spec.Path)
	}
	exists, err = pathExists(spec.Path)
	if err != nil {
		return Spec{}, err
	}
	if exists {
		return Spec{}, fmt.Errorf("%w: %s", ErrPathExists, spec.Path)
	}
	if err := os.MkdirAll(filepath.Dir(spec.Path), 0o755); err != nil {
		return Spec{}, fmt.Errorf("sandbox: create worktrees directory: %w", err)
	}
	if _, err := sandbox.git().Run(ctx, "worktree", "add", "-b", spec.Branch, spec.Path, sandbox.BaseBranch); err != nil {
		return Spec{}, sandbox.createError(ctx, spec, err)
	}
	return spec, nil
}

func (sandbox GitWorktreeSandbox) Ensure(ctx context.Context, sprint model.SprintID, task model.TaskID) (Spec, error) {
	spec, err := sandbox.specFor(sprint, task)
	if err != nil {
		return Spec{}, err
	}
	registered, err := sandbox.worktreeList(ctx)
	if err != nil {
		return Spec{}, err
	}
	present, err := pathExists(spec.Path)
	if err != nil {
		return Spec{}, err
	}
	_, isRegistered := registered[filepath.Clean(spec.Path)]
	if isRegistered {
		if present {
			return sandbox.verifyWorktree(ctx, spec)
		}
		if _, err := sandbox.git().Run(ctx, "worktree", "prune"); err != nil {
			return Spec{}, fmt.Errorf("sandbox: prune worktrees: %w", err)
		}
	} else if present {
		return Spec{}, fmt.Errorf("%w: %s", ErrPathExists, spec.Path)
	}
	if err := os.MkdirAll(filepath.Dir(spec.Path), 0o755); err != nil {
		return Spec{}, fmt.Errorf("sandbox: create worktrees directory: %w", err)
	}
	exists, err := sandbox.branchExists(ctx, spec.Branch)
	if err != nil {
		return Spec{}, err
	}
	args := []string{"worktree", "add", spec.Path, spec.Branch}
	if !exists {
		args = []string{"worktree", "add", "-b", spec.Branch, spec.Path, sandbox.BaseBranch}
	}
	if _, err := sandbox.git().Run(ctx, args...); err != nil {
		return Spec{}, sandbox.createError(ctx, spec, err)
	}
	return spec, nil
}

func (sandbox GitWorktreeSandbox) verifyWorktree(ctx context.Context, spec Spec) (Spec, error) {
	current, err := sandbox.gitIn(spec.Path).Run(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return Spec{}, fmt.Errorf("sandbox: inspect worktree %s: %w", spec.Path, err)
	}
	head := strings.TrimSpace(string(current.Stdout))
	if head != spec.Branch {
		return Spec{}, fmt.Errorf("%w: %s is on %q, want %q", ErrBranchMismatch, spec.Path, head, spec.Branch)
	}
	return spec, nil
}

func (sandbox GitWorktreeSandbox) Remove(ctx context.Context, spec Spec) error {
	resolved, err := sandbox.specFor(spec.Sprint, spec.Task)
	if err != nil {
		return err
	}
	registered, err := sandbox.worktreeList(ctx)
	if err != nil {
		return err
	}
	_, isRegistered := registered[filepath.Clean(resolved.Path)]
	exists, err := pathExists(resolved.Path)
	if err != nil {
		return err
	}
	switch {
	case isRegistered && exists:
		if _, err := sandbox.git().Run(ctx, "worktree", "remove", resolved.Path); err != nil {
			return fmt.Errorf("sandbox: remove worktree %s: %w", resolved.Path, err)
		}
	case isRegistered:
		if _, err := sandbox.git().Run(ctx, "worktree", "prune"); err != nil {
			return fmt.Errorf("sandbox: prune worktrees: %w", err)
		}
	case exists:
		return fmt.Errorf("%w: %s", ErrPathNotWorktree, resolved.Path)
	}
	if sandbox.KeepBranch {
		return nil
	}
	return sandbox.deleteBranch(ctx, resolved.Branch)
}

func (sandbox GitWorktreeSandbox) specFor(sprint model.SprintID, task model.TaskID) (Spec, error) {
	branch, err := BranchName(sprint, task)
	if err != nil {
		return Spec{}, err
	}
	path, err := WorktreePath(sandbox.RepoRoot, sprint, task)
	if err != nil {
		return Spec{}, err
	}
	if err := validateBaseBranch(sandbox.BaseBranch); err != nil {
		return Spec{}, err
	}
	return Spec{Sprint: sprint, Task: task, Branch: branch, Path: path}, nil
}

func (sandbox GitWorktreeSandbox) deleteBranch(ctx context.Context, branch string) error {
	if branch == sandbox.BaseBranch || !strings.HasPrefix(branch, "feat/") {
		return fmt.Errorf("%w: refusing to delete branch %s", ErrInvalidBase, branch)
	}
	exists, err := sandbox.branchExists(ctx, branch)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if _, err := sandbox.git().Run(ctx, "branch", "-d", branch); err != nil {
		return fmt.Errorf("sandbox: delete branch %s: %w", branch, err)
	}
	return nil
}

func (sandbox GitWorktreeSandbox) DeleteMergedBranch(ctx context.Context, branch string, mergedInto string) error {
	if !strings.HasPrefix(branch, "feat/") {
		return fmt.Errorf("%w: refusing to delete branch %s", ErrInvalidBase, branch)
	}
	if err := validateBaseBranch(mergedInto); err != nil {
		return err
	}
	exists, err := sandbox.branchExists(ctx, branch)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if _, err := sandbox.git().Run(ctx, "merge-base", "--is-ancestor", branch, mergedInto); err != nil {
		return fmt.Errorf("sandbox: branch %s is not merged into %s: %w", branch, mergedInto, err)
	}
	if _, err := sandbox.git().Run(ctx, "branch", "-D", branch); err != nil {
		return fmt.Errorf("sandbox: delete branch %s: %w", branch, err)
	}
	return nil
}

func (sandbox GitWorktreeSandbox) createError(ctx context.Context, spec Spec, cause error) error {
	exists, err := sandbox.branchExists(ctx, spec.Branch)
	if err == nil && exists {
		return fmt.Errorf("%w: %s: %w", ErrBranchExists, spec.Branch, cause)
	}
	exists, err = pathExists(spec.Path)
	if err == nil && exists {
		return fmt.Errorf("%w: %s: %w", ErrPathExists, spec.Path, cause)
	}
	return fmt.Errorf("sandbox: create worktree %s: %w", spec.Path, cause)
}

func (sandbox GitWorktreeSandbox) branchExists(ctx context.Context, branch string) (bool, error) {
	_, err := sandbox.git().Run(ctx, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err == nil {
		return true, nil
	}
	var commandErr *gitx.CommandError
	if errors.As(err, &commandErr) && commandErr.Code == 1 {
		return false, nil
	}
	return false, fmt.Errorf("sandbox: check branch %s: %w", branch, err)
}

func (sandbox GitWorktreeSandbox) worktreeList(ctx context.Context) (map[string]struct{}, error) {
	result, err := sandbox.git().Run(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("sandbox: list worktrees: %w", err)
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

func (sandbox GitWorktreeSandbox) git() gitx.Runner {
	return sandbox.gitIn(sandbox.RepoRoot)
}

func (sandbox GitWorktreeSandbox) gitIn(dir string) gitx.Runner {
	return gitx.Runner{
		Dir:          dir,
		EnvAllowlist: sandbox.EnvAllowlist,
		Env:          sandbox.Env,
		KillGrace:    sandbox.KillGrace,
	}
}

func validateIDs(sprint model.SprintID, task model.TaskID) error {
	if err := sprint.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSprint, err)
	}
	if prefix, _, hasPrefix := strings.Cut(string(task), "/"); hasPrefix && strings.HasPrefix(prefix, "sprint-") && prefix != string(sprint) {
		return fmt.Errorf("%w: %q", ErrForeignSprint, task)
	}
	if err := task.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTask, err)
	}
	return nil
}

func validateBaseBranch(branch string) error {
	if strings.TrimSpace(branch) == "" || strings.TrimSpace(branch) != branch {
		return fmt.Errorf("%w: %q", ErrInvalidBase, branch)
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") {
		return fmt.Errorf("%w: %q", ErrInvalidBase, branch)
	}
	if strings.Contains(branch, "..") || strings.Contains(branch, "//") || strings.Contains(branch, "@{") {
		return fmt.Errorf("%w: %q", ErrInvalidBase, branch)
	}
	if strings.ContainsAny(branch, " ~^:?*[\\") {
		return fmt.Errorf("%w: %q", ErrInvalidBase, branch)
	}
	for _, char := range branch {
		if char < 0x20 || char == 0x7f {
			return fmt.Errorf("%w: %q", ErrInvalidBase, branch)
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
	return false, fmt.Errorf("sandbox: stat %s: %w", path, err)
}
