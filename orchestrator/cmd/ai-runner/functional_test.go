package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestFunctionalRunResolvesWorkspaceRoot(t *testing.T) {
	t.Parallel()
	binary := buildBinary(t)
	cases := []struct {
		name       string
		useFlag    bool
		useEnv     bool
		flagStatus model.Status
		envStatus  model.Status
		cwdStatus  model.Status
	}{
		{
			name:       "flag takes precedence over environment",
			useFlag:    true,
			useEnv:     true,
			flagStatus: model.StatusDone,
			envStatus:  model.StatusBlocked,
			cwdStatus:  model.StatusBlocked,
		},
		{
			name:       "environment variable",
			useEnv:     true,
			flagStatus: model.StatusBlocked,
			envStatus:  model.StatusDone,
			cwdStatus:  model.StatusBlocked,
		},
		{
			name:       "working directory",
			flagStatus: model.StatusBlocked,
			envStatus:  model.StatusBlocked,
			cwdStatus:  model.StatusDone,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			flagged := t.TempDir()
			environment := t.TempDir()
			repository := t.TempDir()
			writeTask(t, flagged, "0001", model.RoleCoder, tc.flagStatus)
			writeTask(t, environment, "0002", model.RoleCoder, tc.envStatus)
			writeTask(t, repository, "0003", model.RoleCoder, tc.cwdStatus)
			args := []string{"run", "--sprint=sprint-01"}
			env := withoutEnv(os.Environ(), "AI_WORKSPACE_ROOT")
			if tc.useFlag {
				args = append(args, "--workspace="+flagged)
			}
			if tc.useEnv {
				env = append(env, "AI_WORKSPACE_ROOT="+environment)
			}
			stdout, stderr, code := runBinary(t, binary, repository, env, args...)
			if code != exitOK {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, stdout, stderr)
			}
			if !strings.Contains(stdout, "completed=1") || strings.Contains(stdout, "blocked=1") {
				t.Fatalf("workspace root resolution is wrong:\n%s", stdout)
			}
		})
	}
}

func TestFunctionalRunReportsIncompleteSprint(t *testing.T) {
	t.Parallel()
	binary := buildBinary(t)
	workspace := t.TempDir()
	writeTask(t, workspace, "0001", model.RoleCoder, model.StatusBlocked)
	stdout, stderr, code := runBinary(t, binary, t.TempDir(), nil, "run", "--sprint=sprint-01", "--workspace="+workspace)
	if code != exitIncomplete {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitIncomplete, stdout, stderr)
	}
	if !strings.Contains(stdout, "blocked=1") {
		t.Fatalf("stdout does not report a blocked task:\n%s", stdout)
	}
}

func TestFunctionalRunDryRunModelOverride(t *testing.T) {
	t.Parallel()
	binary := buildBinary(t)
	workspace := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "ai-runner.yaml")
	if err := os.WriteFile(configPath, []byte("models:\n  coder: haiku\n  tester: haiku\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	stdout, stderr, code := runBinary(t, binary, t.TempDir(), nil,
		"run", "--sprint=sprint-01", "--workspace="+workspace, "--config="+configPath, "--model=coder=opus", "--dry-run")
	if code != exitOK {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, stdout, stderr)
	}
	if !strings.Contains(stdout, "models=coder=opus,tester=haiku") {
		t.Fatalf("model flag did not override the config:\n%s", stdout)
	}
}

func TestFunctionalUsageErrors(t *testing.T) {
	t.Parallel()
	binary := buildBinary(t)
	workspace := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing")
	invalidConfig := filepath.Join(t.TempDir(), "ai-runner.yaml")
	if err := os.WriteFile(invalidConfig, []byte("max_workers: 0\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cases := []struct {
		name string
		args []string
	}{
		{name: "invalid sprint", args: []string{"run", "--sprint=demo", "--workspace=" + workspace}},
		{name: "missing sprint", args: []string{"run", "--workspace=" + workspace}},
		{name: "missing workspace", args: []string{"run", "--sprint=sprint-01", "--workspace=" + missing}},
		{name: "invalid config", args: []string{"run", "--sprint=sprint-01", "--workspace=" + workspace, "--config=" + invalidConfig}},
		{name: "unknown flag", args: []string{"run", "--sprint=sprint-01", "--bogus"}},
		{name: "daemon unknown flag", args: []string{"daemon", "--sprint=sprint-01", "--bogus"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, code := runBinary(t, binary, t.TempDir(), nil, tc.args...)
			if code != exitUsage {
				t.Fatalf("exit code = %d, want %d", code, exitUsage)
			}
		})
	}
}

func TestFunctionalDaemonHandlesTaskAndStopsOnSIGTERM(t *testing.T) {
	t.Parallel()
	binary := buildBinary(t)
	workspace := t.TempDir()
	repository := t.TempDir()
	command := exec.Command(binary, "daemon", "--sprint=sprint-01", "--interval=50ms")
	command.Dir = repository
	command.Env = append(withoutEnv(os.Environ(), "AI_WORKSPACE_ROOT"), "AI_WORKSPACE_ROOT="+workspace)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdoutPipe, err := command.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	pid := command.Process.Pid

	lines := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(stdoutPipe)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()

	waitForLine(t, lines, "ai-runner daemon:", 10*time.Second)
	writeTask(t, workspace, "0001", model.RoleCoder, model.StatusDone)
	waitForLine(t, lines, "completed=1", 10*time.Second)

	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal daemon: %v", err)
	}
	wait := make(chan error, 1)
	go func() {
		wait <- command.Wait()
	}()
	select {
	case waitErr := <-wait:
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				t.Fatalf("daemon exit code = %d, want 0\nstderr:\n%s", exitErr.ExitCode(), stderr.String())
			}
			t.Fatalf("wait daemon: %v", waitErr)
		}
	case <-time.After(10 * time.Second):
		_ = command.Process.Kill()
		t.Fatalf("daemon did not stop after SIGTERM\nstderr:\n%s", stderr.String())
	}

	if err := syscall.Kill(-pid, 0); err == nil {
		t.Fatalf("daemon left orphan processes in group %d", pid)
	} else if !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("inspect process group %d: %v", pid, err)
	}
}

