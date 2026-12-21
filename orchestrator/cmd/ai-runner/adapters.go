package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/merge"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	sbx "github.com/zorg-corp/ai-hub/orchestrator/internal/sandbox"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/worker"
)

type fileTaskState struct {
	root   string
	source *store.FileTaskSource
	writer *store.FileTaskWriter
}

func (state fileTaskState) Status(ctx context.Context, sprint model.SprintID, task model.TaskID) (model.Status, error) {
	tasks, err := state.source.Tasks(ctx, sprint)
	if err != nil {
		return "", err
	}
	for _, current := range tasks {
		if current.ID == task {
			return current.Status, nil
		}
	}
	return "", fmt.Errorf("task %s/%s not found", sprint, task)
}

func (state fileTaskState) SetStatus(ctx context.Context, sprint model.SprintID, task model.TaskID, status model.Status) error {
	return state.writer.UpdateHeader(ctx, sprint, task, store.HeaderPatch{"status": status})
}

func (state fileTaskState) Verdict(_ context.Context, sprint model.SprintID, task model.TaskID, role model.Role) (string, error) {
	directory, err := verdictDirectory(role)
	if err != nil {
		return "", err
	}
	path := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, string(task)+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read verdict %s: %w", path, err)
	}
	header, err := frontMatter(data)
	if err != nil {
		return "", fmt.Errorf("read verdict %s: %w", path, err)
	}
	var raw struct {
		Verdict string `yaml:"verdict"`
	}
	if err := yaml.Unmarshal(header, &raw); err != nil {
		return "", fmt.Errorf("parse verdict %s: %w", path, err)
	}
	verdict := strings.TrimSpace(raw.Verdict)
	if verdict == "" {
		return "", fmt.Errorf("verdict is missing in %s", path)
	}
	return verdict, nil
}

type eventLog struct {
	sink *store.JSONLFileSink
}

func (log eventLog) Emit(ctx context.Context, event model.Event) error {
	return log.sink.Emit(ctx, event)
}

func (log eventLog) Replay(ctx context.Context) (engine.ReplayData, error) {
	replayed, err := log.sink.Replay(ctx)
	if err != nil {
		return engine.ReplayData{}, err
	}
	return engine.ReplayData{Events: replayed.Events}, nil
}

type claudeAgent struct {
	runner worker.ClaudeRunner
}

func (agent claudeAgent) Run(ctx context.Context, request engine.AgentRequest) (engine.AgentResult, error) {
	result, err := agent.runner.Run(ctx, worker.Request{
		Sprint: request.Sprint,
		Task:   request.Task,
		Role:   request.Role,
		Dir:    request.Dir,
	})
	if err != nil {
		return engine.AgentResult{}, err
	}
	return engine.AgentResult{Status: result.Step.Status, Verdict: result.Step.Verdict}, nil
}

type worktreeSandbox struct {
	repoRoot     string
	baseBranch   string
	keepBranch   bool
	envAllowlist []string
}

func (sandbox worktreeSandbox) Ensure(ctx context.Context, sprint model.SprintID, task model.TaskID) (engine.Workspace, error) {
	worktrees := sbx.GitWorktreeSandbox{
		RepoRoot:     sandbox.repoRoot,
		BaseBranch:   sandbox.baseBranch,
		KeepBranch:   sandbox.keepBranch,
		EnvAllowlist: sandbox.envAllowlist,
	}
	spec, err := worktrees.Ensure(ctx, sprint, task)
	if err != nil {
		return engine.Workspace{}, err
	}
	return engine.Workspace{Dir: spec.Path}, nil
}

type mergeQueue struct {
	queue *merge.Queue
}

func (queue mergeQueue) Merge(ctx context.Context, sprint model.SprintID, task model.TaskID) (engine.MergeResult, error) {
	result, err := queue.queue.Merge(ctx, merge.Request{Sprint: sprint, Task: task})
	return engine.MergeResult{Outcome: mergeOutcome(result.Outcome), Reason: result.Reason}, err
}

func buildEngine(cfg model.Config, workspaceRoot string, repoRoot string, sprint model.SprintID) (*engine.Engine, error) {
	source, err := store.NewFileTaskSource(workspaceRoot)
	if err != nil {
		return nil, err
	}
	writer, err := store.NewFileTaskWriter(workspaceRoot)
	if err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(cfg.ProjectID)
	if projectID == "" {
		projectID = filepath.Base(workspaceRoot)
	}
	sink, err := store.NewJSONLFileSink(workspaceRoot, projectID)
	if err != nil {
		return nil, err
	}
	merger, err := merge.New(merge.Config{
		RepoRoot:         repoRoot,
		WorkspaceRoot:    workspaceRoot,
		BaseBranch:       cfg.BaseBranch,
		Checks:           cfg.Checks,
		KeepTaskBranches: cfg.Git.KeepTaskBranches,
		EnvAllowlist:     cfg.EnvAllowlist,
		Env:              []string{"AI_WORKSPACE_ROOT=" + workspaceRoot},
	})
	if err != nil {
		return nil, err
	}
	return engine.New(engine.Config{
		Sprint:           sprint,
		MaxWorkers:       cfg.MaxWorkers,
		MaxAttempts:      cfg.MaxAttempts,
		MaxMergeAttempts: cfg.MaxMergeAttempts,
	}, engine.Dependencies{
		Source: source,
		State:  fileTaskState{root: workspaceRoot, source: source, writer: writer},
		Events: eventLog{sink: sink},
		Agent:  claudeAgent{runner: worker.NewClaudeRunner(cfg, workspaceRoot)},
		Sandbox: worktreeSandbox{
			repoRoot:     repoRoot,
			baseBranch:   cfg.BaseBranch,
			keepBranch:   cfg.Git.KeepTaskBranches,
			envAllowlist: cfg.EnvAllowlist,
		},
		Merger: mergeQueue{queue: merger},
	})
}

func mergeOutcome(outcome merge.Outcome) engine.MergeOutcome {
	switch outcome {
	case merge.OutcomeMerged:
		return engine.MergeMerged
	case merge.OutcomeRework:
		return engine.MergeRework
	default:
		return engine.MergeBlocked
	}
}

func verdictDirectory(role model.Role) (string, error) {
	switch role {
	case model.RoleTester:
		return "tester", nil
	case model.RoleReviewer:
		return "reviewer", nil
	case model.RoleSecurityReviewer:
		return "security", nil
	default:
		return "", fmt.Errorf("role %s has no verdict file", role)
	}
}

func frontMatter(data []byte) ([]byte, error) {
	text := string(data)
	if !strings.HasPrefix(text, "---\n") {
		return nil, fmt.Errorf("missing front matter")
	}
	rest := text[len("---\n"):]
	index := strings.Index(rest, "\n---\n")
	if index < 0 {
		return nil, fmt.Errorf("unterminated front matter")
	}
	return []byte(rest[:index]), nil
}
