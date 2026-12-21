package proc_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/proc"
)

func TestProcHelper(t *testing.T) {
	mode := os.Getenv("PROC_HELPER_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "print":
		fmt.Println("helper-output")
		os.Exit(0)
	case "exit":
		os.Exit(3)
	case "env":
		fmt.Printf("allowed=%s denied=%s\n", os.Getenv("PROC_ALLOWED"), os.Getenv("PROC_DENIED"))
		os.Exit(0)
	case "tree":
		child := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestProcHelper$")
		child.Env = append(os.Environ(), "PROC_HELPER_MODE=child-ignore")
		if err := child.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(4)
		}
		if err := os.WriteFile(os.Getenv("PROC_CHILD_FILE"), []byte(strconv.Itoa(child.Process.Pid)), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(5)
		}
		signal.Ignore(syscall.SIGTERM)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "child-ignore":
		signal.Ignore(syscall.SIGTERM)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode %q\n", mode)
		os.Exit(6)
	}
}

func TestRunModes(t *testing.T) {
	executable := testExecutable(t)
	t.Setenv("PROC_DENIED", "secret")
	cases := []struct {
		name        string
		mode        string
		allowlist   []string
		extra       []string
		wantStdout  string
		wantMissing string
		wantCode    int
		wantErr     bool
	}{
		{
			name:       "captures output",
			mode:       "print",
			wantStdout: "helper-output",
		},
		{
			name:     "propagates exit code",
			mode:     "exit",
			wantCode: 3,
			wantErr:  true,
		},
		{
			name:        "filters environment by allowlist",
			mode:        "env",
			allowlist:   []string{"PROC_HELPER_MODE", "PROC_ALLOWED"},
			extra:       []string{"PROC_ALLOWED=yes"},
			wantStdout:  "allowed=yes",
			wantMissing: "secret",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := append([]string{"PROC_HELPER_MODE=" + tc.mode}, tc.extra...)
			result, err := proc.Run(context.Background(), proc.Command{
				Name:         executable,
				Args:         []string{"-test.run=^TestProcHelper$"},
				EnvAllowlist: tc.allowlist,
				Env:          env,
			})
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				var exitErr *proc.ExitError
				if !errors.As(err, &exitErr) {
					t.Fatalf("error %v is not an ExitError", err)
				}
				if exitErr.ExitCode() != tc.wantCode {
					t.Fatalf("exit code = %d, want %d", exitErr.ExitCode(), tc.wantCode)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v, stderr=%s", err, result.Stderr)
			}
			stdout := string(result.Stdout)
			if !strings.Contains(stdout, tc.wantStdout) {
				t.Fatalf("stdout %q does not contain %q", stdout, tc.wantStdout)
			}
			if tc.wantMissing != "" && strings.Contains(stdout, tc.wantMissing) {
				t.Fatalf("stdout %q leaks %q", stdout, tc.wantMissing)
			}
		})
	}
}

func TestRunKillsProcessGroupOnTimeout(t *testing.T) {
	t.Parallel()
	executable := testExecutable(t)
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	const (
		timeout = 400 * time.Millisecond
		grace   = 150 * time.Millisecond
	)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	start := time.Now()
	result, err := proc.Run(ctx, proc.Command{
		Name:         executable,
		Args:         []string{"-test.run=^TestProcHelper$"},
		EnvAllowlist: []string{"PROC_HELPER_MODE", "PROC_CHILD_FILE"},
		Env:          []string{"PROC_HELPER_MODE=tree", "PROC_CHILD_FILE=" + pidFile},
		KillGrace:    grace,
	})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error %v does not wrap context deadline", err)
	}
	var exitErr *proc.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("error %v is not an ExitError", err)
	}
	if elapsed < timeout+grace {
		t.Fatalf("command finished in %s, expected at least %s to apply SIGKILL grace", elapsed, timeout+grace)
	}

	pid := readPID(t, pidFile)
	waitProcessGone(t, pid, 3*time.Second)
	if bytes := string(result.Stderr); strings.Contains(bytes, "unknown helper mode") {
		t.Fatalf("helper failed: %s", bytes)
	}
}

func testExecutable(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	return executable
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read child pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse child pid: %v", err)
	}
	return pid
}

func waitProcessGone(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("process %d is still alive", pid)
}

func processAlive(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return false
	}
	return fields[2] != "Z"
}

func TestRunRejectsInvalidEnvironment(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		allowlist []string
		extra     []string
	}{
		{name: "empty allowlist entry", allowlist: []string{""}},
		{name: "allowlist with assignment", allowlist: []string{"PATH=/bin"}},
		{name: "malformed extra entry", extra: []string{"NO_VALUE"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := proc.Run(context.Background(), proc.Command{
				Name:         "true",
				EnvAllowlist: tc.allowlist,
				Env:          tc.extra,
			})
			if err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
