package worker_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/worker"
)

func TestClaudeRunnerArgs(t *testing.T) {
	t.Parallel()
	workspaceRoot := "/workspace/root"
	baseRunner := worker.ClaudeRunner{
		Models: map[model.Role]string{
			model.RoleCoder:            "sonnet",
			model.RoleReviewer:         "opus",
			model.RoleSecurityReviewer: "sonnet",
		},
		WorkspaceRoot:  workspaceRoot,
		PermissionMode: "acceptEdits",
	}
	validRequest := worker.Request{Sprint: "sprint-01", Task: "0001", Role: model.RoleCoder, Dir: "/worktree"}

	cases := []struct {
		name    string
		runner  worker.ClaudeRunner
		request worker.Request
		wantErr bool
		verify  func(t *testing.T, args []string)
	}{
		{
			name:    "coder argv",
			runner:  baseRunner,
			request: validRequest,
			verify: func(t *testing.T, args []string) {
				t.Helper()
				if value, ok := flagValue(args, "-p"); !ok || value != "/core-workflow:exec-step sprint-01/0001 --role=coder" {
					t.Fatalf("prompt = %q, want exec-step prompt", value)
				}
				if value, ok := flagValue(args, "--add-dir"); !ok || value != workspaceRoot {
					t.Fatalf("add-dir = %q, want %q", value, workspaceRoot)
				}
				if value, ok := flagValue(args, "--model"); !ok || value != "sonnet" {
					t.Fatalf("model = %q, want sonnet", value)
				}
				if value, ok := flagValue(args, "--output-format"); !ok || value != "json" {
					t.Fatalf("output-format = %q, want json", value)
				}
				if value, ok := flagValue(args, "--json-schema"); !ok || value != `{"type":"string"}` {
					t.Fatalf("json-schema = %q", value)
				}
				if value, ok := flagValue(args, "--permission-mode"); !ok || value != "acceptEdits" {
					t.Fatalf("permission-mode = %q, want acceptEdits", value)
				}
				if slices.Contains(args, "sh") || slices.Contains(args, "bash") || slices.Contains(args, "-c") {
					t.Fatalf("argv uses shell: %v", args)
				}
				if slices.ContainsFunc(args, func(arg string) bool { return strings.Contains(arg, "--allowedTools") }) {
					t.Fatalf("argv restricts tools: %v", args)
				}
			},
		},
		{
			name:    "reviewer model",
			runner:  baseRunner,
			request: worker.Request{Sprint: "sprint-123", Task: "1234", Role: model.RoleReviewer, Dir: "/worktree"},
			verify: func(t *testing.T, args []string) {
				t.Helper()
				if value, ok := flagValue(args, "--model"); !ok || value != "opus" {
					t.Fatalf("model = %q, want opus", value)
				}
				if value, ok := flagValue(args, "-p"); !ok || value != "/core-workflow:exec-step sprint-123/1234 --role=reviewer" {
					t.Fatalf("prompt = %q", value)
				}
			},
		},
		{
			name:    "security reviewer prompt",
			runner:  baseRunner,
			request: worker.Request{Sprint: "sprint-01", Task: "0001", Role: model.RoleSecurityReviewer, Dir: "/worktree"},
			verify: func(t *testing.T, args []string) {
				t.Helper()
				if value, ok := flagValue(args, "-p"); !ok || value != "/core-workflow:exec-step sprint-01/0001 --role=security-reviewer" {
					t.Fatalf("prompt = %q", value)
				}
			},
		},
		{
			name: "default permission mode",
			runner: worker.ClaudeRunner{
				Models:        map[model.Role]string{model.RoleCoder: "sonnet"},
				WorkspaceRoot: workspaceRoot,
			},
			request: validRequest,
			verify: func(t *testing.T, args []string) {
				t.Helper()
				if value, ok := flagValue(args, "--permission-mode"); !ok || value != "acceptEdits" {
					t.Fatalf("permission-mode = %q, want acceptEdits", value)
				}
			},
		},
		{
			name: "schema conflict keeps only json output",
			runner: worker.ClaudeRunner{
				Models:        map[model.Role]string{model.RoleCoder: "sonnet"},
				WorkspaceRoot: workspaceRoot,
				ExtraArgs:     []string{"--json-schema", `{"type":"object"}`},
			},
			request: validRequest,
			verify: func(t *testing.T, args []string) {
				t.Helper()
				if slices.Contains(args, `{"type":"string"}`) {
					t.Fatalf("default schema conflicts with extra args: %v", args)
				}
				if value, ok := flagValue(args, "--output-format"); !ok || value != "json" {
					t.Fatalf("output-format = %q, want json", value)
				}
				if values := flagValues(args, "--json-schema"); len(values) != 1 || values[0] != `{"type":"object"}` {
					t.Fatalf("json-schema values = %v", values)
				}
			},
		},
		{
			name:    "invalid sprint",
			runner:  baseRunner,
			request: worker.Request{Sprint: "sprint-1", Task: "0006", Role: model.RoleCoder, Dir: "/worktree"},
			wantErr: true,
		},
		{
			name:    "invalid task traversal",
			runner:  baseRunner,
			request: worker.Request{Sprint: "sprint-01", Task: "../0006", Role: model.RoleCoder, Dir: "/worktree"},
			wantErr: true,
		},
		{
			name:    "invalid role",
			runner:  baseRunner,
			request: worker.Request{Sprint: "sprint-01", Task: "0006", Role: "hacker", Dir: "/worktree"},
			wantErr: true,
		},
		{
			name:    "empty working directory",
			runner:  baseRunner,
			request: worker.Request{Sprint: "sprint-01", Task: "0006", Role: model.RoleCoder, Dir: " "},
			wantErr: true,
		},
		{
			name:    "empty workspace root",
			runner:  worker.ClaudeRunner{Models: map[model.Role]string{model.RoleCoder: "sonnet"}},
			request: validRequest,
			wantErr: true,
		},
		{
			name:    "missing model",
			runner:  worker.ClaudeRunner{WorkspaceRoot: workspaceRoot},
			request: validRequest,
			wantErr: true,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			args, err := tc.runner.Args(tc.request)
			if tc.wantErr {
				if !errors.Is(err, worker.ErrInvalidRequest) {
					t.Fatalf("error = %v, want %v", err, worker.ErrInvalidRequest)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			tc.verify(t, args)
		})
	}
}

func TestClaudeRunnerEnvironment(t *testing.T) {
	t.Setenv("WORKER_ALLOWED", "yes")
	t.Setenv("WORKER_DENIED", "secret")
	t.Setenv("AI_WORKSPACE_ROOT", "/old/root")
	runner := worker.ClaudeRunner{
		EnvAllowlist:  []string{"WORKER_ALLOWED", "AI_WORKSPACE_ROOT"},
		WorkspaceRoot: "/workspace/root",
	}
	env := runner.Environment()
	want := []string{"WORKER_ALLOWED=yes", "AI_WORKSPACE_ROOT=/workspace/root"}
	if !slices.Equal(env, want) {
		t.Fatalf("env = %v, want %v", env, want)
	}
	if slices.ContainsFunc(env, func(entry string) bool { return strings.HasPrefix(entry, "WORKER_DENIED=") }) {
		t.Fatalf("env leaks denied variable: %v", env)
	}
}

func flagValue(args []string, name string) (string, bool) {
	for index, arg := range args {
		if arg == name && index+1 < len(args) {
			return args[index+1], true
		}
		if value, ok := strings.CutPrefix(arg, name+"="); ok {
			return value, true
		}
	}
	return "", false
}

func flagValues(args []string, name string) []string {
	values := make([]string, 0, 1)
	for index, arg := range args {
		if arg == name && index+1 < len(args) {
			values = append(values, args[index+1])
			continue
		}
		if value, ok := strings.CutPrefix(arg, name+"="); ok {
			values = append(values, value)
		}
	}
	return values
}
