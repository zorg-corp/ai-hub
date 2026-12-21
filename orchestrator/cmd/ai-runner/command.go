package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/config"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

func runCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	options, err := parseRunArgs(args)
	if err != nil {
		if errors.Is(err, errHelpRequested) {
			printRunUsage(stdout)
			return exitOK
		}
		fmt.Fprintf(stderr, "ai-runner run: %v\n", err)
		printRunUsage(stderr)
		return exitUsage
	}
	workspaceRoot, err := resolveWorkspace(options.Workspace)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner run: %v\n", err)
		return exitUsage
	}
	cfg, err := config.Load(options.ConfigPath, options.Models)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner run: %v\n", err)
		return exitUsage
	}
	if options.MaxWorkersSet {
		cfg.MaxWorkers = options.MaxWorkers
	}
	if err := config.Validate(cfg); err != nil {
		fmt.Fprintf(stderr, "ai-runner run: %v\n", err)
		return exitUsage
	}
	if options.DryRun {
		return dryRun(ctx, cfg, workspaceRoot, options.Sprint, stdout, stderr)
	}
	repoRoot, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner run: resolve repository root: %v\n", err)
		return exitUsage
	}
	runner, err := buildEngine(cfg, workspaceRoot, repoRoot, options.Sprint)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner run: %v\n", err)
		return exitUsage
	}
	result, runErr := runner.Run(ctx)
	writeResult(stdout, result)
	if runErr != nil {
		fmt.Fprintf(stderr, "ai-runner run: %v\n", runErr)
		return exitIncomplete
	}
	return exitOK
}

func daemonCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	options, err := parseDaemonArgs(args)
	if err != nil {
		if errors.Is(err, errHelpRequested) {
			printDaemonUsage(stdout)
			return exitOK
		}
		fmt.Fprintf(stderr, "ai-runner daemon: %v\n", err)
		printDaemonUsage(stderr)
		return exitUsage
	}
	workspaceRoot, err := resolveWorkspace(options.Workspace)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner daemon: %v\n", err)
		return exitUsage
	}
	cfg, err := config.Load(options.ConfigPath, nil)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner daemon: %v\n", err)
		return exitUsage
	}
	if options.MaxWorkersSet {
		cfg.MaxWorkers = options.MaxWorkers
	}
	if err := config.Validate(cfg); err != nil {
		fmt.Fprintf(stderr, "ai-runner daemon: %v\n", err)
		return exitUsage
	}
	repoRoot, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner daemon: resolve repository root: %v\n", err)
		return exitUsage
	}
	runner, err := buildEngine(cfg, workspaceRoot, repoRoot, options.Sprint)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner daemon: %v\n", err)
		return exitUsage
	}
	planner, err := buildPlanService(cfg, workspaceRoot, repoRoot)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner daemon: %v\n", err)
		return exitUsage
	}
	taskSource, err := store.NewFileTaskSource(workspaceRoot)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner daemon: %v\n", err)
		return exitUsage
	}
	fmt.Fprintf(stdout, "ai-runner daemon: sprint=%s interval=%s workspace=%s project_id=%s\n", options.Sprint, options.Interval, workspaceRoot, cfg.ProjectID)
	return runDaemon(ctx, runner, planner, taskSource, options.Sprint, options.Interval, stdout, stderr)
}

func runDaemon(ctx context.Context, runner *engine.Engine, planner *plan.Service, source *store.FileTaskSource, sprint model.SprintID, interval time.Duration, stdout, stderr io.Writer) int {
	for {
		if ctx.Err() != nil {
			return exitOK
		}
		planningReady := processPlanTick(ctx, planner, sprint, stdout, stderr)
		tasksReady, sourceErr := hasTasks(ctx, source, sprint)
		if sourceErr != nil && ctx.Err() == nil {
			fmt.Fprintf(stderr, "ai-runner daemon: %v\n", sourceErr)
		}
		if planningReady || tasksReady {
			result, runErr := runner.Run(ctx)
			if ctx.Err() != nil {
				return exitOK
			}
			writeResult(stdout, result)
			if runErr != nil {
				fmt.Fprintf(stderr, "ai-runner daemon: %v\n", runErr)
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return exitOK
		case <-timer.C:
		}
	}
}

func processPlanTick(ctx context.Context, planner *plan.Service, sprint model.SprintID, stdout, stderr io.Writer) bool {
	if planner == nil {
		return false
	}
	ready := false
	outcomes, err := planner.Process(ctx, sprint)
	for _, outcome := range outcomes {
		writePlanOutcome(stdout, outcome)
		if outcome.State == plan.StateReadyToRun {
			ready = true
		}
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "ai-runner daemon: plan: %v\n", err)
	}
	return ready
}

func hasTasks(ctx context.Context, source *store.FileTaskSource, sprint model.SprintID) (bool, error) {
	if source == nil {
		return false, nil
	}
	tasks, err := source.Tasks(ctx, sprint)
	if err != nil {
		return false, err
	}
	return len(tasks) > 0, nil
}

func dryRun(ctx context.Context, cfg model.Config, workspaceRoot string, sprint model.SprintID, stdout, stderr io.Writer) int {
	source, err := store.NewFileTaskSource(workspaceRoot)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner run: %v\n", err)
		return exitUsage
	}
	tasks, err := source.Tasks(ctx, sprint)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner run: %v\n", err)
		return exitIncomplete
	}
	fmt.Fprintf(stdout, "dry-run: sprint=%s workspace=%s max_workers=%d models=%s\n", sprint, workspaceRoot, cfg.MaxWorkers, formatModels(cfg.Models))
	for _, task := range tasks {
		fmt.Fprintf(stdout, "  task %s role=%s status=%s depends_on=%s\n", task.ID, task.Role, task.Status, formatTaskIDs(task.DependsOn))
	}
	return exitOK
}

func resolveWorkspace(explicit string) (string, error) {
	path := strings.TrimSpace(explicit)
	if path == "" {
		path = strings.TrimSpace(os.Getenv("AI_WORKSPACE_ROOT"))
	}
	if path == "" {
		current, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("resolve workspace root: %w", err)
		}
		path = current
	}
	resolved, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root %q: %w", path, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("workspace root %s: %w", resolved, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace root %s is not a directory", resolved)
	}
	return resolved, nil
}

func writeResult(stdout io.Writer, result engine.Result) {
	if result.Sprint == "" {
		return
	}
	fmt.Fprintf(stdout, "sprint %s: completed=%d blocked=%d unreachable=%d failures=%d\n",
		result.Sprint, len(result.Completed), len(result.Blocked), len(result.Unreachable), len(result.Failures))
	if len(result.Blocked) > 0 {
		fmt.Fprintf(stdout, "blocked: %s\n", formatTaskIDs(result.Blocked))
	}
	if len(result.Unreachable) > 0 {
		fmt.Fprintf(stdout, "unreachable: %s\n", formatTaskIDs(result.Unreachable))
	}
	for _, failure := range result.Failures {
		fmt.Fprintf(stdout, "failure %s: %s\n", failure.TaskID, failure.Reason)
	}
}

func formatModels(models map[model.Role]string) string {
	values := make([]string, 0, len(models))
	for _, role := range model.Roles() {
		name, ok := models[role]
		if !ok {
			continue
		}
		values = append(values, string(role)+"="+name)
	}
	return strings.Join(values, ",")
}

func formatTaskIDs(ids []model.TaskID) string {
	values := make([]string, len(ids))
	for index, id := range ids {
		values[index] = string(id)
	}
	return strings.Join(values, ",")
}
