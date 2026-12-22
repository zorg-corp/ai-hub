package main

import (
	"bytes"
	"context"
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

const (
	cycleSprint       = model.SprintID("sprint-02")
	cycleStatement    = model.TaskID("0001")
	cycleStatementRel = ".ai-workspace/reports/sprint-02/statements/0001-interactive-planning-loop.md"
	cyclePlanRel      = ".ai-workspace/reports/sprint-02/architect/0001-interactive-planning-loop-plan.md"
)

type cycleTask struct {
	ID    model.TaskID
	Role  model.Role
	Title string
}

type cycleAgent struct {
	workspace string
	sessionID string
	planPath  string
	questions []model.Question
	tasks     []cycleTask
	requests  []plan.AgentRequest
}

func newCycleAgent(root string, tasks []cycleTask) *cycleAgent {
	return &cycleAgent{
		workspace: root,
		sessionID: "session-cycle-1",
		planPath:  cyclePlanRel,
		questions: []model.Question{{
			ID:      "q1",
			Text:    "Как реализовать цикл планирования?",
			Options: []string{"ports", "adapters"},
		}},
		tasks: tasks,
	}
}

func (agent *cycleAgent) Run(ctx context.Context, request plan.AgentRequest) (plan.AgentResult, error) {
	if err := ctx.Err(); err != nil {
		return plan.AgentResult{}, err
	}
	agent.requests = append(agent.requests, request)
	if request.Approved {
		taskIDs, err := agent.writeTasks()
		if err != nil {
			return plan.AgentResult{}, err
		}
		return plan.AgentResult{
			Status:    model.PlanStatusSliced,
			PlanPath:  agent.planPath,
			SessionID: agent.sessionID,
			TaskIDs:   taskIDs,
		}, nil
	}
	return plan.AgentResult{
		Status:    model.PlanStatusAwaitingApproval,
		PlanPath:  agent.planPath,
		SessionID: agent.sessionID,
		Questions: append([]model.Question(nil), agent.questions...),
	}, nil
}

func (agent *cycleAgent) writeTasks() ([]model.TaskID, error) {
	taskIDs := make([]model.TaskID, 0, len(agent.tasks))
	for _, task := range agent.tasks {
		directory := filepath.Join(agent.workspace, ".ai-workspace", "tasks", string(cycleSprint), string(task.Role))
		if err := os.MkdirAll(directory, 0o755); err != nil {
			return nil, fmt.Errorf("create task directory: %w", err)
		}
		reportPath := filepath.ToSlash(filepath.Join(".ai-workspace", "reports", string(cycleSprint), string(task.Role), string(task.ID)+".md"))
		content := fmt.Sprintf("---\nid: %q\nsprint: %q\ntitle: %q\nrole: %q\nstatus: %q\ndepends_on: []\nstatement_path: %q\nreport_path: %q\ntarget_apps: []\ntest_cases: []\n---\n",
			string(task.ID), string(cycleSprint), task.Title, string(task.Role), string(model.StatusPending), cycleStatementRel, reportPath)
		path := filepath.Join(directory, string(task.ID)+"-task.md")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return nil, fmt.Errorf("write task file: %w", err)
		}
		taskIDs = append(taskIDs, task.ID)
	}
	return taskIDs, nil
}

func cycleTasks() []cycleTask {
	return []cycleTask{
		{ID: "0001", Role: model.RoleCoder, Title: "Реализовать цикл"},
		{ID: "0002", Role: model.RoleTester, Title: "Покрыть цикл тестами"},
	}
}

func writeCycleWorkspace(t *testing.T) (string, []byte) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(cycleStatementRel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create statement directory: %v", err)
	}
	content := []byte("---\nsprint: \"sprint-02\"\nstatement: \"0001\"\n---\n\n## Постановка\n\nИнтерактивный цикл планирования.\n")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write statement file: %v", err)
	}
	return root, content
}

func newCycleService(t *testing.T, root string, agent plan.Agent) (*plan.Service, *store.FilePlanSource) {
	t.Helper()
	source, err := store.NewFilePlanSource(root)
	if err != nil {
		t.Fatalf("create plan source: %v", err)
	}
	sink, err := store.NewJSONLFileSink(root, "cycle-functional")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	service, err := plan.NewService(source, planEventLog{sink: sink}, agent, plan.ServiceConfig{})
	if err != nil {
		t.Fatalf("create plan service: %v", err)
	}
	return service, source
}

