package worker

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/proc"
)

const (
	defaultExecutable     = "claude"
	defaultPermissionMode = "acceptEdits"
	defaultPlanModel      = "opus"
	defaultPlanTimeout    = 30 * time.Minute
	jsonSchema            = `{"type":"string"}`
)

var (
	ErrInvalidRequest = errors.New("worker: invalid request")
	sessionIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type ClaudeRunner struct {
	Executable       string
	Models           map[model.Role]string
	Timeouts         map[model.Role]time.Duration
	PlanModel        string
	PlanTimeout      time.Duration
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
	planModel := strings.TrimSpace(cfg.Plan.Model)
	if planModel == "" {
		planModel = defaultPlanModel
	}
	planTimeout := defaultPlanTimeout
	if cfg.Plan.TimeoutMin > 0 {
		planTimeout = time.Duration(cfg.Plan.TimeoutMin) * time.Minute
	}
	return ClaudeRunner{
		Executable:       defaultExecutable,
		Models:           models,
		Timeouts:         timeouts,
		PlanModel:        planModel,
		PlanTimeout:      planTimeout,
		EnvAllowlist:     append([]string(nil), cfg.EnvAllowlist...),
		WorkspaceRoot:    workspaceRoot,
		PermissionMode:   cfg.Claude.PermissionMode,
		ExtraArgs:        append([]string(nil), cfg.Claude.ExtraArgs...),
		StructuredOutput: cfg.Claude.StructuredOutput,
	}
}

func (runner ClaudeRunner) Args(request Request) ([]string, error) {
	mode, err := resolveMode(request.Mode)
	if err != nil {
		return nil, err
	}
	if err := validateRequest(request, mode, runner.WorkspaceRoot); err != nil {
		return nil, err
	}
	modelName, err := runner.modelName(mode, request.Role)
	if err != nil {
		return nil, err
	}
	permissionMode := strings.TrimSpace(runner.PermissionMode)
	if permissionMode == "" {
		permissionMode = defaultPermissionMode
	}
	args := []string{
		"-p",
		buildPrompt(request, mode),
		"--add-dir",
		runner.WorkspaceRoot,
		"--model",
		modelName,
		"--output-format",
		"json",
	}
	if request.SessionID != "" {
		args = append(args, "--resume", request.SessionID)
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
	mode, err := resolveMode(request.Mode)
	if err != nil {
		return Result{}, err
	}
	args, err := runner.Args(request)
	if err != nil {
		return Result{}, err
	}
	timeout, err := runner.timeout(mode, request.Role)
	if err != nil {
		return Result{}, err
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
		SessionID: ParseSessionID(processResult.Stdout),
		ExitCode:  processResult.ExitCode,
		Stdout:    append([]byte(nil), processResult.Stdout...),
		Stderr:    append([]byte(nil), processResult.Stderr...),
	}
	var parseErr error
	if mode == ModePlan {
		plan, err := ParsePlanStepResult(result.Stdout)
		if err == nil {
			result.Plan = plan
		} else {
			parseErr = err
		}
	} else {
		step, err := ParseStepResult(result.Stdout)
		if err == nil {
			result.Step = step
		} else {
			parseErr = err
		}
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

func (runner ClaudeRunner) modelName(mode Mode, role model.Role) (string, error) {
	if mode == ModePlan {
		if name := strings.TrimSpace(runner.PlanModel); name != "" {
			return name, nil
		}
		return defaultPlanModel, nil
	}
	name := strings.TrimSpace(runner.Models[role])
	if name == "" {
		return "", fmt.Errorf("%w: no model configured for role %s", ErrInvalidRequest, role)
	}
	return name, nil
}

func (runner ClaudeRunner) timeout(mode Mode, role model.Role) (time.Duration, error) {
	if mode == ModePlan {
		if runner.PlanTimeout > 0 {
			return runner.PlanTimeout, nil
		}
		return defaultPlanTimeout, nil
	}
	timeout, ok := runner.Timeouts[role]
	if !ok || timeout <= 0 {
		return 0, fmt.Errorf("%w: no timeout configured for role %s", ErrInvalidRequest, role)
	}
	return timeout, nil
}

func (runner ClaudeRunner) executable() string {
	if executable := strings.TrimSpace(runner.Executable); executable != "" {
		return executable
	}
	return defaultExecutable
}

func resolveMode(mode Mode) (Mode, error) {
	switch mode {
	case "", ModeExec:
		return ModeExec, nil
	case ModePlan:
		return ModePlan, nil
	default:
		return "", fmt.Errorf("%w: unsupported mode %q", ErrInvalidRequest, string(mode))
	}
}

func buildPrompt(request Request, mode Mode) string {
	if mode == ModePlan {
		prompt := fmt.Sprintf("/core-workflow:plan-step %s/%s", request.Sprint, request.Statement)
		if request.Approved {
			prompt += " --approved"
		}
		if request.Feedback != "" {
			prompt += " --feedback=" + request.Feedback
		}
		return prompt
	}
	return fmt.Sprintf("/core-workflow:exec-step %s/%s --role=%s", request.Sprint, request.Task, request.Role)
}

func validateRequest(request Request, mode Mode, workspaceRoot string) error {
	if err := request.Sprint.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if mode == ModePlan {
		if err := request.Statement.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}
	} else {
		if err := request.Task.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}
		if err := request.Role.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}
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
	if request.SessionID != "" && !sessionIDPattern.MatchString(request.SessionID) {
		return fmt.Errorf("%w: invalid session id", ErrInvalidRequest)
	}
	if request.Feedback != "" && strings.ContainsAny(request.Feedback, " \t\r\n\x00") {
		return fmt.Errorf("%w: invalid feedback path", ErrInvalidRequest)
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
