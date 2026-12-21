package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

const fakeDraftClaudeScript = `#!/bin/sh
set -eu
mkdir -p "$AI_WORKSPACE_ROOT/.ai-workspace/reports/sprint-02/architect"
cat > "$AI_WORKSPACE_ROOT/.ai-workspace/reports/sprint-02/architect/0001-draft-plan.json" <<'JSON'
{"status":"awaiting_approval","plan_path":".ai-workspace/reports/sprint-02/architect/0001-draft-plan.md","session_id":"session-draft-1","iteration":1,"questions":[{"id":"q1","text":"Как реализовать цикл планирования?","options":["ports","adapters"]}]}
JSON
printf '%s\n' '{"session_id":"session-draft-1","result":"PLAN_STEP_RESULT {\"sprint\":\"sprint-02\",\"statement\":\"0001\",\"status\":\"awaiting_approval\"}"}'
`

func writeCaptureClaude(t *testing.T, argvPath string) string {
	t.Helper()
	directory := t.TempDir()
	executable := filepath.Join(directory, "claude")
	script := "#!/bin/sh\n" +
		"set -eu\n" +
		"printf '%s\\n' \"$@\" > '" + argvPath + "'\n" +
		"mkdir -p \"$AI_WORKSPACE_ROOT/.ai-workspace/reports/sprint-02/architect\"\n" +
		"cat > \"$AI_WORKSPACE_ROOT/.ai-workspace/reports/sprint-02/architect/0001-draft-plan.json\" <<'JSON'\n" +
		`{"status":"awaiting_approval","plan_path":".ai-workspace/reports/sprint-02/architect/0001-draft-plan.md","session_id":"session-prompt-1","iteration":1,"questions":[{"id":"q1","text":"Как реализовать цикл планирования?","options":["ports","adapters"]}]}` + "\n" +
		"JSON\n" +
		"printf '%s\\n' '{\"session_id\":\"session-prompt-1\",\"result\":\"PLAN_STEP_RESULT {\\\"sprint\\\":\\\"sprint-02\\\",\\\"statement\\\":\\\"0001\\\",\\\"status\\\":\\\"awaiting_approval\\\"}\"}'\n"
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	return directory
}

func planCycleArgs(root string, configPath string) []string {
	return []string{
		"--sprint=" + string(cycleSprint),
		"--statement=" + string(cycleStatement),
		"--workspace=" + root,
		"--config=" + configPath,
	}
}

func TestFunctionalPlanPromptPublishesFeedbackAndPassesPath(t *testing.T) {
	root, _ := writeCycleWorkspace(t)
	argvPath := filepath.Join(t.TempDir(), "argv.txt")
	fakeDirectory := writeCaptureClaude(t, argvPath)
	t.Setenv("PATH", fakeDirectory+string(os.PathListSeparator)+os.Getenv("PATH"))
	baseArgs := planCycleArgs(root, filepath.Join(t.TempDir(), "ai-runner.yaml"))

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := planCommand(t.Context(), baseArgs, &stdout, &stderr); code != exitAwaitingApproval {
		t.Fatalf("draft exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitAwaitingApproval, stdout.String(), stderr.String())
	}

	prompt := "добавь поддержку ports"
	args := append(append([]string(nil), baseArgs...), "--prompt="+prompt)
	stdout.Reset()
	stderr.Reset()
	if code := planCommand(t.Context(), args, &stdout, &stderr); code != exitAwaitingApproval {
		t.Fatalf("prompt exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitAwaitingApproval, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr:\n%s", stderr.String())
	}

	events := cycleEvents(t, root)
	wantKinds := []string{
		model.PlanEventStatementSubmitted,
		model.PlanEventPlanReady,
		model.PlanEventPlanFeedback,
		model.PlanEventPlanReady,
	}
	if kinds := cycleEventKinds(events); !slices.Equal(kinds, wantKinds) {
		t.Fatalf("event kinds = %v, want %v", kinds, wantKinds)
	}
	feedbackRelPath := filepath.ToSlash(filepath.Join(".ai-workspace", "plan", "sprint-02", "0001", "feedback-0001.json"))
	requirePlanEventString(t, events[2], "prompt", prompt)
	requirePlanEventString(t, events[2], "feedback_path", feedbackRelPath)
	if events[2].Payload["answers"] != nil {
		t.Fatalf("plan.feedback answers = %#v, want null", events[2].Payload["answers"])
	}
	if approved, ok := events[2].Payload["approved"].(bool); !ok || approved {
		t.Fatalf("plan.feedback approved = %v, want false", events[2].Payload["approved"])
	}

	feedbackPath := filepath.Join(root, filepath.FromSlash(feedbackRelPath))
	data, err := os.ReadFile(feedbackPath)
	if err != nil {
		t.Fatalf("read persisted feedback: %v", err)
	}
	for _, want := range []string{`"answers": null`, prompt} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("persisted feedback does not contain %q:\n%s", want, data)
		}
	}
	argv, err := os.ReadFile(argvPath)
	if err != nil {
		t.Fatalf("read fake claude argv: %v", err)
	}
	if !strings.Contains(string(argv), "--feedback="+feedbackPath) {
		t.Fatalf("agent argv does not contain --feedback=%s:\n%s", feedbackPath, argv)
	}
}

