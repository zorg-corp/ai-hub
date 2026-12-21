package plan_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
)

var (
	_ plan.TaskSource = (*staticPlanSource)(nil)
	_ plan.EventLog   = (*memoryEventLog)(nil)
	_ plan.EventLog   = (*failingEventLog)(nil)
	_ plan.Agent      = (*scriptedPlanAgent)(nil)
)

type staticPlanSource struct {
	commands []plan.Command
}

func (source *staticPlanSource) Pending(_ context.Context, _ model.SprintID) ([]plan.Command, error) {
	return append([]plan.Command(nil), source.commands...), nil
}

type memoryEventLog struct {
	mu     sync.Mutex
	events []model.Event
}

func (log *memoryEventLog) Emit(_ context.Context, event model.Event) error {
	log.mu.Lock()
	defer log.mu.Unlock()
	log.events = append(log.events, event)
	return nil
}

func (log *memoryEventLog) Replay(_ context.Context) ([]model.Event, error) {
	log.mu.Lock()
	defer log.mu.Unlock()
	return append([]model.Event(nil), log.events...), nil
}

func (log *memoryEventLog) snapshot() []model.Event {
	log.mu.Lock()
	defer log.mu.Unlock()
	return append([]model.Event(nil), log.events...)
}

type scriptedResult struct {
	result plan.AgentResult
	err    error
}

type scriptedPlanAgent struct {
	mu       sync.Mutex
	results  []scriptedResult
	requests []plan.AgentRequest
}

func (agent *scriptedPlanAgent) Run(_ context.Context, request plan.AgentRequest) (plan.AgentResult, error) {
	agent.mu.Lock()
	defer agent.mu.Unlock()
	agent.requests = append(agent.requests, request)
	index := len(agent.requests) - 1
	if index >= len(agent.results) {
		return plan.AgentResult{}, errors.New("unexpected agent call")
	}
	return agent.results[index].result, agent.results[index].err
}

func (agent *scriptedPlanAgent) snapshotRequests() []plan.AgentRequest {
	agent.mu.Lock()
	defer agent.mu.Unlock()
	return append([]plan.AgentRequest(nil), agent.requests...)
}

type failingEventLog struct {
	inner    *memoryEventLog
	failKind string
	failed   bool
}

func (log *failingEventLog) Emit(ctx context.Context, event model.Event) error {
	if !log.failed && event.Event == log.failKind {
		log.failed = true
		return errors.New("injected event failure")
	}
	return log.inner.Emit(ctx, event)
}

func (log *failingEventLog) Replay(ctx context.Context) ([]model.Event, error) {
	return log.inner.Replay(ctx)
}

func unitQuestions() []model.Question {
	return []model.Question{{ID: "q1", Text: "Pick one", Options: []string{"a", "b"}}}
}

func statementJournalEvent() model.Event {
	return model.Event{
		Event:    model.PlanEventStatementSubmitted,
		SprintID: "sprint-02",
		Payload:  map[string]any{"statement": "0001"},
	}
}

func planReadyJournalEvent(planPath string, questions []model.Question) model.Event {
	return model.Event{
		Event:    model.PlanEventPlanReady,
		SprintID: "sprint-02",
		Payload: map[string]any{
			"statement":  "0001",
			"plan_path":  planPath,
			"session_id": "session-1",
			"questions":  questions,
		},
	}
}

func planFeedbackJournalEvent(id, planPath, feedbackPath string, approved bool) model.Event {
	payload := map[string]any{
		"statement":   "0001",
		"plan_path":   planPath,
		"session_id":  "session-1",
		"feedback_id": id,
		"approved":    approved,
	}
	if feedbackPath != "" {
		payload["feedback_path"] = feedbackPath
	}
	if !approved {
		payload["answers"] = map[string]any{"q1": "a"}
	}
	return model.Event{Event: model.PlanEventPlanFeedback, SprintID: "sprint-02", Payload: payload}
}

func planApprovedJournalEvent(planPath string) model.Event {
	return model.Event{
		Event:    model.PlanEventPlanApproved,
		SprintID: "sprint-02",
		Payload:  map[string]any{"statement": "0001", "plan_path": planPath, "session_id": "session-1"},
	}
}

