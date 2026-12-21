package worker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/proc"
)

const (
	defaultExecutable     = "claude"
	defaultPermissionMode = "acceptEdits"
	jsonSchema            = `{"type":"string"}`
)

var ErrInvalidRequest = errors.New("worker: invalid request")

type ClaudeRunner struct {
	Executable       string
	Models           map[model.Role]string
	Timeouts         map[model.Role]time.Duration
	EnvAllowlist     []string
	WorkspaceRoot    string
	PermissionMode   string
	ExtraArgs        []string
	StructuredOutput bool
	KillGrace        time.Duration
}

var _ AgentRunner = ClaudeRunner{}

func NewClaudeRunner(cfg model.Config, workspaceRoot string) ClaudeRunner {
	models := make(map[model.Role]string, len(cfg.Models))
	for role, name := range cfg.Models {
		models[role] = name
	}
	timeouts := make(map[model.Role]time.Duration, len(cfg.TimeoutsMin))
	for role, minutes := range cfg.TimeoutsMin {
		if minutes > 0 {
			timeouts[role] = time.Duration(minutes) * time.Minute
		}
	}
	return ClaudeRunner{
		Executable:       defaultExecutable,
		Models:           models,
		Timeouts:         timeouts,
		EnvAllowlist:     append([]string(nil), cfg.EnvAllowlist...),
		WorkspaceRoot:    workspaceRoot,
		PermissionMode:   cfg.Claude.PermissionMode,
		ExtraArgs:        append([]string(nil), cfg.Claude.ExtraArgs...),
		StructuredOutput: cfg.Claude.StructuredOutput,
	}
}

func (runner ClaudeRunner) Args(request Request) ([]string, error) {
	if err := validateRequest(request, runner.WorkspaceRoot); err != nil {
		return nil, err
	}
	modelName := strings.TrimSpace(runner.Models[request.Role])
	if modelName == "" {
		return nil, fmt.Errorf("%w: no model configured for role %s", ErrInvalidRequest, request.Role)
	}
	permissionMode := strings.TrimSpace(runner.PermissionMode)
	if permissionMode == "" {
		permissionMode = defaultPermissionMode
	}
	args := []string{
		"-p",
		fmt.Sprintf("/core-workflow:exec-step %s/%s --role=%s", request.Sprint, request.Task, request.Role),
		"--add-dir",
		runner.WorkspaceRoot,
		"--model",
		modelName,
		"--output-format",
		"json",
	}
	if !hasFlag(runner.ExtraArgs, "--json-schema") {
		args = append(args, "--json-schema", jsonSchema)
	}
	args = append(args, "--permission-mode", permissionMode)
	args = append(args, runner.ExtraArgs...)
	return args, nil
}

func (runner ClaudeRunner) Environment() []string {
	return proc.BuildEnv(runner.EnvAllowlist, []string{"AI_WORKSPACE_ROOT=" + runner.WorkspaceRoot})
}

func (runner ClaudeRunner) Run(ctx context.Context, request Request) (Result, error) {
	if ctx == nil {
		return Result{}, errors.New("worker: nil context")
	}
	args, err := runner.Args(request)
	if err != nil {
		return Result{}, err
	}
	timeout, ok := runner.Timeouts[request.Role]
	if !ok || timeout <= 0 {
		return Result{}, fmt.Errorf("%w: no timeout configured for role %s", ErrInvalidRequest, request.Role)
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	processResult, runErr := proc.Run(runCtx, proc.Command{
		Name:         runner.executable(),
		Args:         args,
		Dir:          request.Dir,
		EnvAllowlist: runner.EnvAllowlist,
		Env:          []string{"AI_WORKSPACE_ROOT=" + runner.WorkspaceRoot},
		KillGrace:    runner.KillGrace,
	})
	result := Result{
		ExitCode: processResult.ExitCode,
		Stdout:   append([]byte(nil), processResult.Stdout...),
		Stderr:   append([]byte(nil), processResult.Stderr...),
	}
	step, parseErr := ParseStepResult(result.Stdout)
	if parseErr == nil {
		result.Step = step
	}
	switch {
	case runErr != nil && parseErr != nil:
		return result, fmt.Errorf("worker: claude run failed: %w", errors.Join(runErr, parseErr))
	case runErr != nil:
		return result, fmt.Errorf("worker: claude run failed: %w", runErr)
	case parseErr != nil:
		return result, parseErr
	default:
		return result, nil
	}
}

func (runner ClaudeRunner) executable() string {
	if executable := strings.TrimSpace(runner.Executable); executable != "" {
		return executable
	}
	return defaultExecutable
}

func validateRequest(request Request, workspaceRoot string) error {
	if err := request.Sprint.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if err := request.Task.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if err := request.Role.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if strings.TrimSpace(request.Dir) == "" {
		return fmt.Errorf("%w: empty working directory", ErrInvalidRequest)
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return fmt.Errorf("%w: empty workspace root", ErrInvalidRequest)
	}
	if strings.ContainsRune(workspaceRoot, '\x00') || strings.ContainsRune(request.Dir, '\x00') {
		return fmt.Errorf("%w: null byte in path", ErrInvalidRequest)
	}
	return nil
}

func hasFlag(args []string, name string) bool {
	for _, arg := range args {
		if arg == name || strings.HasPrefix(arg, name+"=") {
			return true
		}
	}
	return false
}
