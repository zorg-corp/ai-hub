package worker_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/worker"
)

func TestClaudeRunnerParsesFakeAgentOutput(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		script     string
		wantRole   model.Role
		wantStatus model.Status
	}{
		{
			name:       "result string",
			script:     `{"type":"result","subtype":"success","is_error":false,"result":"EXEC_STEP_RESULT {\"sprint\":\"sprint-01\",\"task\":\"0006\",\"role\":\"coder\",\"status\":\"review\",\"verdict\":null,\"report\":\"r.md\",\"ok\":true}"}`,
			wantRole:   model.RoleCoder,
			wantStatus: model.StatusReview,
		},
		{
			name:       "result object",
			script:     `{"type":"result","result":{"sprint":"sprint-01","task":"0006","role":"reviewer","status":"done","verdict":"APPROVED","ok":true}}`,
			wantRole:   model.RoleReviewer,
			wantStatus: model.StatusDone,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			argsFile := filepath.Join(t.TempDir(), "argv.txt")
			executable := writeExecutable(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+argsFile+"'\nprintf '%s\\n' '"+tc.script+"'\n")
			runner := worker.ClaudeRunner{
				Executable:     executable,
				Models:         map[model.Role]string{model.RoleCoder: "sonnet", model.RoleReviewer: "opus"},
				Timeouts:       map[model.Role]time.Duration{model.RoleCoder: 5 * time.Second, model.RoleReviewer: 5 * time.Second},
				EnvAllowlist:   []string{"PATH"},
				WorkspaceRoot:  t.TempDir(),
				PermissionMode: "acceptEdits",
				KillGrace:      time.Second,
			}
			result, err := runner.Run(t.Context(), worker.Request{
				Sprint: "sprint-01",
				Task:   "0006",
				Role:   model.RoleCoder,
				Dir:    t.TempDir(),
			})
			if err != nil {
				t.Fatalf("unexpected error: %v, stderr=%s", err, result.Stderr)
			}
			if result.ExitCode != 0 {
				t.Fatalf("exit code = %d, want 0", result.ExitCode)
			}
			if result.Step.TaskID != "0006" || result.Step.Role != tc.wantRole || result.Step.Status != tc.wantStatus {
				t.Fatalf("step = %+v, want task 0006 role %s status %s", result.Step, tc.wantRole, tc.wantStatus)
			}
			if ok, found := result.Step.Payload["ok"].(bool); !found || !ok {
				t.Fatalf("payload ok = %v", result.Step.Payload["ok"])
			}
			if len(result.Stdout) == 0 {
				t.Fatal("stdout was not preserved")
			}
			rawArgv, err := os.ReadFile(argsFile)
			if err != nil {
				t.Fatalf("read fake claude argv: %v", err)
			}
			argv := strings.Split(strings.TrimSpace(string(rawArgv)), "\n")
			if len(argv) < 2 || argv[0] != "-p" || argv[1] != "/core-workflow:exec-step sprint-01/0006 --role=coder" {
				t.Fatalf("argv = %q, want canonical exec-step prompt", argv)
			}
		})
	}
}

func TestClaudeRunnerTimeoutKillsProcessGroup(t *testing.T) {
	home := t.TempDir()
	parentPIDFile := filepath.Join(home, "parent.pid")
	childPIDFile := filepath.Join(home, "child.pid")
	t.Setenv("WORKER_PARENT_PID_FILE", parentPIDFile)
	t.Setenv("WORKER_CHILD_PID_FILE", childPIDFile)
	executable := writeExecutable(t, `#!/bin/sh
echo $$ > "$WORKER_PARENT_PID_FILE"
sleep 30 &
echo $! > "$WORKER_CHILD_PID_FILE"
trap '' TERM
sleep 30
`)
	const timeout = 750 * time.Millisecond
	const grace = 200 * time.Millisecond
	runner := worker.ClaudeRunner{
		Executable:    executable,
		Models:        map[model.Role]string{model.RoleCoder: "sonnet"},
		Timeouts:      map[model.Role]time.Duration{model.RoleCoder: timeout},
		EnvAllowlist:  []string{"PATH", "WORKER_PARENT_PID_FILE", "WORKER_CHILD_PID_FILE"},
		WorkspaceRoot: home,
		KillGrace:     grace,
	}
	start := time.Now()
	result, err := runner.Run(t.Context(), worker.Request{
		Sprint: "sprint-01",
		Task:   "0006",
		Role:   model.RoleCoder,
		Dir:    home,
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, does not wrap context deadline", err)
	}
	if elapsed < timeout {
		t.Fatalf("run finished in %s, want at least %s", elapsed, timeout)
	}
	if len(result.Stderr) > 0 {
		t.Logf("stderr: %s", result.Stderr)
	}
	parentPID := readPID(t, parentPIDFile)
	waitProcessGone(t, parentPID, 5*time.Second)
	childPID := readPID(t, childPIDFile)
	waitProcessGone(t, childPID, 5*time.Second)
}

func writeExecutable(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-claude")
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write fake executable: %v", err)
	}
	return path
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse pid: %v", err)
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
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return false
	}
	return fields[2] != "Z"
}
