package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/worker"
)

func TestFileTaskStateResetVerdictArchivesStaleVerdict(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	sink, err := store.NewJSONLFileSink(root, "adapters-test")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	if err := sink.Emit(t.Context(), model.Event{
		Event:    engine.EventStepFinished,
		SprintID: "sprint-01",
		TaskID:   "0001",
		Role:     model.RoleTester,
		Status:   model.StatusReview,
		Payload: map[string]any{
			store.PayloadAttempts:      1,
			store.PayloadMergeAttempts: 2,
		},
	}); err != nil {
		t.Fatalf("seed event: %v", err)
	}
	path := filepath.Join(root, ".ai-workspace", "reports", "sprint-01", "tester", "0001.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create verdict directory: %v", err)
	}
	content := "---\ntask_id: \"0001\"\nsprint: \"sprint-01\"\nrole: \"tester\"\nverdict: \"PASS\"\n---\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write verdict: %v", err)
	}
	state := fileTaskState{root: root, events: sink}
	if err := state.ResetVerdict(t.Context(), "sprint-01", "0001", model.RoleTester); err != nil {
		t.Fatalf("reset verdict: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale verdict is still present at fixed path: %v", err)
	}
	archive := filepath.Join(root, ".ai-workspace", "reports", "sprint-01", "tester", "archive", "0001-attempt-1-merge-2.md")
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatalf("read archived verdict: %v", err)
	}
	if !strings.Contains(string(data), `verdict: "PASS"`) {
		t.Fatalf("archived verdict does not preserve the old content: %q", string(data))
	}
	if _, err := state.Verdict(t.Context(), "sprint-01", "0001", model.RoleTester); err == nil {
		t.Fatal("verdict is still visible after reset")
	}
}

func TestPlanAgentMaterializesFeedbackWithoutPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := t.TempDir()
	argvPath := filepath.Join(t.TempDir(), "argv.txt")
	executable := filepath.Join(dir, "claude")
	script := "#!/bin/sh\n" +
		"set -eu\n" +
		"printf '%s\\n' \"$@\" > '" + argvPath + "'\n" +
		"mkdir -p \"$AI_WORKSPACE_ROOT/.ai-workspace/reports/sprint-02/architect\"\n" +
		"cat > \"$AI_WORKSPACE_ROOT/.ai-workspace/reports/sprint-02/architect/0001-draft-plan.json\" <<'JSON'\n" +
		`{"status":"awaiting_approval","plan_path":".ai-workspace/reports/sprint-02/architect/0001-draft-plan.md","session_id":"session-materialize-1","iteration":1,"questions":[{"id":"q1","text":"Pick one","options":["a","b"]}]}` + "\n" +
		"JSON\n" +
		"printf '%s\\n' '{\"session_id\":\"session-materialize-1\",\"result\":\"PLAN_STEP_RESULT {\\\"sprint\\\":\\\"sprint-02\\\",\\\"statement\\\":\\\"0001\\\",\\\"status\\\":\\\"awaiting_approval\\\"}\"}'\n"
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	source, err := store.NewFilePlanSource(root)
	if err != nil {
		t.Fatalf("create plan source: %v", err)
	}
	agent := planAgent{
		runner: worker.ClaudeRunner{
			Executable:    executable,
			EnvAllowlist:  []string{"PATH"},
			WorkspaceRoot: root,
			PlanTimeout:   time.Minute,
			KillGrace:     time.Second,
		},
		source:        source,
		workspaceRoot: root,
		dir:           dir,
	}
	feedback := &plan.Feedback{
		ID:        "fb-materialized-1",
		Sprint:    "sprint-02",
		Statement: "0001",
		Answers:   map[string]string{"q1": "a"},
	}
	result, err := agent.Run(t.Context(), plan.AgentRequest{
		Sprint:    "sprint-02",
		Statement: "0001",
		Feedback:  feedback,
	})
	if err != nil {
		t.Fatalf("run plan agent: %v", err)
	}
	if result.Status != model.PlanStatusAwaitingApproval {
		t.Fatalf("status = %s, want %s", result.Status, model.PlanStatusAwaitingApproval)
	}
	feedbackPath := filepath.Join(root, ".ai-workspace", "plan", "sprint-02", "0001", "feedback-0001.json")
	data, err := os.ReadFile(feedbackPath)
	if err != nil {
		t.Fatalf("read materialized feedback: %v", err)
	}
	if !strings.Contains(string(data), `"feedback_id": "fb-materialized-1"`) {
		t.Fatalf("materialized feedback does not preserve id:\n%s", data)
	}
	argv, err := os.ReadFile(argvPath)
	if err != nil {
		t.Fatalf("read fake claude argv: %v", err)
	}
	if !strings.Contains(string(argv), "--feedback="+feedbackPath) {
		t.Fatalf("agent argv does not contain --feedback=%s:\n%s", feedbackPath, argv)
	}
}

func TestClaudeAgentPassesDiagnosticsOnError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	executable := filepath.Join(dir, "fake-claude")
	script := "#!/bin/sh\nprintf 'boom on stderr\\n' >&2\nexit 7\n"
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake executable: %v", err)
	}
	runner := worker.ClaudeRunner{
		Executable:    executable,
		Models:        map[model.Role]string{model.RoleCoder: "sonnet"},
		Timeouts:      map[model.Role]time.Duration{model.RoleCoder: 5 * time.Second},
		EnvAllowlist:  []string{"PATH"},
		WorkspaceRoot: t.TempDir(),
		KillGrace:     time.Second,
	}
	agent := claudeAgent{runner: runner}
	result, err := agent.Run(t.Context(), engine.AgentRequest{
		Sprint: "sprint-01",
		Task:   "0001",
		Role:   model.RoleCoder,
		Dir:    dir,
	})
	if err == nil {
		t.Fatal("expected error from failing agent")
	}
	if result.ExitCode != 7 {
		t.Fatalf("exit code %d, want 7", result.ExitCode)
	}
	if stderr := strings.TrimSpace(result.Stderr); stderr != "boom on stderr" {
		t.Fatalf("stderr %q, want %q", stderr, "boom on stderr")
	}
}