func seedJournal(t *testing.T, log plan.EventLog, events ...model.Event) {
	t.Helper()
	for _, event := range events {
		if err := log.Emit(context.Background(), event); err != nil {
			t.Fatalf("seed journal event %s: %v", event.Event, err)
		}
	}
}

func countJournalKind(events []model.Event, kind string) int {
	count := 0
	for _, event := range events {
		if event.Event == kind {
			count++
		}
	}
	return count
}

func newTestService(t *testing.T, events plan.EventLog, agent plan.Agent) *plan.Service {
	t.Helper()
	service, err := plan.NewService(&staticPlanSource{}, events, agent, plan.ServiceConfig{})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return service
}

func statementCommand() plan.Command {
	return plan.Command{
		Kind:      plan.CommandStatement,
		Sprint:    "sprint-02",
		Statement: "0001",
		Path:      ".ai-workspace/reports/sprint-02/statements/0001-planning.md",
		CommandID: "statement:sprint-02/0001",
	}
}

func feedbackCommand(id string, path string, approved bool, answers map[string]string) plan.Command {
	return plan.Command{
		Kind:      plan.CommandFeedback,
		Sprint:    "sprint-02",
		Statement: "0001",
		Feedback: &plan.Feedback{
			ID:        id,
			Sprint:    "sprint-02",
			Statement: "0001",
			Answers:   answers,
			Approved:  approved,
		},
		Path:      path,
		CommandID: "feedback:sprint-02/0001/" + id,
	}
}

func promptFeedbackCommand(id string, path string, prompt string, answers map[string]string) plan.Command {
	command := feedbackCommand(id, path, false, answers)
	command.Feedback.Prompt = prompt
	return command
}

func TestServiceStatementPublishesEvents(t *testing.T) {
	t.Parallel()
	questions := []model.Question{
		{ID: "q1", Text: "Choose storage", Options: []string{"postgres", "sqlite"}},
		{ID: "q2", Text: "Additional context", AllowFreeText: true},
	}
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	agent := &scriptedPlanAgent{results: []scriptedResult{
		{result: plan.AgentResult{
			Status:    model.PlanStatusAwaitingApproval,
			PlanPath:  planPath,
			SessionID: "session-1",
			Questions: questions,
		}},
	}}
	events := &memoryEventLog{}
	service := newTestService(t, events, agent)
	command := statementCommand()

	outcome, err := service.Advance(context.Background(), command)
	if err != nil {
		t.Fatalf("advance statement: %v", err)
	}
	if outcome.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", outcome.State, plan.StateAwaitingFeedback)
	}
	if outcome.SessionID != "session-1" || outcome.PlanPath != planPath {
		t.Fatalf("unexpected outcome: %#v", outcome)
	}
	if !reflect.DeepEqual(outcome.Questions, questions) {
		t.Fatalf("questions = %#v, want %#v", outcome.Questions, questions)
	}
	emitted := events.snapshot()
	if len(emitted) != 2 {
		t.Fatalf("event count = %d, want 2", len(emitted))
	}

	cases := []struct {
		name    string
		index   int
		kind    string
		payload map[string]any
	}{
		{
			name:  "statement.submitted",
			index: 0,
			kind:  model.PlanEventStatementSubmitted,
			payload: map[string]any{
				"statement":      "0001",
				"statement_path": command.Path,
			},
		},
		{
			name:  "plan.ready",
			index: 1,
			kind:  model.PlanEventPlanReady,
			payload: map[string]any{
				"statement":  "0001",
				"plan_path":  planPath,
				"session_id": "session-1",
				"iteration":  1,
				"questions":  questions,
			},
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			event := emitted[testCase.index]
			if event.Event != testCase.kind {
				t.Fatalf("event = %q, want %q", event.Event, testCase.kind)
			}
			if event.SprintID != "sprint-02" {
				t.Fatalf("sprint = %q, want sprint-02", event.SprintID)
			}
			if event.TaskID != "" || event.Role != "" || event.Status != "" {
				t.Fatalf("plan event has task fields: %#v", event)
			}
			if !reflect.DeepEqual(event.Payload, testCase.payload) {
				t.Fatalf("payload = %#v, want %#v", event.Payload, testCase.payload)
			}
		})
	}
}