func TestFunctionalPlanFeedbackFilePromptOnly(t *testing.T) {
	root, _ := writeCycleWorkspace(t)
	fakeDirectory := t.TempDir()
	executable := filepath.Join(fakeDirectory, "claude")
	if err := os.WriteFile(executable, []byte(fakeDraftClaudeScript), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	t.Setenv("PATH", fakeDirectory+string(os.PathListSeparator)+os.Getenv("PATH"))
	baseArgs := planCycleArgs(root, filepath.Join(t.TempDir(), "ai-runner.yaml"))

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := planCommand(t.Context(), baseArgs, &stdout, &stderr); code != exitAwaitingApproval {
		t.Fatalf("draft exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitAwaitingApproval, stdout.String(), stderr.String())
	}

	promptPath := filepath.Join(t.TempDir(), "feedback-prompt.json")
	promptFeedback := `{"feedback_id":"fb-prompt-file","sprint":"sprint-02","statement":"0001","answers":null,"prompt":"добавь ports","approved":false}`
	if err := os.WriteFile(promptPath, []byte(promptFeedback), 0o644); err != nil {
		t.Fatalf("write prompt feedback: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := planCommand(t.Context(), append(append([]string(nil), baseArgs...), "--feedback="+promptPath), &stdout, &stderr); code != exitAwaitingApproval {
		t.Fatalf("prompt-only feedback exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitAwaitingApproval, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr:\n%s", stderr.String())
	}

	events := cycleEvents(t, root)
	wantKinds := []string{
		model.PlanEventStatementSubmitted,
		model.PlanEventPlanReady,
		model.PlanEventPlanFeedback,
		model.PlanEventPlanReady,
	}
	if kinds := cycleEventKinds(events); !slices.Equal(kinds, wantKinds) {
		t.Fatalf("event kinds = %v, want %v", kinds, wantKinds)
	}
	requirePlanEventString(t, events[2], "feedback_id", "fb-prompt-file")
	requirePlanEventString(t, events[2], "prompt", "добавь ports")
	if events[2].Payload["answers"] != nil {
		t.Fatalf("plan.feedback answers = %#v, want null", events[2].Payload["answers"])
	}

	unknownPath := filepath.Join(t.TempDir(), "feedback-unknown.json")
	unknownFeedback := `{"feedback_id":"fb-unknown-file","answers":{"q9":"ports"},"prompt":"добавь ports"}`
	if err := os.WriteFile(unknownPath, []byte(unknownFeedback), 0o644); err != nil {
		t.Fatalf("write unknown feedback: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := planCommand(t.Context(), append(append([]string(nil), baseArgs...), "--feedback="+unknownPath), &stdout, &stderr); code != exitUsage {
		t.Fatalf("unknown feedback exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitUsage, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "invalid feedback") {
		t.Fatalf("stderr does not report a validation error:\n%s", stderr.String())
	}
	if after := cycleEvents(t, root); len(after) != len(events) {
		t.Fatalf("plan events after unknown feedback = %d, want %d", len(after), len(events))
	}
}

func TestFunctionalPlanDraftPrintsAwaitingFeedback(t *testing.T) {
	root, _ := writeCycleWorkspace(t)
	fakeDirectory := t.TempDir()
	executable := filepath.Join(fakeDirectory, "claude")
	if err := os.WriteFile(executable, []byte(fakeDraftClaudeScript), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	t.Setenv("PATH", fakeDirectory+string(os.PathListSeparator)+os.Getenv("PATH"))

	configPath := filepath.Join(t.TempDir(), "ai-runner.yaml")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := planCommand(t.Context(), []string{
		"--sprint=" + string(cycleSprint),
		"--statement=" + string(cycleStatement),
		"--workspace=" + root,
		"--config=" + configPath,
	}, &stdout, &stderr)
	if code != exitAwaitingApproval {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitAwaitingApproval, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr:\n%s", stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{
		"state=AwaitingFeedback",
		"plan_path: .ai-workspace/reports/sprint-02/architect/0001-draft-plan.md",
		"session_id: session-draft-1",
		"questions: 1",
		"  - q1: Как реализовать цикл планирования?",
		"    options: ports, adapters",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("draft output does not contain %q:\n%s", want, output)
		}
	}

	events := cycleEvents(t, root)
	wantKinds := []string{
		model.PlanEventStatementSubmitted,
		model.PlanEventPlanReady,
	}
	if kinds := cycleEventKinds(events); !slices.Equal(kinds, wantKinds) {
		t.Fatalf("event kinds = %v, want %v", kinds, wantKinds)
	}
	requirePlanEventString(t, events[1], "plan_path", ".ai-workspace/reports/sprint-02/architect/0001-draft-plan.md")
	requirePlanEventString(t, events[1], "session_id", "session-draft-1")
}

type failPlanEventLog struct {
	inner  plan.EventLog
	kind   string
	failed bool
}

func (log *failPlanEventLog) Emit(ctx context.Context, event model.Event) error {
	if !log.failed && event.Event == log.kind {
		log.failed = true
		return errors.New("injected plan event failure")
	}
	return log.inner.Emit(ctx, event)
}

func (log *failPlanEventLog) Replay(ctx context.Context) ([]model.Event, error) {
	return log.inner.Replay(ctx)
}

func writeSlicedClaude(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	executable := filepath.Join(directory, "claude")
	script := "#!/bin/sh\n" +
		"set -eu\n" +
		"mkdir -p \"$AI_WORKSPACE_ROOT/.ai-workspace/reports/sprint-02/architect\"\n" +
		"cat > \"$AI_WORKSPACE_ROOT/.ai-workspace/reports/sprint-02/architect/0001-sliced-plan.json\" <<'JSON'\n" +
		`{"status":"sliced","plan_path":".ai-workspace/reports/sprint-02/architect/0001-draft-plan.md","session_id":"session-cycle-1","iteration":3,"task_ids":["0001","0002"]}` + "\n" +
		"JSON\n" +
		"printf '%s\\n' '{\"session_id\":\"session-cycle-1\",\"result\":\"PLAN_STEP_RESULT {\\\"sprint\\\":\\\"sprint-02\\\",\\\"statement\\\":\\\"0001\\\",\\\"status\\\":\\\"sliced\\\",\\\"task_ids\\\":[\\\"0001\\\",\\\"0002\\\"]}\"}'\n"
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake sliced claude: %v", err)
	}
	return directory
}

func requireNoCycleTasks(t *testing.T, root string) {
	t.Helper()
	source, err := store.NewFileTaskSource(root)
	if err != nil {
		t.Fatalf("create task source: %v", err)
	}
	tasks, err := source.Tasks(t.Context(), cycleSprint)
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("task files created before approval: %+v", tasks)
	}
}

func TestFunctionalPlanResumesSlicingWithoutFlags(t *testing.T) {
	root, _ := writeCycleWorkspace(t)
	cycle := newCycleAgent(root, cycleTasks())
	source, err := store.NewFilePlanSource(root)
	if err != nil {
		t.Fatalf("create plan source: %v", err)
	}
	sink, err := store.NewJSONLFileSink(root, "cycle-functional")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	failing := &failPlanEventLog{inner: planEventLog{sink: sink}, kind: model.PlanEventPlanApproved}
	planner, err := plan.NewService(source, failing, cycle, plan.ServiceConfig{})
	if err != nil {
		t.Fatalf("create plan service: %v", err)
	}

	if _, err := planner.Process(t.Context(), cycleSprint); err != nil {
		t.Fatalf("process statement: %v", err)
	}
	requireNoCycleTasks(t, root)

	approved := plan.Feedback{
		ID:        "fb-resume-1",
		Sprint:    cycleSprint,
		Statement: cycleStatement,
		Approved:  true,
		Prompt:    "утверждаю",
	}
	if _, err := source.WriteFeedback(t.Context(), approved); err != nil {
		t.Fatalf("write approved feedback: %v", err)
	}
	if _, err := planner.Process(t.Context(), cycleSprint); err == nil {
		t.Fatalf("process approved feedback returned nil error, want injected plan.approved failure")
	}
	requireNoCycleTasks(t, root)

	events := cycleEvents(t, root)
	wantKinds := []string{
		model.PlanEventStatementSubmitted,
		model.PlanEventPlanReady,
		model.PlanEventPlanFeedback,
	}
	if kinds := cycleEventKinds(events); !slices.Equal(kinds, wantKinds) {
		t.Fatalf("event kinds before resume = %v, want %v", kinds, wantKinds)
	}
	recovered, err := plan.Recover(events, plan.Ref{Sprint: cycleSprint, Statement: cycleStatement}, plan.DefaultMaxIterations)
	if err != nil {
		t.Fatalf("recover slicing state: %v", err)
	}
	if recovered.State != plan.StateSlicing || recovered.ApprovalRecorded {
		t.Fatalf("recovered state = %s approvalRecorded = %t, want Slicing without approval", recovered.State, recovered.ApprovalRecorded)
	}
	if recovered.PendingFeedback == nil || !recovered.PendingFeedback.Approved {
		t.Fatalf("recovered pending feedback = %#v, want approved feedback", recovered.PendingFeedback)
	}

	fakeDirectory := writeSlicedClaude(t)
	t.Setenv("PATH", fakeDirectory+string(os.PathListSeparator)+os.Getenv("PATH"))
	configPath := filepath.Join(t.TempDir(), "ai-runner.yaml")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if code := planCommand(t.Context(), planCycleArgs(root, configPath), &stdout, &stderr); code != exitOK {
		t.Fatalf("resume slicing exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, stdout.String(), stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{"state=ReadyToRun", "task_ids: 0001,0002"} {
		if !strings.Contains(output, want) {
			t.Fatalf("resume output does not contain %q:\n%s", want, output)
		}
	}

	after := cycleEvents(t, root)
	wantAfter := []string{
		model.PlanEventStatementSubmitted,
		model.PlanEventPlanReady,
		model.PlanEventPlanFeedback,
		model.PlanEventPlanApproved,
		model.PlanEventTasksSliced,
	}
	if kinds := cycleEventKinds(after); !slices.Equal(kinds, wantAfter) {
		t.Fatalf("event kinds after resume = %v, want %v", kinds, wantAfter)
	}
	approvedCount, slicedCount := 0, 0
	for _, event := range after {
		switch event.Event {
		case model.PlanEventPlanApproved:
			approvedCount++
		case model.PlanEventTasksSliced:
			slicedCount++
		}
	}
	if approvedCount != 1 || slicedCount != 1 {
		t.Fatalf("plan.approved = %d, tasks.sliced = %d, want 1 and 1", approvedCount, slicedCount)
	}
}

func planCommandEvent(kind string, payload map[string]any) model.Event {
	return model.Event{Event: kind, SprintID: cycleSprint, Payload: payload}
}

func planStatementPayload() map[string]any {
	return map[string]any{
		"statement":      string(cycleStatement),
		"statement_path": cycleStatementRel,
	}
}

func planProgressPayload(iteration int) map[string]any {
	return map[string]any{
		"statement":  string(cycleStatement),
		"plan_path":  cyclePlanRel,
		"session_id": "session-functional-1",
		"iteration":  iteration,
	}
}

func planReadyPayload() map[string]any {
	payload := planProgressPayload(1)
	payload["questions"] = []model.Question{{
		ID:      "q1",
		Text:    "Как реализовать цикл планирования?",
		Options: []string{"ports", "adapters"},
	}}
	return payload
}

func planFeedbackPayload(id string, prompt string, approved bool) map[string]any {
	payload := planProgressPayload(2)
	payload["feedback_id"] = id
	payload["prompt"] = prompt
	payload["approved"] = approved
	return payload
}

func planSlicedPayload() map[string]any {
	payload := planProgressPayload(3)
	payload["task_ids"] = []string{"0001", "0002"}
	return payload
}

func planStateEvents(state plan.State) []model.Event {
	submitted := planCommandEvent(model.PlanEventStatementSubmitted, planStatementPayload())
	ready := planCommandEvent(model.PlanEventPlanReady, planReadyPayload())
	feedback := planCommandEvent(model.PlanEventPlanFeedback, planFeedbackPayload("fb-functional-1", "утверждаю", true))
	approved := planCommandEvent(model.PlanEventPlanApproved, planProgressPayload(3))
	sliced := planCommandEvent(model.PlanEventTasksSliced, planSlicedPayload())
	switch state {
	case plan.StateNew:
		return nil
	case plan.StateDrafting:
		return []model.Event{submitted}
	case plan.StateAwaitingFeedback:
		return []model.Event{submitted, ready}
	case plan.StateSlicing:
		return []model.Event{submitted, ready, feedback}
	case plan.StateReadyToRun:
		return []model.Event{submitted, ready, feedback, approved, sliced}
	default:
		return nil
	}
}

func planBlockedEvents() []model.Event {
	return []model.Event{
		planCommandEvent(model.PlanEventStatementSubmitted, planStatementPayload()),
		planCommandEvent(model.PlanEventPlanReady, planReadyPayload()),
		planCommandEvent(model.PlanEventPlanFeedback, planFeedbackPayload("fb-blocked-1", "доработай", false)),
		planCommandEvent(model.PlanEventPlanReady, planReadyPayload()),
		planCommandEvent(model.PlanEventPlanFeedback, planFeedbackPayload("fb-blocked-2", "доработай ещё", false)),
	}
}

func emitFunctionalPlanEvents(t *testing.T, root string, events ...model.Event) {
	t.Helper()
	sink, err := store.NewJSONLFileSink(root, "functional")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	for _, event := range events {
		if err := sink.Emit(t.Context(), event); err != nil {
			t.Fatalf("emit %s: %v", event.Event, err)
		}
	}
}

func replayFunctionalPlanEvents(t *testing.T, root string) []model.Event {
	t.Helper()
	sink, err := store.NewJSONLFileSink(root, "functional")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	replayed, err := sink.Replay(t.Context())
	if err != nil {
		t.Fatalf("replay plan events: %v", err)
	}
	return replayed.Events
}

func writePlanTestConfig(t *testing.T, maxIterations int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ai-runner.yaml")
	content := fmt.Sprintf("plan:\n  max_iterations: %d\n", maxIterations)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func runFunctionalPlanCommand(t *testing.T, args []string) (int, string, string) {
	t.Helper()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := planCommand(t.Context(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestPlanCommandForOptionsStateFlagMatrix(t *testing.T) {
	root, _ := writeCycleWorkspace(t)
	source, err := store.NewFilePlanSource(root)
	if err != nil {
		t.Fatalf("create plan source: %v", err)
	}
	feedbackPath := filepath.Join(t.TempDir(), "matrix-feedback.json")
	if err := os.WriteFile(feedbackPath, []byte(`{"feedback_id":"fb-matrix","prompt":"matrix prompt"}`), 0o644); err != nil {
		t.Fatalf("write feedback file: %v", err)
	}
	ref := plan.Ref{Sprint: cycleSprint, Statement: cycleStatement}
	flags := []struct {
		name    string
		options planOptions
	}{
		{name: "no-flags", options: planOptions{Sprint: cycleSprint, Statement: cycleStatement}},
		{name: "approve", options: planOptions{Sprint: cycleSprint, Statement: cycleStatement, Approve: true}},
		{name: "prompt", options: planOptions{Sprint: cycleSprint, Statement: cycleStatement, Prompt: "matrix prompt", PromptSet: true}},
		{name: "feedback", options: planOptions{Sprint: cycleSprint, Statement: cycleStatement, FeedbackPath: feedbackPath}},
	}
	states := []plan.State{
		plan.StateNew,
		plan.StateDrafting,
		plan.StateBlocked,
		plan.StateSlicing,
		plan.StateAwaitingFeedback,
		plan.StateReadyToRun,
	}
	for _, state := range states {
		for _, flag := range flags {
			t.Run(string(state)+"/"+flag.name, func(t *testing.T) {
				command, err := planCommandForOptions(t.Context(), source, root, flag.options, plan.PlanState{Ref: ref, State: state})
				if state == plan.StateReadyToRun {
					if err == nil {
						t.Fatalf("planCommandForOptions(%s) returned no error", state)
					}
					return
				}
				if err != nil {
					t.Fatalf("planCommandForOptions(%s): %v", state, err)
				}
				wantKind := plan.CommandStatement
				wantFeedback := state == plan.StateAwaitingFeedback && flag.name != "no-flags"
				if wantFeedback {
					wantKind = plan.CommandFeedback
				}
				if command.Kind != wantKind {
					t.Fatalf("command kind = %s, want %s", command.Kind, wantKind)
				}
				if command.Sprint != cycleSprint || command.Statement != cycleStatement {
					t.Fatalf("command ref = %s/%s, want %s/%s", command.Sprint, command.Statement, cycleSprint, cycleStatement)
				}
				if wantFeedback && command.Feedback == nil {
					t.Fatalf("feedback command carries no feedback")
				}
				if !wantFeedback && command.Feedback != nil {
					t.Fatalf("statement command carries feedback %+v", command.Feedback)
				}
			})
		}
	}
}

func TestFunctionalPlanReadyToRunStateAwareFlags(t *testing.T) {
	root, _ := writeCycleWorkspace(t)
	emitFunctionalPlanEvents(t, root, planStateEvents(plan.StateReadyToRun)...)
	base := planCycleArgs(root, filepath.Join(t.TempDir(), "ai-runner.yaml"))
	feedbackPath := filepath.Join(t.TempDir(), "feedback.json")
	before := len(replayFunctionalPlanEvents(t, root))

	rejects := []struct {
		name string
		flag string
	}{
		{name: "prompt", flag: "--prompt=утверждаю"},
		{name: "feedback", flag: "--feedback=" + feedbackPath},
	}
	for _, tc := range rejects {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			code, _, stderr := runFunctionalPlanCommand(t, append(append([]string(nil), base...), tc.flag))
			if code != exitUsage {
				t.Fatalf("exit code = %d, want %d\nstderr:\n%s", code, exitUsage, stderr)
			}
			if !strings.Contains(stderr, "is in state ReadyToRun") {
				t.Fatalf("stderr does not report the state mismatch:\n%s", stderr)
			}
			if got := len(replayFunctionalPlanEvents(t, root)); got != before {
				t.Fatalf("plan events after rejected %s = %d, want %d", tc.name, got, before)
			}
		})
	}

	accepts := []struct {
		name string
		args []string
	}{
		{name: "without flags", args: append([]string(nil), base...)},
		{name: "with approve", args: append(append([]string(nil), base...), "--approve")},
	}
	for _, tc := range accepts {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			code, stdout, stderr := runFunctionalPlanCommand(t, tc.args)
			if code != exitOK {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, stdout, stderr)
			}
			if stderr != "" {
				t.Fatalf("unexpected stderr:\n%s", stderr)
			}
			for _, want := range []string{"state=ReadyToRun", "plan_path: " + cyclePlanRel, "task_ids: 0001,0002"} {
				if !strings.Contains(stdout, want) {
					t.Fatalf("stdout does not contain %q:\n%s", want, stdout)
				}
			}
			if got := len(replayFunctionalPlanEvents(t, root)); got != before {
				t.Fatalf("plan events after idempotent %s = %d, want %d", tc.name, got, before)
			}
		})
	}
}

func TestFunctionalPlanSlicingStateAwareFlags(t *testing.T) {
	resumes := []struct {
		name string
		args []string
	}{
		{name: "without flags"},
		{name: "with approve", args: []string{"--approve"}},
	}
	for _, tc := range resumes {
		t.Run("resumes "+tc.name, func(t *testing.T) {
			root, _ := writeCycleWorkspace(t)
			emitFunctionalPlanEvents(t, root, planStateEvents(plan.StateSlicing)...)
			fakeDirectory := writeSlicedClaude(t)
			t.Setenv("PATH", fakeDirectory+string(os.PathListSeparator)+os.Getenv("PATH"))
			args := append(planCycleArgs(root, filepath.Join(t.TempDir(), "ai-runner.yaml")), tc.args...)
			before := len(replayFunctionalPlanEvents(t, root))

			code, stdout, stderr := runFunctionalPlanCommand(t, args)
			if code != exitOK {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, stdout, stderr)
			}
			if stderr != "" {
				t.Fatalf("unexpected stderr:\n%s", stderr)
			}
			for _, want := range []string{"state=ReadyToRun", "task_ids: 0001,0002"} {
				if !strings.Contains(stdout, want) {
					t.Fatalf("stdout does not contain %q:\n%s", want, stdout)
				}
			}
			after := replayFunctionalPlanEvents(t, root)
			if len(after) != before+2 {
				t.Fatalf("plan events after resume = %d, want %d", len(after), before+2)
			}
			wantKinds := []string{model.PlanEventPlanApproved, model.PlanEventTasksSliced}
			if kinds := cycleEventKinds(after[before:]); !slices.Equal(kinds, wantKinds) {
				t.Fatalf("resumed event kinds = %v, want %v", kinds, wantKinds)
			}
		})
	}

	feedbackPath := filepath.Join(t.TempDir(), "feedback.json")
	rejects := []struct {
		name string
		args []string
	}{
		{name: "with feedback", args: []string{"--feedback=" + feedbackPath}},
		{name: "with prompt", args: []string{"--prompt=нарежь"}},
	}
	for _, tc := range rejects {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			root, _ := writeCycleWorkspace(t)
			emitFunctionalPlanEvents(t, root, planStateEvents(plan.StateSlicing)...)
			args := append(planCycleArgs(root, filepath.Join(t.TempDir(), "ai-runner.yaml")), tc.args...)
			before := len(replayFunctionalPlanEvents(t, root))

			code, _, stderr := runFunctionalPlanCommand(t, args)
			if code != exitUsage {
				t.Fatalf("exit code = %d, want %d\nstderr:\n%s", code, exitUsage, stderr)
			}
			if !strings.Contains(stderr, "is in state Slicing") {
				t.Fatalf("stderr does not report the state mismatch:\n%s", stderr)
			}
			if got := len(replayFunctionalPlanEvents(t, root)); got != before {
				t.Fatalf("plan events after rejected %s = %d, want %d", tc.name, got, before)
			}
		})
	}
}