func cycleEvents(t *testing.T, root string) []model.Event {
	t.Helper()
	sink, err := store.NewJSONLFileSink(root, "cycle-functional")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	replayed, err := sink.Replay(t.Context())
	if err != nil {
		t.Fatalf("replay events: %v", err)
	}
	return replayed.Events
}

func cycleEventKinds(events []model.Event) []string {
	kinds := make([]string, len(events))
	for index, event := range events {
		kinds[index] = event.Event
	}
	return kinds
}

func requirePlanEventString(t *testing.T, event model.Event, key string, want string) {
	t.Helper()
	value, ok := event.Payload[key].(string)
	if !ok {
		t.Fatalf("event %s payload %s = %v, want %q", event.Event, key, event.Payload[key], want)
	}
	if value != want {
		t.Fatalf("event %s payload %s = %q, want %q", event.Event, key, value, want)
	}
}

func approveCycle(t *testing.T, service *plan.Service, feedbackID string) plan.Outcome {
	t.Helper()
	feedback := plan.Feedback{
		ID:        feedbackID,
		Sprint:    cycleSprint,
		Statement: cycleStatement,
		Approved:  true,
		Prompt:    "утверждаю",
	}
	outcome, err := service.Advance(t.Context(), plan.Command{
		Kind:      plan.CommandFeedback,
		Sprint:    cycleSprint,
		Statement: cycleStatement,
		Feedback:  &feedback,
		CommandID: "feedback:" + string(cycleSprint) + "/" + string(cycleStatement) + "/" + feedback.ID,
	})
	if err != nil {
		t.Fatalf("approve plan: %v", err)
	}
	return outcome
}

func TestFunctionalPlanCycleEmitsFiveEvents(t *testing.T) {
	t.Parallel()
	root, _ := writeCycleWorkspace(t)
	agent := newCycleAgent(root, cycleTasks())
	service, _ := newCycleService(t, root, agent)

	outcomes, err := service.Process(t.Context(), cycleSprint)
	if err != nil {
		t.Fatalf("process statement: %v", err)
	}
	if len(outcomes) != 1 {
		t.Fatalf("outcomes = %d, want 1", len(outcomes))
	}
	if outcomes[0].State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", outcomes[0].State, plan.StateAwaitingFeedback)
	}
	if outcomes[0].SessionID != agent.sessionID || outcomes[0].PlanPath != agent.planPath {
		t.Fatalf("draft outcome = %+v, want session %q and plan %q", outcomes[0], agent.sessionID, agent.planPath)
	}

	outcome := approveCycle(t, service, "fb-approve-1")
	if outcome.State != plan.StateReadyToRun {
		t.Fatalf("state = %s, want %s", outcome.State, plan.StateReadyToRun)
	}
	if !slices.Equal(outcome.TaskIDs, []model.TaskID{"0001", "0002"}) {
		t.Fatalf("task ids = %v, want [0001 0002]", outcome.TaskIDs)
	}

	events := cycleEvents(t, root)
	want := []string{
		model.PlanEventStatementSubmitted,
		model.PlanEventPlanReady,
		model.PlanEventPlanFeedback,
		model.PlanEventPlanApproved,
		model.PlanEventTasksSliced,
	}
	if kinds := cycleEventKinds(events); !slices.Equal(kinds, want) {
		t.Fatalf("event kinds = %v, want %v", kinds, want)
	}
	for _, event := range events {
		if event.SprintID != cycleSprint {
			t.Fatalf("event %s sprint = %s, want %s", event.Event, event.SprintID, cycleSprint)
		}
	}
	requirePlanEventString(t, events[0], "statement_path", cycleStatementRel)
	for _, event := range events[1:] {
		requirePlanEventString(t, event, "session_id", agent.sessionID)
		requirePlanEventString(t, event, "plan_path", agent.planPath)
	}
}

