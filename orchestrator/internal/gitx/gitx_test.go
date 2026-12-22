package gitx_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/gitx"
)

func initRepository(t *testing.T) string {
	t.Helper()
	repository := t.TempDir()
	runGit(t, repository, "init", "-b", "main")
	runGit(t, repository, "config", "user.name", "Gitx Test")
	runGit(t, repository, "config", "user.email", "gitx@example.com")
	if err := os.WriteFile(filepath.Join(repository, "README.md"), []byte("seed\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, repository, "add", "README.md")
	runGit(t, repository, "commit", "-m", "init")
	return repository
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
	)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(stdout.String())
}

func TestRunnerRun(t *testing.T) {
	t.Parallel()
	repository := initRepository(t)
	runner := gitx.Runner{Dir: repository}
	cases := []struct {
		name       string
		args       []string
		wantStdout string
		wantErr    bool
	}{
		{name: "inside work tree", args: []string{"rev-parse", "--is-inside-work-tree"}, wantStdout: "true"},
		{name: "preserves spaced argument", args: []string{"config", "--get", "user.name"}, wantStdout: "Gitx Test"},
		{name: "missing revision", args: []string{"rev-parse", "--verify", "refs/heads/missing"}, wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result, err := runner.Run(t.Context(), tc.args...)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				var commandErr *gitx.CommandError
				if !errors.As(err, &commandErr) {
					t.Fatalf("error %v is not a CommandError", err)
				}
				if commandErr.ExitCode() == 0 {
					t.Fatalf("exit code = %d, want non-zero", commandErr.ExitCode())
				}
				if len(commandErr.Stderr) == 0 {
					t.Fatal("stderr was not preserved")
				}
				if result.ExitCode != commandErr.ExitCode() {
					t.Fatalf("result exit code = %d, want %d", result.ExitCode, commandErr.ExitCode())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v, stderr=%s", err, result.Stderr)
			}
			if got := strings.TrimSpace(string(result.Stdout)); got != tc.wantStdout {
				t.Fatalf("stdout = %q, want %q", got, tc.wantStdout)
			}
		})
	}
}

func TestRunnerRejectsEmptyArguments(t *testing.T) {
	t.Parallel()
	runner := gitx.Runner{Dir: t.TempDir()}
	if _, err := runner.Run(t.Context()); err == nil {
		t.Fatal("expected error for empty arguments")
	}
}

func TestRunnerDoesNotUseShell(t *testing.T) {
	t.Parallel()
	repository := initRepository(t)
	marker := filepath.Join(t.TempDir(), "injected")
	runner := gitx.Runner{Dir: repository}
	_, err := runner.Run(t.Context(), "rev-parse", "--verify", "HEAD; touch "+marker)
	if err == nil {
		t.Fatal("expected error for invalid revision")
	}
	if _, statErr := os.Stat(marker); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("shell metacharacters were interpreted: %v", statErr)
	}
}