func TestServiceFeedbackAndApproval(t *testing.T) {
	t.Parallel()
	questions := []model.Question{{ID: "q1", Text: "Choose storage", Options: []string{"postgres", "sqlite"}}}
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	agent := &scriptedPlanAgent{results: []scriptedResult{
		{result: plan.AgentResult{Status: model.PlanStatusAwaitingApproval, PlanPath: planPath, SessionID: "session-1", Questions: questions}},
		{result: plan.AgentResult{Status: model.PlanStatusAwaitingApproval, PlanPath: planPath, SessionID: "session-1", Questions: questions}},
		{result: plan.AgentResult{Status: model.PlanStatusSliced, PlanPath: planPath, SessionID: "session-1", TaskIDs: []model.TaskID{"0007", "0008"}, ADRPath: "docs/adr/0004-plan.md"}},
	}}
	events := &memoryEventLog{}
	service := newTestService(t, events, agent)
	statement := statementCommand()
	feedbackPath := ".ai-workspace/plan/sprint-02/0001/feedback-0001.json"
	approvePath := ".ai-workspace/plan/sprint-02/0001/feedback-0002.json"
	feedback := feedbackCommand("fb-1", feedbackPath, false, map[string]string{"q1": "sqlite"})
	approve := feedbackCommand("fb-2", approvePath, true, nil)

	if _, err := service.Advance(context.Background(), statement); err != nil {
		t.Fatalf("advance statement: %v", err)
	}
	if _, err := service.Advance(context.Background(), feedback); err != nil {
		t.Fatalf("advance feedback: %v", err)
	}
	outcome, err := service.Advance(context.Background(), approve)
	if err != nil {
		t.Fatalf("advance approval: %v", err)
	}
	if outcome.State != plan.StateReadyToRun {
		t.Fatalf("state = %s, want %s", outcome.State, plan.StateReadyToRun)
	}
	if outcome.SessionID != "session-1" || !slices.Equal(outcome.TaskIDs, []model.TaskID{"0007", "0008"}) {
		t.Fatalf("unexpected outcome: %#v", outcome)
	}

	requests := agent.snapshotRequests()
	if len(requests) != 3 {
		t.Fatalf("agent calls = %d, want 3", len(requests))
	}
	requestCases := []struct {
		name         string
		index        int
		session      string
		approved     bool
		feedbackID   string
		feedbackPath string
	}{
		{name: "initial draft", index: 0},
		{name: "feedback draft reuses session", index: 1, session: "session-1", feedbackID: "fb-1", feedbackPath: feedbackPath},
		{name: "approved slicing reuses session", index: 2, session: "session-1", approved: true, feedbackID: "fb-2", feedbackPath: approvePath},
	}
	for _, testCase := range requestCases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			request := requests[testCase.index]
			if request.SessionID != testCase.session {
				t.Fatalf("session = %q, want %q", request.SessionID, testCase.session)
			}
			if request.Approved != testCase.approved {
				t.Fatalf("approved = %t, want %t", request.Approved, testCase.approved)
			}
			if testCase.feedbackID == "" {
				if request.Feedback != nil {
					t.Fatalf("unexpected feedback: %#v", request.Feedback)
				}
			} else if request.Feedback == nil || request.Feedback.ID != testCase.feedbackID {
				t.Fatalf("feedback = %#v, want id %q", request.Feedback, testCase.feedbackID)
			}
			if request.FeedbackPath != testCase.feedbackPath {
				t.Fatalf("feedback path = %q, want %q", request.FeedbackPath, testCase.feedbackPath)
			}
		})
	}

	emitted := events.snapshot()
	if len(emitted) != 7 {
		t.Fatalf("event count = %d, want 7", len(emitted))
	}
	eventCases := []struct {
		name    string
		index   int
		kind    string
		payload map[string]any
	}{
		{
			name:  "plan.feedback iteration",
			index: 2,
			kind:  model.PlanEventPlanFeedback,
			payload: map[string]any{
				"statement":     "0001",
				"plan_path":     planPath,
				"session_id":    "session-1",
				"iteration":     1,
				"feedback_id":   "fb-1",
				"feedback_path": feedbackPath,
				"answers":       map[string]string{"q1": "sqlite"},
				"prompt":        "",
				"approved":      false,
			},
		},
		{
			name:  "plan.ready after feedback",
			index: 3,
			kind:  model.PlanEventPlanReady,
			payload: map[string]any{
				"statement":  "0001",
				"plan_path":  planPath,
				"session_id": "session-1",
				"iteration":  2,
				"questions":  questions,
			},
		},
		{
			name:  "plan.feedback approval",
			index: 4,
			kind:  model.PlanEventPlanFeedback,
			payload: map[string]any{
				"statement":     "0001",
				"plan_path":     planPath,
				"session_id":    "session-1",
				"iteration":     2,
				"feedback_id":   "fb-2",
				"feedback_path": approvePath,
				"answers":       map[string]string(nil),
				"prompt":        "",
				"approved":      true,
			},
		},
		{
			name:  "plan.approved",
			index: 5,
			kind:  model.PlanEventPlanApproved,
			payload: map[string]any{
				"statement":  "0001",
				"plan_path":  planPath,
				"session_id": "session-1",
				"iteration":  3,
				"prompt":     "",
			},
		},
		{
			name:  "tasks.sliced",
			index: 6,
			kind:  model.PlanEventTasksSliced,
			payload: map[string]any{
				"statement":  "0001",
				"plan_path":  planPath,
				"session_id": "session-1",
				"task_ids":   []model.TaskID{"0007", "0008"},
				"adr_path":   "docs/adr/0004-plan.md",
			},
		},
	}
	for _, testCase := range eventCases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			event := emitted[testCase.index]
			if event.Event != testCase.kind {
				t.Fatalf("event = %q, want %q", event.Event, testCase.kind)
			}
			if !reflect.DeepEqual(event.Payload, testCase.payload) {
				t.Fatalf("payload = %#v, want %#v", event.Payload, testCase.payload)
			}
		})
	}
}