func TestFunctionalPlanRestartRestoresAwaitingFeedback(t *testing.T) {
	t.Parallel()
	root, _ := writeCycleWorkspace(t)
	first := newCycleAgent(root, cycleTasks())
	firstService, _ := newCycleService(t, root, first)
	if _, err := firstService.Process(t.Context(), cycleSprint); err != nil {
		t.Fatalf("process statement: %v", err)
	}

	second := newCycleAgent(root, cycleTasks())
	secondService, secondSource := newCycleService(t, root, second)
	state, err := secondService.State(t.Context(), plan.Ref{Sprint: cycleSprint, Statement: cycleStatement})
	if err != nil {
		t.Fatalf("recover state: %v", err)
	}
	if state.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", state.State, plan.StateAwaitingFeedback)
	}
	if state.SessionID != first.sessionID {
		t.Fatalf("session id = %q, want %q", state.SessionID, first.sessionID)
	}
	if state.PlanPath != first.planPath {
		t.Fatalf("plan path = %q, want %q", state.PlanPath, first.planPath)
	}

	if _, err := secondService.Process(t.Context(), cycleSprint); err != nil {
		t.Fatalf("process pending statement after restart: %v", err)
	}
	if len(second.requests) != 0 {
		t.Fatalf("replayed statement ran the draft again: %+v", second.requests)
	}

	feedback := plan.Feedback{
		ID:        "fb-restart-1",
		Sprint:    cycleSprint,
		Statement: cycleStatement,
		Answers:   map[string]string{"q1": "ports"},
	}
	if _, err := secondSource.WriteFeedback(t.Context(), feedback); err != nil {
		t.Fatalf("write feedback: %v", err)
	}
	outcomes, err := secondService.Process(t.Context(), cycleSprint)
	if err != nil {
		t.Fatalf("process feedback: %v", err)
	}
	last := outcomes[len(outcomes)-1]
	if last.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", last.State, plan.StateAwaitingFeedback)
	}
	if len(second.requests) != 1 {
		t.Fatalf("agent calls = %d, want 1", len(second.requests))
	}
	if second.requests[0].SessionID != first.sessionID {
		t.Fatalf("resumed session id = %q, want %q", second.requests[0].SessionID, first.sessionID)
	}
	if second.requests[0].Feedback == nil || second.requests[0].Feedback.ID != "fb-restart-1" {
		t.Fatalf("draft request feedback = %+v, want fb-restart-1", second.requests[0].Feedback)
	}

	events := cycleEvents(t, root)
	want := []string{
		model.PlanEventStatementSubmitted,
		model.PlanEventPlanReady,
		model.PlanEventPlanFeedback,
		model.PlanEventPlanReady,
	}
	if kinds := cycleEventKinds(events); !slices.Equal(kinds, want) {
		t.Fatalf("event kinds = %v, want %v", kinds, want)
	}
	requirePlanEventString(t, events[2], "session_id", first.sessionID)
}

func countCycleKind(events []model.Event, kind string) int {
	count := 0
	for _, event := range events {
		if event.Event == kind {
			count++
		}
	}
	return count
}

