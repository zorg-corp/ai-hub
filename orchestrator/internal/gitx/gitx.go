package gitx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/proc"
)

type Runner struct {
	Dir          string
	EnvAllowlist []string
	Env          []string
	KillGrace    time.Duration
}

type Result struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
}

type CommandError struct {
	Args   []string
	Code   int
	Stderr []byte
	Err    error
}

func (err *CommandError) Error() string {
	command := "git"
	if len(err.Args) > 0 {
		command += " " + strings.Join(err.Args, " ")
	}
	stderr := strings.TrimSpace(string(err.Stderr))
	if stderr != "" {
		return fmt.Sprintf("gitx: %s exited with code %d: %s", command, err.Code, stderr)
	}
	return fmt.Sprintf("gitx: %s exited with code %d", command, err.Code)
}

func (err *CommandError) Unwrap() error {
	return err.Err
}

func (err *CommandError) ExitCode() int {
	return err.Code
}

func (runner Runner) Run(ctx context.Context, args ...string) (Result, error) {
	if ctx == nil {
		return Result{}, errors.New("gitx: nil context")
	}
	if len(args) == 0 {
		return Result{}, errors.New("gitx: empty git arguments")
	}
	commandArgs := append([]string(nil), args...)
	result, err := proc.Run(ctx, proc.Command{
		Name:         "git",
		Args:         commandArgs,
		Dir:          runner.Dir,
		EnvAllowlist: runner.envAllowlist(),
		Env:          runner.env(),
		KillGrace:    runner.KillGrace,
	})
	output := Result{
		ExitCode: result.ExitCode,
		Stdout:   append([]byte(nil), result.Stdout...),
		Stderr:   append([]byte(nil), result.Stderr...),
	}
	if err == nil {
		return output, nil
	}
	var exitErr *proc.ExitError
	if errors.As(err, &exitErr) {
		return output, &CommandError{
			Args:   commandArgs,
			Code:   exitErr.ExitCode(),
			Stderr: output.Stderr,
			Err:    err,
		}
	}
	return output, fmt.Errorf("gitx: run git %s: %w", strings.Join(commandArgs, " "), err)
}

func (runner Runner) envAllowlist() []string {
	if len(runner.EnvAllowlist) > 0 {
		return append([]string(nil), runner.EnvAllowlist...)
	}
	return []string{"PATH", "HOME"}
}

func (runner Runner) env() []string {
	env := append([]string(nil), runner.Env...)
	return append(env, "GIT_TERMINAL_PROMPT=0")
}