func TestServicePromptOnlyFeedbackKeepsJournal(t *testing.T) {
	t.Parallel()
	questions := []model.Question{
		{ID: "q1", Text: "Choose storage", Options: []string{"postgres", "sqlite"}},
		{ID: "q2", Text: "Additional context", AllowFreeText: true},
	}
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	agent := &scriptedPlanAgent{results: []scriptedResult{
		{result: plan.AgentResult{Status: model.PlanStatusAwaitingApproval, PlanPath: planPath, SessionID: "session-1", Questions: questions}},
		{result: plan.AgentResult{Status: model.PlanStatusAwaitingApproval, PlanPath: planPath, SessionID: "session-1", Questions: questions}},
	}}
	events := &memoryEventLog{}
	service := newTestService(t, events, agent)
	if _, err := service.Advance(context.Background(), statementCommand()); err != nil {
		t.Fatalf("advance statement: %v", err)
	}
	before := events.snapshot()

	invalid := promptFeedbackCommand("fb-unknown", ".ai-workspace/plan/sprint-02/0001/feedback-0002.json", "switch storage", map[string]string{"q9": "postgres"})
	if _, err := service.Advance(context.Background(), invalid); !errors.Is(err, plan.ErrInvalidFeedback) {
		t.Fatalf("invalid feedback error = %v, want %v", err, plan.ErrInvalidFeedback)
	}
	if after := events.snapshot(); !reflect.DeepEqual(after, before) {
		t.Fatalf("journal after invalid feedback = %#v, want %#v", after, before)
	}
	state, err := service.State(context.Background(), testRef())
	if err != nil {
		t.Fatalf("state after invalid feedback: %v", err)
	}
	if state.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", state.State, plan.StateAwaitingFeedback)
	}
	if len(state.FeedbackIDs) != 0 {
		t.Fatalf("feedback history = %v, want empty", state.FeedbackIDs)
	}

	correctedPath := ".ai-workspace/plan/sprint-02/0001/feedback-0002.json"
	corrected := promptFeedbackCommand("fb-prompt", correctedPath, "switch storage to sqlite", map[string]string{"q1": "sqlite"})
	outcome, err := service.Advance(context.Background(), corrected)
	if err != nil {
		t.Fatalf("advance corrected feedback: %v", err)
	}
	if outcome.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", outcome.State, plan.StateAwaitingFeedback)
	}
	requests := agent.snapshotRequests()
	if len(requests) != 2 {
		t.Fatalf("agent calls = %d, want 2", len(requests))
	}
	request := requests[1]
	if request.Feedback == nil || request.Feedback.Prompt != "switch storage to sqlite" {
		t.Fatalf("draft feedback = %#v, want prompt-only feedback preserved", request.Feedback)
	}
	if !reflect.DeepEqual(request.Feedback.Answers, map[string]string{"q1": "sqlite"}) {
		t.Fatalf("draft answers = %#v, want partial answers", request.Feedback.Answers)
	}
	if request.FeedbackPath != correctedPath {
		t.Fatalf("draft feedback path = %q, want %q", request.FeedbackPath, correctedPath)
	}

	emitted := events.snapshot()
	if len(emitted) != 4 {
		t.Fatalf("event count = %d, want 4", len(emitted))
	}
	feedbackPayload := map[string]any{
		"statement":     "0001",
		"plan_path":     planPath,
		"session_id":    "session-1",
		"iteration":     1,
		"feedback_id":   "fb-prompt",
		"feedback_path": correctedPath,
		"answers":       map[string]string{"q1": "sqlite"},
		"prompt":        "switch storage to sqlite",
		"approved":      false,
	}
	if emitted[2].Event != model.PlanEventPlanFeedback || !reflect.DeepEqual(emitted[2].Payload, feedbackPayload) {
		t.Fatalf("plan.feedback event = %#v, want payload %#v", emitted[2], feedbackPayload)
	}
	if emitted[3].Event != model.PlanEventPlanReady || !reflect.DeepEqual(emitted[3].Payload["questions"], questions) {
		t.Fatalf("plan.ready event = %#v, want questions preserved", emitted[3])
	}
}

