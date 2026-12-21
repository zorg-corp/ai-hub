package orchestrator_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBuildRunnerScript(t *testing.T) {
	t.Parallel()
	binary := buildRunnerBinary(t)
	info, err := os.Stat(binary)
	if err != nil {
		t.Fatalf("stat built binary: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("built binary %s is not executable: %s", binary, info.Mode())
	}

	t.Run("version", func(t *testing.T) {
		stdout, stderr, code := runBuiltBinary(t, binary, "version")
		if code != 0 {
			t.Fatalf("version exit code = %d, want 0\nstderr:\n%s", code, stderr)
		}
		fields := strings.Fields(strings.TrimSpace(stdout))
		if len(fields) != 2 || fields[0] != "ai-runner" || fields[1] == "" {
			t.Fatalf("version output = %q, want \"ai-runner <version>\"", stdout)
		}
	})

	t.Run("missing sprint", func(t *testing.T) {
		_, stderr, code := runBuiltBinary(t, binary, "run")
		if code != 2 {
			t.Fatalf("run without --sprint exit code = %d, want 2\nstderr:\n%s", code, stderr)
		}
		if !strings.Contains(stderr, "run flags:") || !strings.Contains(stderr, "--sprint=<sprint-id>") {
			t.Fatalf("stderr does not contain a usage hint:\n%s", stderr)
		}
	})
}

func buildRunnerBinary(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	root := filepath.Dir(filepath.Dir(file))
	output := filepath.Join(t.TempDir(), "ai-runner")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, filepath.Join(root, "bin", "build-runner.sh"), "--output", output)
	command.Dir = root
	if data, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build ai-runner via script: %v\n%s", err, data)
	}
	return output
}

func runBuiltBinary(t *testing.T, binary string, args ...string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, binary, args...)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	}
	t.Fatalf("run built binary: %v\nstderr:\n%s", err, stderr.String())
	return "", "", -1
}
