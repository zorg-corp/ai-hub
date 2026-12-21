package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const DefaultKillGrace = 5 * time.Second

type Command struct {
	Name         string
	Args         []string
	Dir          string
	Env          []string
	EnvAllowlist []string
	Stdout       io.Writer
	Stderr       io.Writer
	KillGrace    time.Duration
}

type Result struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
}

type ExitError struct {
	Name string
	Code int
	Err  error
}

func (err *ExitError) Error() string {
	if err.Code >= 0 {
		return fmt.Sprintf("proc: %s exited with code %d: %v", err.Name, err.Code, err.Err)
	}
	return fmt.Sprintf("proc: %s failed: %v", err.Name, err.Err)
}

func (err *ExitError) Unwrap() error {
	return err.Err
}

func (err *ExitError) ExitCode() int {
	return err.Code
}

func Run(ctx context.Context, spec Command) (Result, error) {
	if ctx == nil {
		return Result{}, errors.New("proc: nil context")
	}
	if strings.TrimSpace(spec.Name) == "" {
		return Result{}, errors.New("proc: empty command name")
	}
	if err := validateEnv(spec.EnvAllowlist, spec.Env); err != nil {
		return Result{}, err
	}

	grace := spec.KillGrace
	if grace <= 0 {
		grace = DefaultKillGrace
	}

	var capturedStdout bytes.Buffer
	var capturedStderr bytes.Buffer
	stdout := spec.Stdout
	if stdout == nil {
		stdout = &capturedStdout
	}
	stderr := spec.Stderr
	if stderr == nil {
		stderr = &capturedStderr
	}

	cmd := exec.CommandContext(ctx, spec.Name, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = BuildEnv(spec.EnvAllowlist, spec.Env)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = grace

	done := make(chan struct{})
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		pid := cmd.Process.Pid
		if err := signalGroup(pid, syscall.SIGTERM); err != nil {
			return fmt.Errorf("terminate process group %d: %w", pid, err)
		}
		go killAfter(pid, grace, done)
		return nil
	}

	err := cmd.Run()
	close(done)

	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}
	terminateGroup(pid, grace)

	result := Result{
		Stdout: append([]byte(nil), capturedStdout.Bytes()...),
		Stderr: append([]byte(nil), capturedStderr.Bytes()...),
	}
	if err == nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return result, &ExitError{Name: spec.Name, Code: 0, Err: ctxErr}
		}
		return result, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.ExitCode = exitErr.ExitCode()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return result, &ExitError{Name: spec.Name, Code: result.ExitCode, Err: ctxErr}
		}
		return result, &ExitError{Name: spec.Name, Code: result.ExitCode, Err: err}
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, &ExitError{Name: spec.Name, Code: -1, Err: ctxErr}
	}
	return result, fmt.Errorf("proc: run %s: %w", spec.Name, err)
}

func BuildEnv(allowlist []string, extra []string) []string {
	values := make(map[string]string, len(allowlist)+len(extra))
	order := make([]string, 0, len(allowlist)+len(extra))
	add := func(name string, value string) {
		if _, ok := values[name]; !ok {
			order = append(order, name)
		}
		values[name] = value
	}
	for _, name := range allowlist {
		if value, ok := os.LookupEnv(name); ok {
			add(name, value)
		}
	}
	for _, entry := range extra {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || name == "" {
			continue
		}
		add(name, value)
	}
	env := make([]string, 0, len(order))
	for _, name := range order {
		env = append(env, name+"="+values[name])
	}
	return env
}

func validateEnv(allowlist []string, extra []string) error {
	for _, name := range allowlist {
		if name == "" {
			return errors.New("proc: empty env allowlist entry")
		}
		if strings.ContainsAny(name, "=\x00") {
			return fmt.Errorf("proc: invalid env allowlist entry %q", name)
		}
	}
	for _, entry := range extra {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || name == "" {
			return fmt.Errorf("proc: invalid env entry %q", entry)
		}
		if strings.ContainsRune(name, '\x00') || strings.ContainsRune(entry, '\x00') {
			return fmt.Errorf("proc: invalid env entry %q", entry)
		}
	}
	return nil
}

func signalGroup(pid int, signal syscall.Signal) error {
	if pid <= 0 {
		return nil
	}
	if err := syscall.Kill(-pid, signal); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	return nil
}

func killAfter(pid int, grace time.Duration, done <-chan struct{}) {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-timer.C:
		_ = signalGroup(pid, syscall.SIGKILL)
	case <-done:
	}
}

func terminateGroup(pid int, grace time.Duration) {
	if pid <= 0 {
		return
	}
	if err := syscall.Kill(-pid, 0); err != nil {
		return
	}
	_ = signalGroup(pid, syscall.SIGTERM)
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pid, 0); err != nil {
			if errors.Is(err, syscall.ESRCH) {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = signalGroup(pid, syscall.SIGKILL)
}