func TestServiceReplayRestoresWithoutDuplicates(t *testing.T) {
	t.Parallel()
	questions := []model.Question{{ID: "q1", Text: "Choose storage", Options: []string{"postgres", "sqlite"}}}
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	agent := &scriptedPlanAgent{results: []scriptedResult{
		{result: plan.AgentResult{Status: model.PlanStatusAwaitingApproval, PlanPath: planPath, SessionID: "session-1", Questions: questions}},
		{result: plan.AgentResult{Status: model.PlanStatusAwaitingApproval, PlanPath: planPath, SessionID: "session-1", Questions: questions}},
	}}
	events := &memoryEventLog{}
	service := newTestService(t, events, agent)
	statement := statementCommand()
	feedback := feedbackCommand("fb-1", ".ai-workspace/plan/sprint-02/0001/feedback-0001.json", false, map[string]string{"q1": "postgres"})

	if _, err := service.Advance(context.Background(), statement); err != nil {
		t.Fatalf("advance statement: %v", err)
	}
	if _, err := service.Advance(context.Background(), feedback); err != nil {
		t.Fatalf("advance feedback: %v", err)
	}
	if count := len(events.snapshot()); count != 4 {
		t.Fatalf("event count before restart = %d, want 4", count)
	}

	restartedAgent := &scriptedPlanAgent{}
	restarted := newTestService(t, events, restartedAgent)
	state, err := restarted.State(context.Background(), testRef())
	if err != nil {
		t.Fatalf("state after restart: %v", err)
	}
	if state.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", state.State, plan.StateAwaitingFeedback)
	}
	if state.SessionID != "session-1" || state.PlanPath != planPath {
		t.Fatalf("unexpected recovered state: %#v", state)
	}
	if !slices.Equal(state.FeedbackIDs, []string{"fb-1"}) || state.Iterations != 1 {
		t.Fatalf("unexpected feedback history: %#v", state)
	}

	if _, err := restarted.Advance(context.Background(), statement); err != nil {
		t.Fatalf("replay statement: %v", err)
	}
	if _, err := restarted.Advance(context.Background(), feedback); err != nil {
		t.Fatalf("replay feedback: %v", err)
	}
	if count := len(events.snapshot()); count != 4 {
		t.Fatalf("event count after replay = %d, want 4", count)
	}
	if requests := restartedAgent.snapshotRequests(); len(requests) != 0 {
		t.Fatalf("unexpected agent calls after replay: %d", len(requests))
	}

	restored, err := restarted.State(context.Background(), testRef())
	if err != nil {
		t.Fatalf("state after replay: %v", err)
	}
	if !reflect.DeepEqual(restored, state) {
		t.Fatalf("state changed after replay: got %#v, want %#v", restored, state)
	}
}

