package worker_test

import (
	"slices"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/worker"
)

func TestClaudeRunnerPlanArgs(t *testing.T) {
	t.Parallel()
	workspaceRoot := "/workspace/root"
	baseRunner := worker.ClaudeRunner{
		Models:         map[model.Role]string{model.RoleCoder: "sonnet"},
		WorkspaceRoot:  workspaceRoot,
		PermissionMode: "acceptEdits",
	}
	schema := `{"type":"string"}`
	baseTail := []string{
		"--output-format", "json",
		"--json-schema", schema,
		"--permission-mode", "acceptEdits",
	}

	cases := []struct {
		name    string
		request worker.Request
		want    []string
	}{
		{
			name: "exec-step",
			request: worker.Request{
				Sprint: "sprint-02",
				Task:   "0003",
				Role:   model.RoleCoder,
				Mode:   worker.ModeExec,
				Dir:    "/worktree",
			},
			want: append([]string{
				"-p", "/core-workflow:exec-step sprint-02/0003 --role=coder",
				"--add-dir", workspaceRoot,
				"--model", "sonnet",
			}, baseTail...),
		},
		{
			name: "plan draft",
			request: worker.Request{
				Sprint:    "sprint-02",
				Statement: "0001",
				Mode:      worker.ModePlan,
				Dir:       "/worktree",
			},
			want: append([]string{
				"-p", "/core-workflow:plan-step sprint-02/0001",
				"--add-dir", workspaceRoot,
				"--model", "opus",
			}, baseTail...),
		},
		{
			name: "plan approved with feedback",
			request: worker.Request{
				Sprint:    "sprint-02",
				Statement: "0001",
				Mode:      worker.ModePlan,
				Approved:  true,
				Feedback:  ".ai-workspace/reports/sprint-02/statements/0001-reply.json",
				Dir:       "/worktree",
			},
			want: append([]string{
				"-p", "/core-workflow:plan-step sprint-02/0001 --approved --feedback=.ai-workspace/reports/sprint-02/statements/0001-reply.json",
				"--add-dir", workspaceRoot,
				"--model", "opus",
			}, baseTail...),
		},
		{
			name: "plan resume",
			request: worker.Request{
				Sprint:    "sprint-02",
				Statement: "0001",
				Mode:      worker.ModePlan,
				SessionID: "session-abc_123",
				Dir:       "/worktree",
			},
			want: []string{
				"-p", "/core-workflow:plan-step sprint-02/0001",
				"--add-dir", workspaceRoot,
				"--model", "opus",
				"--output-format", "json",
				"--resume", "session-abc_123",
				"--json-schema", schema,
				"--permission-mode", "acceptEdits",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			args, err := baseRunner.Args(tc.request)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(args, tc.want) {
				t.Fatalf("args = %q, want %q", args, tc.want)
			}
		})
	}
}

func TestParseSessionID(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		stdout string
		want   string
	}{
		{
			name:   "top level session id",
			stdout: `{"type":"result","session_id":"session-top","result":"PLAN_STEP_RESULT {}"}`,
			want:   "session-top",
		},
		{
			name:   "nested result object",
			stdout: `{"type":"result","result":{"session_id":"session-nested"}}`,
			want:   "session-nested",
		},
		{
			name:   "nested result string",
			stdout: `{"type":"result","result":"{\"session_id\":\"session-string\"}"}`,
			want:   "session-string",
		},
		{
			name:   "missing session id",
			stdout: `{"type":"result","subtype":"success","result":"PLAN_STEP_RESULT {\"sprint\":\"sprint-02\"}"}`,
			want:   "",
		},
		{
			name:   "corrupt json",
			stdout: `{"session_id":`,
			want:   "",
		},
		{
			name:   "session id survives corrupt marker",
			stdout: `{"session_id":"session-corrupt-marker","result":"PLAN_STEP_RESULT {\"sprint\":"}`,
			want:   "session-corrupt-marker",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := worker.ParseSessionID([]byte(tc.stdout)); got != tc.want {
				t.Fatalf("session id = %q, want %q", got, tc.want)
			}
		})
	}
}
