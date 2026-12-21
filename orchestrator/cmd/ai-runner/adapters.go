package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/merge"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
	sbx "github.com/zorg-corp/ai-hub/orchestrator/internal/sandbox"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/worker"
)

type fileTaskState struct {
	root   string
	source *store.FileTaskSource
	writer *store.FileTaskWriter
	events *store.JSONLFileSink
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

func (state fileTaskState) ResetVerdict(ctx context.Context, sprint model.SprintID, task model.TaskID, role model.Role) error {
	directory, err := verdictDirectory(role)
	if err != nil {
		return err
	}
	path := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, string(task)+".md")
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspect verdict %s: %w", path, err)
	}
	attempts, mergeAttempts, err := state.stepAttempts(ctx, sprint, task)
	if err != nil {
		return err
	}
	archiveDir := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, "archive")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return fmt.Errorf("create verdict archive %s: %w", archiveDir, err)
	}
	archive := filepath.Join(archiveDir, fmt.Sprintf("%s-attempt-%d-merge-%d.md", task, attempts, mergeAttempts))
	if err := os.Rename(path, archive); err != nil {
		return fmt.Errorf("archive verdict %s: %w", path, err)
	}
	return nil
}

func (state fileTaskState) stepAttempts(ctx context.Context, sprint model.SprintID, task model.TaskID) (int, int, error) {
	if state.events == nil {
		return 0, 0, nil
	}
	replayed, err := state.events.Replay(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("replay attempts for task %s: %w", task, err)
	}
	attempts, mergeAttempts := 0, 0
	for _, event := range replayed.Events {
		if event.SprintID != sprint || event.TaskID != task {
			continue
		}
		if value, ok := eventPayloadInt(event.Payload, store.PayloadAttempts); ok {
			attempts = value
		}
		if value, ok := eventPayloadInt(event.Payload, store.PayloadMergeAttempts); ok {
			mergeAttempts = value
		}
	}
	return attempts, mergeAttempts, nil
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
	agentResult := engine.AgentResult{
		Status:   result.Step.Status,
		Verdict:  result.Step.Verdict,
		ExitCode: result.ExitCode,
		Stderr:   string(result.Stderr),
	}
	return agentResult, err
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
	return engine.MergeResult{
		Outcome: mergeOutcome(result.Outcome),
		Failure: mergeFailure(result.Failure),
		Reason:  result.Reason,
	}, err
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
		RepoRoot:          repoRoot,
		WorkspaceRoot:     workspaceRoot,
		BaseBranch:        cfg.BaseBranch,
		Checks:            cfg.Checks,
		KeepTaskBranches:  cfg.Git.KeepTaskBranches,
		AllowLocalCommits: cfg.Git.AllowLocalCommits,
		EnvAllowlist:      cfg.EnvAllowlist,
		Env:               []string{"AI_WORKSPACE_ROOT=" + workspaceRoot},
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
		State:  fileTaskState{root: workspaceRoot, source: source, writer: writer, events: sink},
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

type planEventLog struct {
	sink *store.JSONLFileSink
}

func (log planEventLog) Emit(ctx context.Context, event model.Event) error {
	return log.sink.Emit(ctx, event)
}

func (log planEventLog) Replay(ctx context.Context) ([]model.Event, error) {
	replayed, err := log.sink.Replay(ctx)
	if err != nil {
		return nil, err
	}
	return replayed.Events, nil
}

type planAgent struct {
	runner        worker.ClaudeRunner
	source        *store.FilePlanSource
	workspaceRoot string
	dir           string
}

func (agent planAgent) Run(ctx context.Context, request plan.AgentRequest) (plan.AgentResult, error) {
	if request.Feedback != nil && strings.TrimSpace(request.FeedbackPath) == "" {
		feedback := *request.Feedback
		if feedback.Sprint == "" {
			feedback.Sprint = request.Sprint
		}
		if feedback.Statement == "" {
			feedback.Statement = request.Statement
		}
		path, err := agent.source.WriteFeedback(ctx, feedback)
		if err != nil {
			return plan.AgentResult{}, err
		}
		request.FeedbackPath = path
	}
	feedback := strings.TrimSpace(request.FeedbackPath)
	if feedback != "" && !filepath.IsAbs(feedback) {
		feedback = filepath.Join(agent.workspaceRoot, filepath.FromSlash(feedback))
	}
	result, runErr := agent.runner.Run(ctx, worker.Request{
		Sprint:    request.Sprint,
		Statement: request.Statement,
		Mode:      worker.ModePlan,
		SessionID: request.SessionID,
		Approved:  request.Approved,
		Feedback:  feedback,
		Dir:       agent.dir,
	})
	if runErr != nil {
		if request.SessionID != "" && isResumeFailure(result) {
			return plan.AgentResult{}, fmt.Errorf("%w: %v", plan.ErrResumeUnavailable, runErr)
		}
		return plan.AgentResult{}, runErr
	}
	sidecar, err := agent.readSidecar(request.Sprint, request.Statement)
	if err != nil {
		return plan.AgentResult{}, err
	}
	if result.Plan.Status != "" && result.Plan.Status != sidecar.Status {
		return plan.AgentResult{}, fmt.Errorf("plan sidecar status %s does not match marker %s", sidecar.Status, result.Plan.Status)
	}
	sessionID := result.SessionID
	if sessionID == "" {
		sessionID = sidecar.SessionID
	}
	reason := ""
	if sidecar.Status == model.PlanStatusBlocked {
		reason = sidecar.Summary
	}
	return plan.AgentResult{
		Status:    sidecar.Status,
		PlanPath:  sidecar.PlanPath,
		SessionID: sessionID,
		Questions: sidecar.Questions,
		TaskIDs:   sidecar.TaskIDs,
		Summary:   sidecar.Summary,
		Reason:    reason,
		ADRPath:   sidecar.ADRPath,
	}, nil
}

func (agent planAgent) readSidecar(sprint model.SprintID, statement model.TaskID) (plan.Sidecar, error) {
	pattern := filepath.Join(agent.workspaceRoot, ".ai-workspace", "reports", string(sprint), "architect", string(statement)+"-*-plan.json")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return plan.Sidecar{}, fmt.Errorf("find plan sidecar: %w", err)
	}
	if len(matches) == 0 {
		return plan.Sidecar{}, fmt.Errorf("%w: plan sidecar for %s/%s not found", plan.ErrInvalidAgentResult, sprint, statement)
	}
	if len(matches) > 1 {
		return plan.Sidecar{}, fmt.Errorf("%w: multiple plan sidecars for %s/%s", plan.ErrInvalidAgentResult, sprint, statement)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		return plan.Sidecar{}, fmt.Errorf("read plan sidecar: %w", err)
	}
	var sidecar plan.Sidecar
	if err := json.Unmarshal(data, &sidecar); err != nil {
		return plan.Sidecar{}, fmt.Errorf("%w: parse plan sidecar: %v", plan.ErrInvalidAgentResult, err)
	}
	if err := sidecar.Validate(); err != nil {
		return plan.Sidecar{}, err
	}
	if strings.TrimSpace(sidecar.PlanPath) == "" {
		markdown := strings.TrimSuffix(matches[0], ".json") + ".md"
		if relative, err := filepath.Rel(agent.workspaceRoot, markdown); err == nil {
			sidecar.PlanPath = filepath.ToSlash(relative)
		} else {
			sidecar.PlanPath = filepath.ToSlash(markdown)
		}
	} else {
		sidecar.PlanPath = filepath.ToSlash(sidecar.PlanPath)
	}
	return sidecar, nil
}