func TestFunctionalDaemonUsesConfigAndWorkspaceFlags(t *testing.T) {
	t.Parallel()
	binary := buildBinary(t)
	workspace := t.TempDir()
	configDirectory := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDirectory, "ai-runner.yaml"), []byte("project_id: sample\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	command := exec.Command(binary, "daemon", "--sprint=sprint-01", "--interval=50ms", "--workspace="+workspace, "--config=ai-runner.yaml")
	command.Dir = configDirectory
	command.Env = withoutEnv(os.Environ(), "AI_WORKSPACE_ROOT")
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdoutPipe, err := command.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	pid := command.Process.Pid
	finished := false
	defer func() {
		if finished {
			return
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = command.Wait()
	}()

	lines := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(stdoutPipe)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()

	line := waitForLine(t, lines, "ai-runner daemon:", 10*time.Second)
	if !strings.Contains(line, "workspace="+workspace) {
		t.Fatalf("startup line does not use --workspace:\n%s", line)
	}
	if !strings.Contains(line, "project_id=sample") {
		t.Fatalf("startup line does not use --config:\n%s", line)
	}

	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal daemon: %v", err)
	}
	wait := make(chan error, 1)
	go func() {
		wait <- command.Wait()
	}()
	select {
	case waitErr := <-wait:
		finished = true
		if waitErr != nil {
			t.Fatalf("wait daemon: %v\nstderr:\n%s", waitErr, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("daemon did not stop after SIGTERM\nstderr:\n%s", stderr.String())
	}

	if err := syscall.Kill(-pid, 0); err == nil {
		t.Fatalf("daemon left orphan processes in group %d", pid)
	} else if !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("inspect process group %d: %v", pid, err)
	}
}

func buildBinary(t *testing.T) string {
	t.Helper()
	output := filepath.Join(t.TempDir(), "ai-runner")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "build", "-o", output, ".")
	command.Dir = packageDirectory(t)
	command.Env = append(os.Environ(), "CGO_ENABLED=0")
	if data, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build ai-runner: %v\n%s", err, data)
	}
	return output
}

func packageDirectory(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve package directory")
	}
	return filepath.Dir(file)
}

func runBinary(t *testing.T, binary string, dir string, env []string, args ...string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, binary, args...)
	command.Dir = dir
	if env != nil {
		command.Env = env
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err == nil {
		return stdout.String(), stderr.String(), exitOK
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	}
	t.Fatalf("run ai-runner: %v\nstderr:\n%s", err, stderr.String())
	return "", "", -1
}

func waitForLine(t *testing.T, lines <-chan string, substring string, timeout time.Duration) string {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("output closed before %q", substring)
			}
			if strings.Contains(line, substring) {
				return line
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for %q", substring)
		}
	}
}

func withoutEnv(env []string, name string) []string {
	prefix := name + "="
	filtered := make([]string, 0, len(env))
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func writeTask(t *testing.T, root string, id string, role model.Role, status model.Status) string {
	t.Helper()
	directory := filepath.Join(root, ".ai-workspace", "tasks", "sprint-01", string(role))
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("create task directory: %v", err)
	}
	path := filepath.Join(directory, id+"-task.md")
	content := fmt.Sprintf("---\nid: %q\nsprint: \"sprint-01\"\ntitle: %q\nrole: %q\nstatus: %q\ntarget_apps: []\ndepends_on: []\nstatement_path: \".ai-workspace/reports/sprint-01/statements/0001.md\"\nreport_path: %q\ntest_cases: []\n---\n## Context\n",
		id, "Task "+id, role, status, ".ai-workspace/reports/sprint-01/"+string(role)+"/"+id+"-task.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write task file: %v", err)
	}
	return path
}