func TestServiceDraftingResumesPendingFeedback(t *testing.T) {
	t.Parallel()
	questions := unitQuestions()
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	feedbackPath := ".ai-workspace/plan/sprint-02/0001/feedback-0001.json"
	events := &memoryEventLog{}
	seedJournal(t, events,
		statementJournalEvent(),
		planReadyJournalEvent(planPath, questions),
		planFeedbackJournalEvent("fb-1", planPath, feedbackPath, false),
	)
	agent := &scriptedPlanAgent{results: []scriptedResult{
		{result: plan.AgentResult{Status: model.PlanStatusAwaitingApproval, PlanPath: planPath, SessionID: "session-1", Questions: questions}},
	}}
	service := newTestService(t, events, agent)

	outcome, err := service.Advance(context.Background(), statementCommand())
	if err != nil {
		t.Fatalf("advance drafting statement: %v", err)
	}
	if outcome.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", outcome.State, plan.StateAwaitingFeedback)
	}
	requests := agent.snapshotRequests()
	if len(requests) != 1 {
		t.Fatalf("agent calls = %d, want 1", len(requests))
	}
	request := requests[0]
	if request.SessionID != "session-1" {
		t.Fatalf("session = %q, want session-1", request.SessionID)
	}
	if request.Feedback == nil || request.Feedback.ID != "fb-1" {
		t.Fatalf("draft feedback = %#v, want fb-1", request.Feedback)
	}
	if !reflect.DeepEqual(request.Feedback.Answers, map[string]string{"q1": "a"}) {
		t.Fatalf("draft answers = %#v, want saved answers", request.Feedback.Answers)
	}
	if request.FeedbackPath != feedbackPath {
		t.Fatalf("feedback path = %q, want %q", request.FeedbackPath, feedbackPath)
	}
	if request.Approved {
		t.Fatalf("draft request approved = true, want false")
	}

	emitted := events.snapshot()
	if count := countJournalKind(emitted, model.PlanEventPlanFeedback); count != 1 {
		t.Fatalf("plan.feedback events = %d, want 1", count)
	}
	if len(emitted) != 4 {
		t.Fatalf("event count = %d, want 4", len(emitted))
	}

	state, err := service.State(context.Background(), testRef())
	if err != nil {
		t.Fatalf("state after draft: %v", err)
	}
	if state.State != plan.StateAwaitingFeedback {
		t.Fatalf("state = %s, want %s", state.State, plan.StateAwaitingFeedback)
	}
	if state.PendingFeedback != nil || state.PendingFeedbackPath != "" {
		t.Fatalf("pending feedback not cleared: %#v", state)
	}

	before := len(events.snapshot())
	if _, err := service.Advance(context.Background(), feedbackCommand("fb-1", feedbackPath, false, map[string]string{"q1": "a"})); err != nil {
		t.Fatalf("replay duplicate feedback: %v", err)
	}
	if after := len(events.snapshot()); after != before {
		t.Fatalf("events after duplicate feedback = %d, want %d", after, before)
	}
	if count := len(agent.snapshotRequests()); count != 1 {
		t.Fatalf("agent calls after duplicate feedback = %d, want 1", count)
	}
}