func isResumeFailure(result worker.Result) bool {
	output := strings.ToLower(string(result.Stdout) + "\n" + string(result.Stderr))
	for _, marker := range []string{
		"no conversation found",
		"session not found",
		"session expired",
		"invalid session",
		"unknown session",
		"failed to resume",
		"could not resume",
		"unable to resume",
	} {
		if strings.Contains(output, marker) {
			return true
		}
	}
	return false
}

func buildPlanService(cfg model.Config, workspaceRoot string, repoRoot string) (*plan.Service, error) {
	service, _, err := buildPlanDependencies(cfg, workspaceRoot, repoRoot)
	return service, err
}

func buildPlanDependencies(cfg model.Config, workspaceRoot string, repoRoot string) (*plan.Service, *store.FilePlanSource, error) {
	source, err := store.NewFilePlanSource(workspaceRoot)
	if err != nil {
		return nil, nil, err
	}
	projectID := strings.TrimSpace(cfg.ProjectID)
	if projectID == "" {
		projectID = filepath.Base(workspaceRoot)
	}
	sink, err := store.NewJSONLFileSink(workspaceRoot, projectID)
	if err != nil {
		return nil, nil, err
	}
	service, err := plan.NewService(
		source,
		planEventLog{sink: sink},
		planAgent{runner: worker.NewClaudeRunner(cfg, workspaceRoot), source: source, workspaceRoot: workspaceRoot, dir: repoRoot},
		plan.ServiceConfig{MaxIterations: cfg.Plan.MaxIterations},
	)
	if err != nil {
		return nil, nil, err
	}
	return service, source, nil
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

func mergeFailure(failure merge.FailureKind) string {
	switch failure {
	case merge.FailureConflict:
		return engine.MergeFailureConflict
	case merge.FailureChecks:
		return engine.MergeFailureChecksFailed
	default:
		return ""
	}
}

func eventPayloadInt(payload map[string]any, key string) (int, bool) {
	value, ok := payload[key]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	default:
		return 0, false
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