func TestFunctionalPlanRestartResumesDraftingAfterPlanReadyFailure(t *testing.T) {
	t.Parallel()
	root, _ := writeCycleWorkspace(t)
	first := newCycleAgent(root, cycleTasks())
	source, err := store.NewFilePlanSource(root)
	if err != nil {
		t.Fatalf("create plan source: %v", err)
	}
	sink, err := store.NewJSONLFileSink(root, "cycle-functional")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	failing := &failPlanEventLog{inner: planEventLog{sink: sink}, kind: model.PlanEventPlanReady}
	planner, err := plan.NewService(source, failing, first, plan.ServiceConfig{})
	if err != nil {
		t.Fatalf("create plan service: %v", err)
	}

	if _, err := planner.Process(t.Context(), cycleSprint); err == nil {
		t.Fatal("process statement returned nil error, want injected plan.ready failure")
	}
	if len(first.requests) != 1 {
		t.Fatalf("agent calls before plan.ready failure = %d, want 1", len(first.requests))
	}
	events := cycleEvents(t, root)
	wantBefore := []string{model.PlanEventStatementSubmitted}
	if kinds := cycleEventKinds(events); !slices.Equal(kinds, wantBefore) {
		t.Fatalf("event kinds after injected failure = %v, want %v", kinds, wantBefore)
	}

	second := newCycleAgent(root, cycleTasks())
	restarted, _ := newCycleService(t, root, second)
	state, err := restarted.State(t.Context(), plan.Ref{Sprint: cycleSprint, Statement: cycleStatement})
	if err != nil {
		t.Fatalf("recover state after injected failure: %v", err)
	}
	if state.State != plan.StateDrafting {
		t.Fatalf("state = %s, want %s", state.State, plan.StateDrafting)
	}
	if state.PendingFeedback != nil || state.PendingFeedbackPath != "" {
		t.Fatalf("unexpected pending feedback after restart: %#v", state)
	}

	outcomes, err := restarted.Process(t.Context(), cycleSprint)
	if err != nil {
		t.Fatalf("process statement after restart: %v", err)
	}
	last := outcomes[len(outcomes)-1]
	if last.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", last.State, plan.StateAwaitingFeedback)
	}
	if len(second.requests) != 1 {
		t.Fatalf("agent calls after restart = %d, want 1", len(second.requests))
	}
	if second.requests[0].Feedback != nil {
		t.Fatalf("restart draft feedback = %#v, want none", second.requests[0].Feedback)
	}

	after := cycleEvents(t, root)
	wantAfter := []string{model.PlanEventStatementSubmitted, model.PlanEventPlanReady}
	if kinds := cycleEventKinds(after); !slices.Equal(kinds, wantAfter) {
		t.Fatalf("event kinds after restart = %v, want %v", kinds, wantAfter)
	}
	if count := countCycleKind(after, model.PlanEventStatementSubmitted); count != 1 {
		t.Fatalf("statement.submitted events = %d, want 1", count)
	}
	if count := countCycleKind(after, model.PlanEventPlanReady); count != 1 {
		t.Fatalf("plan.ready events = %d, want 1", count)
	}
}

func TestFunctionalPlanDefersTasksAndKeepsStatement(t *testing.T) {
	t.Parallel()
	root, original := writeCycleWorkspace(t)
	statementPath := filepath.Join(root, filepath.FromSlash(cycleStatementRel))
	agent := newCycleAgent(root, cycleTasks())
	service, _ := newCycleService(t, root, agent)

	if _, err := service.Process(t.Context(), cycleSprint); err != nil {
		t.Fatalf("process statement: %v", err)
	}

	tasks, err := store.NewFileTaskSource(root)
	if err != nil {
		t.Fatalf("create task source: %v", err)
	}
	listed, err := tasks.Tasks(t.Context(), cycleSprint)
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(listed) != 0 {
		t.Fatalf("tasks created before approval: %+v", listed)
	}
	afterDraft, err := os.ReadFile(statementPath)
	if err != nil {
		t.Fatalf("read statement after draft: %v", err)
	}
	if !bytes.Equal(afterDraft, original) {
		t.Fatalf("statement changed after draft:\ngot:\n%s\nwant:\n%s", afterDraft, original)
	}

	approveCycle(t, service, "fb-approve-2")

	afterApprove, err := os.ReadFile(statementPath)
	if err != nil {
		t.Fatalf("read statement after approval: %v", err)
	}
	if !bytes.Equal(afterApprove, original) {
		t.Fatalf("statement changed after approval:\ngot:\n%s\nwant:\n%s", afterApprove, original)
	}
}