func TestServiceProcessDraftingUsesPendingFeedback(t *testing.T) {
	t.Parallel()
	questions := unitQuestions()
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	feedbackPath := ".ai-workspace/plan/sprint-02/0001/feedback-0001.json"
	prompt := "добавь поддержку ports"
	pending := model.Event{
		Event:    model.PlanEventPlanFeedback,
		SprintID: "sprint-02",
		Payload: map[string]any{
			"statement":     "0001",
			"plan_path":     planPath,
			"session_id":    "session-1",
			"feedback_id":   "fb-pending",
			"feedback_path": feedbackPath,
			"answers":       map[string]any{"q1": "a"},
			"prompt":        prompt,
			"approved":      false,
		},
	}
	events := &memoryEventLog{}
	seedJournal(t, events, statementJournalEvent(), planReadyJournalEvent(planPath, questions), pending)
	agent := &scriptedPlanAgent{results: []scriptedResult{
		{result: plan.AgentResult{Status: model.PlanStatusAwaitingApproval, PlanPath: planPath, SessionID: "session-1", Questions: questions}},
	}}
	source := &staticPlanSource{commands: []plan.Command{statementCommand()}}
	service, err := plan.NewService(source, events, agent, plan.ServiceConfig{})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	outcomes, err := service.Process(context.Background(), "sprint-02")
	if err != nil {
		t.Fatalf("process drafting: %v", err)
	}
	if len(outcomes) != 1 || outcomes[0].State != plan.StateAwaitingFeedback {
		t.Fatalf("outcomes = %#v, want one AwaitingFeedback", outcomes)
	}
	requests := agent.snapshotRequests()
	if len(requests) != 1 {
		t.Fatalf("agent calls = %d, want 1", len(requests))
	}
	request := requests[0]
	if request.SessionID != "session-1" {
		t.Fatalf("session = %q, want session-1", request.SessionID)
	}
	if request.Feedback == nil || request.Feedback.ID != "fb-pending" {
		t.Fatalf("draft feedback = %#v, want fb-pending", request.Feedback)
	}
	if !reflect.DeepEqual(request.Feedback.Answers, map[string]string{"q1": "a"}) {
		t.Fatalf("draft answers = %#v, want saved answers", request.Feedback.Answers)
	}
	if request.Feedback.Prompt != prompt {
		t.Fatalf("draft prompt = %q, want %q", request.Feedback.Prompt, prompt)
	}
	if request.FeedbackPath != feedbackPath {
		t.Fatalf("feedback path = %q, want %q", request.FeedbackPath, feedbackPath)
	}
	emitted := events.snapshot()
	if count := countJournalKind(emitted, model.PlanEventPlanFeedback); count != 1 {
		t.Fatalf("plan.feedback events = %d, want 1", count)
	}
	if len(emitted) != 4 {
		t.Fatalf("event count = %d, want 4", len(emitted))
	}
}

func TestServiceSlicingResumesSliceOnce(t *testing.T) {
	t.Parallel()
	questions := unitQuestions()
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	feedbackPath := ".ai-workspace/plan/sprint-02/0001/feedback-0002.json"
	events := &memoryEventLog{}
	seedJournal(t, events,
		statementJournalEvent(),
		planReadyJournalEvent(planPath, questions),
		planFeedbackJournalEvent("fb-approved", planPath, feedbackPath, true),
		planApprovedJournalEvent(planPath),
	)

	recovered, err := plan.Recover(events.snapshot(), testRef(), plan.DefaultMaxIterations)
	if err != nil {
		t.Fatalf("recover slicing state: %v", err)
	}
	if recovered.State != plan.StateSlicing {
		t.Fatalf("state = %s, want %s", recovered.State, plan.StateSlicing)
	}
	if !recovered.ApprovalRecorded {
		t.Fatalf("approval not recorded in recovered slicing state")
	}
	if recovered.PendingFeedback == nil || recovered.PendingFeedback.ID != "fb-approved" {
		t.Fatalf("pending feedback = %#v, want fb-approved", recovered.PendingFeedback)
	}

	agent := &scriptedPlanAgent{results: []scriptedResult{
		{result: plan.AgentResult{Status: model.PlanStatusSliced, PlanPath: planPath, SessionID: "session-1", TaskIDs: []model.TaskID{"0004", "0006"}}},
	}}
	service := newTestService(t, events, agent)

	outcome, err := service.Advance(context.Background(), statementCommand())
	if err != nil {
		t.Fatalf("advance slicing statement: %v", err)
	}
	if outcome.State != plan.StateReadyToRun {
		t.Fatalf("state = %s, want %s", outcome.State, plan.StateReadyToRun)
	}
	if !slices.Equal(outcome.TaskIDs, []model.TaskID{"0004", "0006"}) {
		t.Fatalf("task ids = %v, want [0004 0006]", outcome.TaskIDs)
	}
	requests := agent.snapshotRequests()
	if len(requests) != 1 {
		t.Fatalf("agent calls = %d, want 1", len(requests))
	}
	if !requests[0].Approved {
		t.Fatalf("slice request approved = false, want true")
	}
	if requests[0].Feedback == nil || requests[0].Feedback.ID != "fb-approved" {
		t.Fatalf("slice feedback = %#v, want fb-approved", requests[0].Feedback)
	}
	if requests[0].FeedbackPath != feedbackPath {
		t.Fatalf("slice feedback path = %q, want %q", requests[0].FeedbackPath, feedbackPath)
	}

	emitted := events.snapshot()
	if count := countJournalKind(emitted, model.PlanEventPlanApproved); count != 1 {
		t.Fatalf("plan.approved events = %d, want 1", count)
	}
	if count := countJournalKind(emitted, model.PlanEventTasksSliced); count != 1 {
		t.Fatalf("tasks.sliced events = %d, want 1", count)
	}
	if len(emitted) != 5 {
		t.Fatalf("event count = %d, want 5", len(emitted))
	}

	outcome, err = service.Advance(context.Background(), statementCommand())
	if err != nil {
		t.Fatalf("repeat slicing advance: %v", err)
	}
	if outcome.State != plan.StateReadyToRun {
		t.Fatalf("state after repeat = %s, want %s", outcome.State, plan.StateReadyToRun)
	}
	if count := len(agent.snapshotRequests()); count != 1 {
		t.Fatalf("agent calls after repeat = %d, want 1", count)
	}
	if count := countJournalKind(events.snapshot(), model.PlanEventTasksSliced); count != 1 {
		t.Fatalf("tasks.sliced events after repeat = %d, want 1", count)
	}
}

