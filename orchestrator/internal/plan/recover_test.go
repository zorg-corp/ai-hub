package plan_test

import (
	"slices"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
)

func TestRecoverMatrix(t *testing.T) {
	t.Parallel()
	submitted := func(sprint model.SprintID, statement model.TaskID) model.Event {
		return model.Event{
			Event:    string(plan.EventStatementSubmitted),
			SprintID: sprint,
			Payload:  map[string]any{"statement": string(statement)},
		}
	}
	ready := func(planPath, sessionID string) model.Event {
		return model.Event{
			Event:    string(plan.EventPlanReady),
			SprintID: "sprint-02",
			Payload: map[string]any{
				"statement":  "0001",
				"plan_path":  planPath,
				"session_id": sessionID,
				"questions": []any{
					map[string]any{"id": "q1", "text": "Pick one", "options": []any{"a", "b"}, "allow_free_text": true},
				},
			},
		}
	}
	feedback := func(planPath, sessionID string) model.Event {
		return model.Event{
			Event:    string(plan.EventPlanFeedback),
			SprintID: "sprint-02",
			Payload: map[string]any{
				"statement":   "0001",
				"feedback_id": "fb-1",
				"plan_path":   planPath,
				"session_id":  sessionID,
				"answers":     map[string]any{"q1": "a"},
				"approved":    false,
			},
		}
	}
	approved := func(planPath, sessionID string) model.Event {
		return model.Event{
			Event:    string(plan.EventPlanApproved),
			SprintID: "sprint-02",
			Payload:  map[string]any{"statement": "0001", "plan_path": planPath, "session_id": sessionID},
		}
	}
	sliced := func() model.Event {
		return model.Event{
			Event:    string(plan.EventTasksSliced),
			SprintID: "sprint-02",
			Payload:  map[string]any{"statement": "0001", "task_ids": []any{"0004", "0006"}},
		}
	}

	cases := []struct {
		name         string
		events       []model.Event
		wantState    plan.State
		wantSession  string
		wantPlanPath string
		wantTaskIDs  []model.TaskID
	}{
		{
			name:      "empty journal stays new",
			wantState: plan.StateNew,
		},
		{
			name:      "statement submitted",
			events:    []model.Event{submitted("sprint-02", "0001")},
			wantState: plan.StateDrafting,
		},
		{
			name:         "plan ready restores session and plan path",
			events:       []model.Event{submitted("sprint-02", "0001"), ready("plans/0001.md", "session-1")},
			wantState:    plan.StateAwaitingFeedback,
			wantSession:  "session-1",
			wantPlanPath: "plans/0001.md",
		},
		{
			name:         "feedback returns to drafting",
			events:       []model.Event{submitted("sprint-02", "0001"), ready("plans/0001.md", "session-1"), feedback("plans/0001.md", "session-2")},
			wantState:    plan.StateDrafting,
			wantSession:  "session-2",
			wantPlanPath: "plans/0001.md",
		},
		{
			name:         "approval starts slicing",
			events:       []model.Event{submitted("sprint-02", "0001"), ready("plans/0001.md", "session-1"), approved("plans/0001.md", "session-1")},
			wantState:    plan.StateSlicing,
			wantSession:  "session-1",
			wantPlanPath: "plans/0001.md",
		},
		{
			name: "full cycle reaches ready to run",
			events: []model.Event{
				submitted("sprint-02", "0001"),
				ready("plans/0001.md", "session-1"),
				feedback("plans/0001.md", "session-2"),
				ready("plans/0001.md", "session-2"),
				approved("plans/0001.md", "session-2"),
				sliced(),
			},
			wantState:    plan.StateReadyToRun,
			wantSession:  "session-2",
			wantPlanPath: "plans/0001.md",
			wantTaskIDs:  []model.TaskID{"0004", "0006"},
		},
		{
			name: "foreign and non plan events are skipped",
			events: []model.Event{
				submitted("sprint-99", "0001"),
				submitted("sprint-02", "0002"),
				{Event: "task.started", SprintID: "sprint-02", Payload: map[string]any{}},
				submitted("sprint-02", "0001"),
			},
			wantState: plan.StateDrafting,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := plan.Recover(tc.events, testRef(), plan.DefaultMaxIterations)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.State != tc.wantState {
				t.Fatalf("state = %s, want %s", got.State, tc.wantState)
			}
			if got.SessionID != tc.wantSession {
				t.Fatalf("session id = %q, want %q", got.SessionID, tc.wantSession)
			}
			if got.PlanPath != tc.wantPlanPath {
				t.Fatalf("plan path = %q, want %q", got.PlanPath, tc.wantPlanPath)
			}
			if !slices.Equal(got.TaskIDs, tc.wantTaskIDs) {
				t.Fatalf("task ids = %v, want %v", got.TaskIDs, tc.wantTaskIDs)
			}
		})
	}
}

func TestRecoverDraftingPendingFeedback(t *testing.T) {
	t.Parallel()
	questions := unitQuestions()
	planPath := ".ai-workspace/reports/sprint-02/architect/0001-plan.md"
	feedbackPath := ".ai-workspace/plan/sprint-02/0001/feedback-0001.json"
	cases := []struct {
		name            string
		feedbackPath    string
		wantPendingPath string
	}{
		{
			name:            "with feedback path",
			feedbackPath:    feedbackPath,
			wantPendingPath: feedbackPath,
		},
		{
			name:            "legacy event without feedback path",
			wantPendingPath: "",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			events := []model.Event{
				statementJournalEvent(),
				planReadyJournalEvent(planPath, questions),
				planFeedbackJournalEvent("fb-1", planPath, tc.feedbackPath, false),
			}
			got, err := plan.Recover(events, testRef(), plan.DefaultMaxIterations)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.State != plan.StateDrafting {
				t.Fatalf("state = %s, want %s", got.State, plan.StateDrafting)
			}
			if got.PendingFeedback == nil || got.PendingFeedback.ID != "fb-1" {
				t.Fatalf("pending feedback = %#v, want fb-1", got.PendingFeedback)
			}
			if got.PendingFeedbackPath != tc.wantPendingPath {
				t.Fatalf("pending feedback path = %q, want %q", got.PendingFeedbackPath, tc.wantPendingPath)
			}
			if got.Iterations != 1 {
				t.Fatalf("iterations = %d, want 1", got.Iterations)
			}
			if got.ApprovalRecorded {
				t.Fatalf("approval recorded = true, want false")
			}
			if !slices.Equal(got.FeedbackIDs, []string{"fb-1"}) {
				t.Fatalf("feedback ids = %v, want [fb-1]", got.FeedbackIDs)
			}
		})
	}
}