func TestFunctionalPlanFlagValidationByState(t *testing.T) {
	feedbackPath := filepath.Join(t.TempDir(), "feedback.json")
	cases := []struct {
		name     string
		events   []model.Event
		config   int
		extra    []string
		wantCode int
		wantErr  string
	}{
		{
			name:     "New rejects approve",
			events:   nil,
			extra:    []string{"--approve"},
			wantCode: exitUsage,
			wantErr:  "is in state New",
		},
		{
			name:     "New rejects prompt",
			events:   nil,
			extra:    []string{"--prompt=черновик"},
			wantCode: exitUsage,
			wantErr:  "is in state New",
		},
		{
			name:     "Drafting rejects approve",
			events:   planStateEvents(plan.StateDrafting),
			extra:    []string{"--approve"},
			wantCode: exitUsage,
			wantErr:  "is in state Drafting",
		},
		{
			name:     "Drafting rejects feedback",
			events:   planStateEvents(plan.StateDrafting),
			extra:    []string{"--feedback=" + feedbackPath},
			wantCode: exitUsage,
			wantErr:  "is in state Drafting",
		},
		{
			name:     "Blocked rejects prompt",
			events:   planBlockedEvents(),
			config:   1,
			extra:    []string{"--prompt=черновик"},
			wantCode: exitUsage,
			wantErr:  "is in state Blocked",
		},
		{
			name:     "Blocked rejects feedback",
			events:   planBlockedEvents(),
			config:   1,
			extra:    []string{"--feedback=" + feedbackPath},
			wantCode: exitUsage,
			wantErr:  "is in state Blocked",
		},
		{
			name:     "Blocked without flags reports blocked",
			events:   planBlockedEvents(),
			config:   1,
			wantCode: exitIncomplete,
			wantErr:  "plan: blocked:",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := writeCycleWorkspace(t)
			emitFunctionalPlanEvents(t, root, tc.events...)
			configPath := filepath.Join(t.TempDir(), "ai-runner.yaml")
			if tc.config > 0 {
				configPath = writePlanTestConfig(t, tc.config)
			}
			before := len(replayFunctionalPlanEvents(t, root))
			args := append(planCycleArgs(root, configPath), tc.extra...)

			code, stdout, stderr := runFunctionalPlanCommand(t, args)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tc.wantCode, stdout, stderr)
			}
			if !strings.Contains(stderr, tc.wantErr) {
				t.Fatalf("stderr does not contain %q:\n%s", tc.wantErr, stderr)
			}
			if got := len(replayFunctionalPlanEvents(t, root)); got != before {
				t.Fatalf("plan events after %s = %d, want %d", tc.name, got, before)
			}
			if tc.wantCode == exitIncomplete {
				for _, want := range []string{"state=Blocked", "reason: feedback iterations limit exceeded"} {
					if !strings.Contains(stdout, want) {
						t.Fatalf("stdout does not contain %q:\n%s", want, stdout)
					}
				}
			}
		})
	}
}