func TestServiceResumesApprovedFeedbackAfterApprovedFailure(t *testing.T) {
	t.Parallel()
	questions := unitQuestions()
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	feedbackPath := ".ai-workspace/plan/sprint-02/0001/feedback-0002.json"
	inner := &memoryEventLog{}
	seedJournal(t, inner,
		statementJournalEvent(),
		planReadyJournalEvent(planPath, questions),
		planFeedbackJournalEvent("fb-approved", planPath, feedbackPath, true),
	)

	failing := &failingEventLog{inner: inner, failKind: model.PlanEventPlanApproved}
	failingAgent := &scriptedPlanAgent{}
	firstService := newTestService(t, failing, failingAgent)
	if _, err := firstService.Advance(context.Background(), statementCommand()); err == nil {
		t.Fatalf("advance above plan.approved failure returned nil error")
	}
	if count := len(failingAgent.snapshotRequests()); count != 0 {
		t.Fatalf("agent calls before plan.approved was published = %d, want 0", count)
	}
	if count := countJournalKind(inner.snapshot(), model.PlanEventPlanApproved); count != 0 {
		t.Fatalf("plan.approved events after injected failure = %d, want 0", count)
	}
	recovered, err := plan.Recover(inner.snapshot(), testRef(), plan.DefaultMaxIterations)
	if err != nil {
		t.Fatalf("recover after injected failure: %v", err)
	}
	if recovered.State != plan.StateSlicing || recovered.ApprovalRecorded {
		t.Fatalf("recovered state = %s approvalRecorded = %t, want Slicing without approval", recovered.State, recovered.ApprovalRecorded)
	}
	if recovered.PendingFeedback == nil || !recovered.PendingFeedback.Approved {
		t.Fatalf("pending feedback = %#v, want approved feedback", recovered.PendingFeedback)
	}

	agent := &scriptedPlanAgent{results: []scriptedResult{
		{result: plan.AgentResult{Status: model.PlanStatusSliced, PlanPath: planPath, SessionID: "session-1", TaskIDs: []model.TaskID{"0007", "0008"}}},
	}}
	service := newTestService(t, inner, agent)
	outcome, err := service.Advance(context.Background(), statementCommand())
	if err != nil {
		t.Fatalf("resume after injected failure: %v", err)
	}
	if outcome.State != plan.StateReadyToRun {
		t.Fatalf("state = %s, want %s", outcome.State, plan.StateReadyToRun)
	}
	if !slices.Equal(outcome.TaskIDs, []model.TaskID{"0007", "0008"}) {
		t.Fatalf("task ids = %v, want [0007 0008]", outcome.TaskIDs)
	}
	requests := agent.snapshotRequests()
	if len(requests) != 1 {
		t.Fatalf("agent calls = %d, want 1", len(requests))
	}
	if !requests[0].Approved || requests[0].Feedback == nil || requests[0].Feedback.ID != "fb-approved" {
		t.Fatalf("slice request = %#v, want approved feedback fb-approved", requests[0])
	}
	emitted := inner.snapshot()
	if count := countJournalKind(emitted, model.PlanEventPlanApproved); count != 1 {
		t.Fatalf("plan.approved events = %d, want 1", count)
	}
	if count := countJournalKind(emitted, model.PlanEventTasksSliced); count != 1 {
		t.Fatalf("tasks.sliced events = %d, want 1", count)
	}
}
