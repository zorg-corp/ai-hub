package plan_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
)

func testRef() plan.Ref {
	return plan.Ref{Sprint: "sprint-02", Statement: "0001"}
}

func TestApplyTransitions(t *testing.T) {
	t.Parallel()
	questions := []model.Question{{ID: "q1", Text: "Pick one", Options: []string{"a", "b"}}}
	ready := plan.Event{Kind: plan.EventPlanReady, PlanPath: "plans/0001.md", SessionID: "session-1", Questions: questions}
	feedback := plan.Event{Kind: plan.EventPlanFeedback, Feedback: &plan.Feedback{ID: "fb-1", Answers: map[string]string{"q1": "a"}}}
	approvedFeedback := plan.Event{Kind: plan.EventPlanFeedback, Feedback: &plan.Feedback{ID: "fb-approved", Approved: true}}
	approved := plan.Event{Kind: plan.EventPlanApproved, PlanPath: "plans/0001.md", SessionID: "session-1"}
	sliced := plan.Event{Kind: plan.EventTasksSliced, TaskIDs: []model.TaskID{"0004", "0006"}}
	failed := plan.Event{Kind: plan.EventAgentFailed, Reason: "agent exploded"}
	blocked := plan.Event{Kind: plan.EventBlock, Reason: "manual block"}
	unknown := plan.Event{Kind: plan.EventKind("plan.unknown")}

	baseState := func(state plan.State) plan.PlanState {
		result := plan.PlanState{Ref: testRef(), State: state, MaxIterations: plan.DefaultMaxIterations}
		if state == plan.StateAwaitingFeedback {
			result.Questions = append([]model.Question(nil), questions...)
		}
		return result
	}
	limitState := baseState(plan.StateAwaitingFeedback)
	limitState.Iterations = plan.DefaultMaxIterations

	cases := []struct {
		name       string
		state      plan.PlanState
		event      plan.Event
		wantState  plan.State
		wantReason string
		wantErr    error
	}{
		{name: "New statement submitted", state: baseState(plan.StateNew), event: plan.Event{Kind: plan.EventStatementSubmitted}, wantState: plan.StateDrafting},
		{name: "New plan ready", state: baseState(plan.StateNew), event: ready, wantState: plan.StateNew, wantErr: plan.ErrInvalidTransition},
		{name: "New plan feedback", state: baseState(plan.StateNew), event: feedback, wantState: plan.StateNew, wantErr: plan.ErrInvalidTransition},
		{name: "New plan approved", state: baseState(plan.StateNew), event: approved, wantState: plan.StateNew, wantErr: plan.ErrInvalidTransition},
		{name: "New tasks sliced", state: baseState(plan.StateNew), event: sliced, wantState: plan.StateNew, wantErr: plan.ErrInvalidTransition},
		{name: "New agent failed", state: baseState(plan.StateNew), event: failed, wantState: plan.StateNew, wantErr: plan.ErrInvalidTransition},
		{name: "New block", state: baseState(plan.StateNew), event: blocked, wantState: plan.StateBlocked, wantReason: "manual block"},

		{name: "Drafting statement submitted", state: baseState(plan.StateDrafting), event: plan.Event{Kind: plan.EventStatementSubmitted}, wantState: plan.StateDrafting},
		{name: "Drafting plan ready", state: baseState(plan.StateDrafting), event: ready, wantState: plan.StateAwaitingFeedback},
		{name: "Drafting plan feedback", state: baseState(plan.StateDrafting), event: feedback, wantState: plan.StateDrafting, wantErr: plan.ErrInvalidTransition},
		{name: "Drafting plan approved", state: baseState(plan.StateDrafting), event: approved, wantState: plan.StateDrafting, wantErr: plan.ErrInvalidTransition},
		{name: "Drafting tasks sliced", state: baseState(plan.StateDrafting), event: sliced, wantState: plan.StateDrafting, wantErr: plan.ErrInvalidTransition},
		{name: "Drafting agent failed", state: baseState(plan.StateDrafting), event: failed, wantState: plan.StateBlocked, wantReason: "agent exploded"},
		{name: "Drafting block", state: baseState(plan.StateDrafting), event: blocked, wantState: plan.StateBlocked, wantReason: "manual block"},

		{name: "AwaitingFeedback statement submitted", state: baseState(plan.StateAwaitingFeedback), event: plan.Event{Kind: plan.EventStatementSubmitted}, wantState: plan.StateAwaitingFeedback},
		{name: "AwaitingFeedback plan ready", state: baseState(plan.StateAwaitingFeedback), event: ready, wantState: plan.StateAwaitingFeedback, wantErr: plan.ErrInvalidTransition},
		{name: "AwaitingFeedback plan feedback", state: baseState(plan.StateAwaitingFeedback), event: feedback, wantState: plan.StateDrafting},
		{name: "AwaitingFeedback approved feedback", state: baseState(plan.StateAwaitingFeedback), event: approvedFeedback, wantState: plan.StateSlicing},
		{name: "AwaitingFeedback plan approved", state: baseState(plan.StateAwaitingFeedback), event: approved, wantState: plan.StateSlicing},
		{name: "AwaitingFeedback tasks sliced", state: baseState(plan.StateAwaitingFeedback), event: sliced, wantState: plan.StateAwaitingFeedback, wantErr: plan.ErrInvalidTransition},
		{name: "AwaitingFeedback agent failed", state: baseState(plan.StateAwaitingFeedback), event: failed, wantState: plan.StateAwaitingFeedback, wantErr: plan.ErrInvalidTransition},
		{name: "AwaitingFeedback block", state: baseState(plan.StateAwaitingFeedback), event: blocked, wantState: plan.StateBlocked, wantReason: "manual block"},
		{name: "AwaitingFeedback feedback limit exceeded", state: limitState, event: feedback, wantState: plan.StateBlocked, wantReason: "feedback iterations limit exceeded"},

		{name: "Slicing statement submitted", state: baseState(plan.StateSlicing), event: plan.Event{Kind: plan.EventStatementSubmitted}, wantState: plan.StateSlicing},
		{name: "Slicing plan ready", state: baseState(plan.StateSlicing), event: ready, wantState: plan.StateSlicing, wantErr: plan.ErrInvalidTransition},
		{name: "Slicing plan feedback", state: baseState(plan.StateSlicing), event: feedback, wantState: plan.StateSlicing, wantErr: plan.ErrInvalidTransition},
		{name: "Slicing plan approved", state: baseState(plan.StateSlicing), event: approved, wantState: plan.StateSlicing},
		{name: "Slicing tasks sliced", state: baseState(plan.StateSlicing), event: sliced, wantState: plan.StateReadyToRun},
		{name: "Slicing agent failed", state: baseState(plan.StateSlicing), event: failed, wantState: plan.StateBlocked, wantReason: "agent exploded"},
		{name: "Slicing block", state: baseState(plan.StateSlicing), event: blocked, wantState: plan.StateBlocked, wantReason: "manual block"},

		{name: "ReadyToRun statement submitted", state: baseState(plan.StateReadyToRun), event: plan.Event{Kind: plan.EventStatementSubmitted}, wantState: plan.StateReadyToRun},
		{name: "ReadyToRun plan ready", state: baseState(plan.StateReadyToRun), event: ready, wantState: plan.StateReadyToRun, wantErr: plan.ErrInvalidTransition},
		{name: "ReadyToRun plan feedback", state: baseState(plan.StateReadyToRun), event: feedback, wantState: plan.StateReadyToRun, wantErr: plan.ErrInvalidTransition},
		{name: "ReadyToRun plan approved", state: baseState(plan.StateReadyToRun), event: approved, wantState: plan.StateReadyToRun},
		{name: "ReadyToRun tasks sliced", state: baseState(plan.StateReadyToRun), event: sliced, wantState: plan.StateReadyToRun},
		{name: "ReadyToRun agent failed", state: baseState(plan.StateReadyToRun), event: failed, wantState: plan.StateReadyToRun, wantErr: plan.ErrInvalidTransition},
		{name: "ReadyToRun block", state: baseState(plan.StateReadyToRun), event: blocked, wantState: plan.StateBlocked, wantReason: "manual block"},

		{name: "Blocked statement submitted", state: baseState(plan.StateBlocked), event: plan.Event{Kind: plan.EventStatementSubmitted}, wantState: plan.StateBlocked},
		{name: "Blocked plan ready", state: baseState(plan.StateBlocked), event: ready, wantState: plan.StateBlocked, wantErr: plan.ErrInvalidTransition},
		{name: "Blocked plan feedback", state: baseState(plan.StateBlocked), event: feedback, wantState: plan.StateBlocked, wantErr: plan.ErrInvalidTransition},
		{name: "Blocked plan approved", state: baseState(plan.StateBlocked), event: approved, wantState: plan.StateBlocked, wantErr: plan.ErrInvalidTransition},
		{name: "Blocked tasks sliced", state: baseState(plan.StateBlocked), event: sliced, wantState: plan.StateBlocked, wantErr: plan.ErrInvalidTransition},
		{name: "Blocked agent failed", state: baseState(plan.StateBlocked), event: failed, wantState: plan.StateBlocked, wantErr: plan.ErrInvalidTransition},
		{name: "Blocked block", state: baseState(plan.StateBlocked), event: blocked, wantState: plan.StateBlocked},

		{name: "unknown event kind", state: baseState(plan.StateNew), event: unknown, wantState: plan.StateNew, wantErr: plan.ErrInvalidEvent},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := tc.state.Apply(tc.event)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if got.State != tc.wantState {
				t.Fatalf("state = %s, want %s", got.State, tc.wantState)
			}
			if tc.wantReason != "" && got.Reason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", got.Reason, tc.wantReason)
			}
			if tc.wantErr != nil && !reflect.DeepEqual(got, tc.state) {
				t.Fatalf("state mutated on error: got %+v, want %+v", got, tc.state)
			}
		})
	}
}
