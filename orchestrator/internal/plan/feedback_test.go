package plan_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
)

func TestFeedbackValidation(t *testing.T) {
	t.Parallel()
	questions := []model.Question{
		{ID: "q1", Text: "Pick one", Options: []string{"a", "b"}},
		{ID: "q2", Text: "Details", AllowFreeText: true},
	}
	base := plan.PlanState{Ref: testRef(), State: plan.StateAwaitingFeedback, Questions: questions, MaxIterations: plan.DefaultMaxIterations}
	duplicate := base
	duplicate.FeedbackIDs = []string{"fb-dup"}
	answers := func() map[string]string {
		return map[string]string{"q1": "a", "q2": "details"}
	}

	cases := []struct {
		name          string
		state         plan.PlanState
		feedback      *plan.Feedback
		wantState     plan.State
		wantErr       error
		wantUnchanged bool
		wantContains  string
	}{
		{
			name:      "value from options",
			state:     base,
			feedback:  &plan.Feedback{ID: "fb-1", Answers: map[string]string{"q1": "b", "q2": "details"}},
			wantState: plan.StateDrafting,
		},
		{
			name:      "allowed free text",
			state:     base,
			feedback:  &plan.Feedback{ID: "fb-2", Answers: map[string]string{"q1": "a", "q2": "  use postgres  "}},
			wantState: plan.StateDrafting,
		},
		{
			name:      "prompt only without answers",
			state:     base,
			feedback:  &plan.Feedback{ID: "fb-prompt", Prompt: "switch to postgres"},
			wantState: plan.StateDrafting,
		},
		{
			name:      "prompt with partial answers",
			state:     base,
			feedback:  &plan.Feedback{ID: "fb-partial", Prompt: "refine", Answers: map[string]string{"q1": "a"}},
			wantState: plan.StateDrafting,
		},
		{
			name:          "prompt with unknown question id",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-unknown", Prompt: "refine", Answers: map[string]string{"q1": "a", "q9": "x"}},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
		},
		{
			name:          "prompt with invalid answer value",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-invalid", Prompt: "refine", Answers: map[string]string{"q1": "c"}},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
		},
		{
			name:          "blank prompt without answers",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-blank", Prompt: "   \t "},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
			wantContains:  "missing answer",
		},
		{
			name:          "blank prompt with partial answers",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-blank-partial", Prompt: " \n ", Answers: map[string]string{"q1": "a"}},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
			wantContains:  "missing answer",
		},
		{
			name:          "forbidden free text",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-3", Answers: map[string]string{"q1": "c", "q2": "details"}},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
		},
		{
			name:          "blank free text",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-4", Answers: map[string]string{"q1": "a", "q2": "   "}},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
		},
		{
			name:          "unknown question id",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-5", Answers: map[string]string{"q1": "a", "q2": "details", "q9": "x"}},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
		},
		{
			name:          "missing answers without approval",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-6"},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
		},
		{
			name:      "approved without answers",
			state:     base,
			feedback:  &plan.Feedback{ID: "fb-7", Approved: true},
			wantState: plan.StateSlicing,
		},
		{
			name:          "prompt exceeds limit",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-8", Answers: answers(), Prompt: strings.Repeat("x", plan.MaxPromptBytes+1)},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
		},
		{
			name:          "prompt contains null byte",
			state:         base,
			feedback:      &plan.Feedback{ID: "fb-9", Answers: answers(), Prompt: "prefix\x00suffix"},
			wantState:     plan.StateAwaitingFeedback,
			wantErr:       plan.ErrInvalidFeedback,
			wantUnchanged: true,
		},
		{
			name:          "duplicate feedback id",
			state:         duplicate,
			feedback:      &plan.Feedback{ID: "fb-dup", Answers: answers()},
			wantState:     plan.StateAwaitingFeedback,
			wantUnchanged: true,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := tc.state.Apply(plan.Event{Kind: plan.EventPlanFeedback, Feedback: tc.feedback})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantContains != "" && (err == nil || !strings.Contains(err.Error(), tc.wantContains)) {
				t.Fatalf("error = %v, want message containing %q", err, tc.wantContains)
			}
			if got.State != tc.wantState {
				t.Fatalf("state = %s, want %s", got.State, tc.wantState)
			}
			if tc.wantUnchanged && !reflect.DeepEqual(got, tc.state) {
				t.Fatalf("state changed: got %+v, want %+v", got, tc.state)
			}
			if tc.wantErr != nil {
				corrected, correctedErr := got.Apply(plan.Event{Kind: plan.EventPlanFeedback, Feedback: &plan.Feedback{ID: "fb-corrected", Answers: answers()}})
				if correctedErr != nil {
					t.Fatalf("corrected feedback rejected: %v", correctedErr)
				}
				if corrected.State != plan.StateDrafting {
					t.Fatalf("state after corrected feedback = %s, want %s", corrected.State, plan.StateDrafting)
				}
			}
		})
	}
}