func TestFunctionalPlanRejectsInvalidFeedbackAndAcceptsFix(t *testing.T) {
	t.Parallel()
	root, _ := writeCycleWorkspace(t)
	agent := newCycleAgent(root, cycleTasks())
	service, source := newCycleService(t, root, agent)
	if _, err := service.Process(t.Context(), cycleSprint); err != nil {
		t.Fatalf("process statement: %v", err)
	}
	before := cycleEvents(t, root)

	invalidPath := filepath.Join(t.TempDir(), "feedback-invalid.json")
	invalid := `{"feedback_id":"fb-invalid-1","sprint":"sprint-02","statement":"0001","answers":{"q1":"unsupported"}}`
	if err := os.WriteFile(invalidPath, []byte(invalid), 0o644); err != nil {
		t.Fatalf("write invalid feedback: %v", err)
	}
	configPath := filepath.Join(t.TempDir(), "ai-runner.yaml")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := planCommand(t.Context(), []string{
		"--sprint=" + string(cycleSprint),
		"--statement=" + string(cycleStatement),
		"--feedback=" + invalidPath,
		"--workspace=" + root,
		"--config=" + configPath,
	}, &stdout, &stderr)
	if code != exitUsage {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitUsage, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "invalid feedback") {
		t.Fatalf("stderr does not report a validation error:\n%s", stderr.String())
	}

	after := cycleEvents(t, root)
	if len(after) != len(before) {
		t.Fatalf("plan events after invalid feedback = %d, want %d", len(after), len(before))
	}
	state, err := service.State(t.Context(), plan.Ref{Sprint: cycleSprint, Statement: cycleStatement})
	if err != nil {
		t.Fatalf("recover state: %v", err)
	}
	if state.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", state.State, plan.StateAwaitingFeedback)
	}

	fixed := plan.Feedback{
		ID:        "fb-fixed-1",
		Sprint:    cycleSprint,
		Statement: cycleStatement,
		Answers:   map[string]string{"q1": "ports"},
	}
	if _, err := source.WriteFeedback(t.Context(), fixed); err != nil {
		t.Fatalf("write corrected feedback: %v", err)
	}
	outcomes, err := service.Process(t.Context(), cycleSprint)
	if err != nil {
		t.Fatalf("process corrected feedback: %v", err)
	}
	last := outcomes[len(outcomes)-1]
	if last.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", last.State, plan.StateAwaitingFeedback)
	}
	if len(agent.requests) != 2 {
		t.Fatalf("agent calls = %d, want 2", len(agent.requests))
	}
	if agent.requests[1].Feedback == nil || agent.requests[1].Feedback.ID != "fb-fixed-1" {
		t.Fatalf("second draft request feedback = %+v, want fb-fixed-1", agent.requests[1].Feedback)
	}

	events := cycleEvents(t, root)
	want := []string{
		model.PlanEventStatementSubmitted,
		model.PlanEventPlanReady,
		model.PlanEventPlanFeedback,
		model.PlanEventPlanReady,
	}
	if kinds := cycleEventKinds(events); !slices.Equal(kinds, want) {
		t.Fatalf("event kinds = %v, want %v", kinds, want)
	}
	requirePlanEventString(t, events[2], "feedback_id", "fb-fixed-1")
}

func TestFunctionalSlicedTasksVisibleToDryRun(t *testing.T) {
	t.Parallel()
	root, _ := writeCycleWorkspace(t)
	agent := newCycleAgent(root, cycleTasks())
	service, _ := newCycleService(t, root, agent)
	if _, err := service.Process(t.Context(), cycleSprint); err != nil {
		t.Fatalf("process statement: %v", err)
	}
	if outcome := approveCycle(t, service, "fb-approve-3"); outcome.State != plan.StateReadyToRun {
		t.Fatalf("state = %s, want %s", outcome.State, plan.StateReadyToRun)
	}

	source, err := store.NewFileTaskSource(root)
	if err != nil {
		t.Fatalf("create task source: %v", err)
	}
	tasks, err := source.Tasks(t.Context(), cycleSprint)
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	wantTasks := []model.Task{
		{ID: "0001", Sprint: cycleSprint, Title: "Реализовать цикл", Role: model.RoleCoder, Status: model.StatusPending, StatementPath: cycleStatementRel},
		{ID: "0002", Sprint: cycleSprint, Title: "Покрыть цикл тестами", Role: model.RoleTester, Status: model.StatusPending, StatementPath: cycleStatementRel},
	}
	if len(tasks) != len(wantTasks) {
		t.Fatalf("tasks = %+v, want %d", tasks, len(wantTasks))
	}
	for index, want := range wantTasks {
		if tasks[index].ID != want.ID ||
			tasks[index].Role != want.Role ||
			tasks[index].Status != want.Status ||
			tasks[index].Title != want.Title ||
			tasks[index].StatementPath != want.StatementPath {
			t.Fatalf("task %d = %+v, want %+v", index, tasks[index], want)
		}
	}

	configPath := filepath.Join(t.TempDir(), "ai-runner.yaml")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := runCommand(t.Context(), []string{
		"--sprint=" + string(cycleSprint),
		"--workspace=" + root,
		"--config=" + configPath,
		"--dry-run",
	}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, stdout.String(), stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{
		"task 0001 role=coder status=pending",
		"task 0002 role=tester status=pending",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("dry-run output does not contain %q:\n%s", want, output)
		}
	}
}
