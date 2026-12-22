package worker_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/worker"
)

func TestClaudeRunnerPlanRun(t *testing.T) {
	t.Parallel()
	envelope := `{"type":"result","subtype":"success","is_error":false,"session_id":"session-plan-1","result":"PLAN_STEP_RESULT {\"sprint\":\"sprint-02\",\"statement\":\"0001\",\"status\":\"awaiting_approval\",\"plan_path\":\".ai-workspace/reports/sprint-02/architect/0001-plan.json\",\"questions\":[{\"id\":\"q1\",\"text\":\"Approve?\"}],\"summary\":\"draft\",\"ok\":true}"}`
	executable := writeExecutable(t, "#!/bin/sh\nprintf '%s\\n' '"+envelope+"'\n")
	runner := worker.ClaudeRunner{
		Executable:     executable,
		PlanModel:      "opus",
		PlanTimeout:    5 * time.Second,
		EnvAllowlist:   []string{"PATH"},
		WorkspaceRoot:  t.TempDir(),
		PermissionMode: "acceptEdits",
		KillGrace:      time.Second,
	}
	result, err := runner.Run(t.Context(), worker.Request{
		Sprint:    "sprint-02",
		Statement: "0001",
		Mode:      worker.ModePlan,
		Dir:       t.TempDir(),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v, stderr=%s", err, result.Stderr)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0", result.ExitCode)
	}
	if result.SessionID != "session-plan-1" {
		t.Fatalf("session id = %q, want %q", result.SessionID, "session-plan-1")
	}
	if result.Plan.Sprint != "sprint-02" || result.Plan.Statement != "0001" {
		t.Fatalf("plan identity = %s/%s, want sprint-02/0001", result.Plan.Sprint, result.Plan.Statement)
	}
	if result.Plan.Status != model.PlanStatusAwaitingApproval {
		t.Fatalf("plan status = %q, want %q", result.Plan.Status, model.PlanStatusAwaitingApproval)
	}
	if len(result.Plan.Questions) != 1 || result.Plan.Questions[0].ID != "q1" {
		t.Fatalf("plan questions = %+v, want one question q1", result.Plan.Questions)
	}
	if result.Plan.Summary != "draft" || result.Plan.PlanPath == "" {
		t.Fatalf("plan details = %+v, want summary and plan path", result.Plan)
	}
}

func TestClaudeRunnerPlanResume(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	counter := filepath.Join(dir, "counter")
	argvPattern := filepath.Join(dir, "argv")
	envelope := `{"type":"result","session_id":"session-resume-7","result":"PLAN_STEP_RESULT {\"sprint\":\"sprint-02\",\"statement\":\"0001\",\"status\":\"sliced\",\"task_ids\":[\"0004\",\"0006\"],\"ok\":true}"}`
	script := "#!/bin/sh\n" +
		"count=0\n" +
		"if [ -f '" + counter + "' ]; then count=$(cat '" + counter + "'); fi\n" +
		"count=$((count + 1))\n" +
		"printf '%s' \"$count\" > '" + counter + "'\n" +
		"printf '%s\\n' \"$@\" > \"" + argvPattern + "-$count.txt\"\n" +
		"printf '%s\\n' '" + envelope + "'\n"
	executable := writeExecutable(t, script)
	runner := worker.ClaudeRunner{
		Executable:     executable,
		PlanModel:      "opus",
		PlanTimeout:    5 * time.Second,
		EnvAllowlist:   []string{"PATH"},
		WorkspaceRoot:  t.TempDir(),
		PermissionMode: "acceptEdits",
		KillGrace:      time.Second,
	}
	request := worker.Request{
		Sprint:    "sprint-02",
		Statement: "0001",
		Mode:      worker.ModePlan,
		Dir:       t.TempDir(),
	}
	first, err := runner.Run(t.Context(), request)
	if err != nil {
		t.Fatalf("first run error: %v, stderr=%s", err, first.Stderr)
	}
	if first.SessionID != "session-resume-7" {
		t.Fatalf("first session id = %q, want %q", first.SessionID, "session-resume-7")
	}
	firstArgv := readArgv(t, argvPattern+"-1.txt")
	if slices.Contains(firstArgv, "--resume") {
		t.Fatalf("first argv unexpectedly resumes: %v", firstArgv)
	}
	request.SessionID = first.SessionID
	second, err := runner.Run(t.Context(), request)
	if err != nil {
		t.Fatalf("second run error: %v, stderr=%s", err, second.Stderr)
	}
	secondArgv := readArgv(t, argvPattern+"-2.txt")
	resumeIndex := slices.Index(secondArgv, "--resume")
	if resumeIndex < 0 || resumeIndex+1 >= len(secondArgv) || secondArgv[resumeIndex+1] != first.SessionID {
		t.Fatalf("second argv = %v, want --resume %s as separate elements", secondArgv, first.SessionID)
	}
	if second.SessionID != first.SessionID {
		t.Fatalf("second session id = %q, want %q", second.SessionID, first.SessionID)
	}
	if second.Plan.Status != model.PlanStatusSliced {
		t.Fatalf("second plan status = %q, want %q", second.Plan.Status, model.PlanStatusSliced)
	}
	if !slices.Equal(second.Plan.TaskIDs, []model.TaskID{"0004", "0006"}) {
		t.Fatalf("second plan task ids = %v, want [0004 0006]", second.Plan.TaskIDs)
	}
}

func readArgv(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fake claude argv: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}
