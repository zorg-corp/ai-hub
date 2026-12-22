package fsm_test

import (
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestHappyPath(t *testing.T) {
	t.Parallel()
	state := fsm.TaskState{
		State:            fsm.StateNew,
		Role:             model.RoleCoder,
		MaxAttempts:      3,
		MaxMergeAttempts: 2,
	}
	cases := []struct {
		name   string
		result model.StepResult
		want   fsm.State
	}{
		{
			name:   "start",
			result: model.StepResult{},
			want:   fsm.StateCoding,
		},
		{
			name:   "coding",
			result: model.StepResult{Role: model.RoleCoder, Status: model.StatusReview},
			want:   fsm.StateTesting,
		},
		{
			name:   "testing",
			result: model.StepResult{Role: model.RoleTester, Verdict: fsm.VerdictPass},
			want:   fsm.StateSecurityReview,
		},
		{
			name:   "security review",
			result: model.StepResult{Role: model.RoleSecurityReviewer, Verdict: fsm.VerdictApproved},
			want:   fsm.StateCodeReview,
		},
		{
			name:   "code review",
			result: model.StepResult{Role: model.RoleReviewer, Verdict: fsm.VerdictApproved},
			want:   fsm.StateMerging,
		},
		{
			name:   "merge",
			result: model.StepResult{Verdict: fsm.VerdictMergeSuccess},
			want:   fsm.StateDone,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			transition := fsm.Next(state, tc.result)
			if transition.Err != nil {
				t.Fatalf("unexpected error: %v", transition.Err)
			}
			if transition.To != tc.want {
				t.Fatalf("got state %s, want %s", transition.To, tc.want)
			}
			if transition.Attempts != state.Attempts {
				t.Fatalf("attempts changed from %d to %d", state.Attempts, transition.Attempts)
			}
			if transition.MergeAttempts != state.MergeAttempts {
				t.Fatalf("merge attempts changed from %d to %d", state.MergeAttempts, transition.MergeAttempts)
			}
			state.State = transition.To
			state.Attempts = transition.Attempts
			state.MergeAttempts = transition.MergeAttempts
		})
	}
	if state.State != fsm.StateDone {
		t.Fatalf("final state %s, want %s", state.State, fsm.StateDone)
	}
}

func TestRetryReturnsToCoding(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		state        fsm.TaskState
		result       model.StepResult
		wantState    fsm.State
		wantAttempts int
	}{
		{
			name:         "testing fail",
			state:        fsm.TaskState{State: fsm.StateTesting, Role: model.RoleCoder, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:       model.StepResult{Role: model.RoleTester, Verdict: fsm.VerdictFail},
			wantState:    fsm.StateCoding,
			wantAttempts: 1,
		},
		{
			name:         "security review changes requested",
			state:        fsm.TaskState{State: fsm.StateSecurityReview, Role: model.RoleCoder, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:       model.StepResult{Role: model.RoleSecurityReviewer, Verdict: fsm.VerdictChangesRequested},
			wantState:    fsm.StateCoding,
			wantAttempts: 1,
		},
		{
			name:         "code review changes requested increments existing attempts",
			state:        fsm.TaskState{State: fsm.StateCodeReview, Role: model.RoleCoder, Attempts: 1, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:       model.StepResult{Role: model.RoleReviewer, Verdict: fsm.VerdictChangesRequested},
			wantState:    fsm.StateCoding,
			wantAttempts: 2,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			transition := fsm.Next(tc.state, tc.result)
			if transition.Err != nil {
				t.Fatalf("unexpected error: %v", transition.Err)
			}
			if transition.To != tc.wantState {
				t.Fatalf("got state %s, want %s", transition.To, tc.wantState)
			}
			if transition.Attempts != tc.wantAttempts {
				t.Fatalf("got attempts %d, want %d", transition.Attempts, tc.wantAttempts)
			}
			if transition.MergeAttempts != tc.state.MergeAttempts {
				t.Fatalf("merge attempts changed from %d to %d", tc.state.MergeAttempts, transition.MergeAttempts)
			}
		})
	}
}

func TestAttemptLimitBlocks(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		state        fsm.TaskState
		result       model.StepResult
		wantAttempts int
	}{
		{
			name:         "testing fail reaches max attempts",
			state:        fsm.TaskState{State: fsm.StateTesting, Role: model.RoleCoder, Attempts: 2, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:       model.StepResult{Role: model.RoleTester, Verdict: fsm.VerdictFail},
			wantAttempts: 3,
		},
		{
			name:         "security review changes requested reaches max attempts",
			state:        fsm.TaskState{State: fsm.StateSecurityReview, Role: model.RoleCoder, Attempts: 2, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:       model.StepResult{Role: model.RoleSecurityReviewer, Verdict: fsm.VerdictChangesRequested},
			wantAttempts: 3,
		},
		{
			name:         "code review changes requested reaches max attempts",
			state:        fsm.TaskState{State: fsm.StateCodeReview, Role: model.RoleCoder, Attempts: 2, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:       model.StepResult{Role: model.RoleReviewer, Verdict: fsm.VerdictChangesRequested},
			wantAttempts: 3,
		},
		{
			name:         "single attempt limit blocks on first failure",
			state:        fsm.TaskState{State: fsm.StateTesting, Role: model.RoleCoder, MaxAttempts: 1, MaxMergeAttempts: 2},
			result:       model.StepResult{Role: model.RoleTester, Verdict: fsm.VerdictFail},
			wantAttempts: 1,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			transition := fsm.Next(tc.state, tc.result)
			if transition.Err != nil {
				t.Fatalf("unexpected error: %v", transition.Err)
			}
			if transition.To != fsm.StateBlocked {
				t.Fatalf("got state %s, want %s", transition.To, fsm.StateBlocked)
			}
			if transition.Attempts != tc.wantAttempts {
				t.Fatalf("got attempts %d, want %d", transition.Attempts, tc.wantAttempts)
			}
		})
	}
}

func TestBlockedAndMergeOutcomes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		state     fsm.TaskState
		result    model.StepResult
		wantState fsm.State
		wantMerge int
	}{
		{
			name:      "testing blocked verdict",
			state:     fsm.TaskState{State: fsm.StateTesting, Role: model.RoleCoder, Attempts: 1, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:    model.StepResult{Role: model.RoleTester, Verdict: fsm.VerdictBlocked},
			wantState: fsm.StateBlocked,
			wantMerge: 0,
		},
		{
			name:      "security review blocked verdict",
			state:     fsm.TaskState{State: fsm.StateSecurityReview, Role: model.RoleCoder, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:    model.StepResult{Role: model.RoleSecurityReviewer, Verdict: fsm.VerdictBlocked},
			wantState: fsm.StateBlocked,
			wantMerge: 0,
		},
		{
			name:      "code review blocked status",
			state:     fsm.TaskState{State: fsm.StateCodeReview, Role: model.RoleCoder, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:    model.StepResult{Role: model.RoleReviewer, Status: model.StatusBlocked},
			wantState: fsm.StateBlocked,
			wantMerge: 0,
		},
		{
			name:      "merge success",
			state:     fsm.TaskState{State: fsm.StateMerging, Role: model.RoleCoder, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:    model.StepResult{Verdict: fsm.VerdictMergeSuccess},
			wantState: fsm.StateDone,
			wantMerge: 0,
		},
		{
			name:      "merge conflict reworks",
			state:     fsm.TaskState{State: fsm.StateMerging, Role: model.RoleCoder, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:    model.StepResult{Verdict: fsm.VerdictMergeConflict},
			wantState: fsm.StateRework,
			wantMerge: 1,
		},
		{
			name:      "merge checks failure reaches max merge attempts",
			state:     fsm.TaskState{State: fsm.StateMerging, Role: model.RoleCoder, MergeAttempts: 1, MaxAttempts: 3, MaxMergeAttempts: 2},
			result:    model.StepResult{Verdict: fsm.VerdictMergeChecksFailed},
			wantState: fsm.StateBlocked,
			wantMerge: 2,
		},
		{
			name:      "single merge attempt limit blocks on conflict",
			state:     fsm.TaskState{State: fsm.StateMerging, Role: model.RoleCoder, MaxAttempts: 3, MaxMergeAttempts: 1},
			result:    model.StepResult{Verdict: fsm.VerdictMergeConflict},
			wantState: fsm.StateBlocked,
			wantMerge: 1,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			transition := fsm.Next(tc.state, tc.result)
			if transition.Err != nil {
				t.Fatalf("unexpected error: %v", transition.Err)
			}
			if transition.To != tc.wantState {
				t.Fatalf("got state %s, want %s", transition.To, tc.wantState)
			}
			if transition.MergeAttempts != tc.wantMerge {
				t.Fatalf("got merge attempts %d, want %d", transition.MergeAttempts, tc.wantMerge)
			}
			if transition.Attempts != tc.state.Attempts {
				t.Fatalf("attempts changed from %d to %d", tc.state.Attempts, transition.Attempts)
			}
		})
	}
}

func TestTesterSkipsCoding(t *testing.T) {
	t.Parallel()
	state := fsm.TaskState{
		State:            fsm.StateNew,
		Role:             model.RoleTester,
		MaxAttempts:      3,
		MaxMergeAttempts: 2,
	}
	first := fsm.Next(state, model.StepResult{})
	if first.Err != nil {
		t.Fatalf("unexpected error: %v", first.Err)
	}
	if first.To != fsm.StateTesting {
		t.Fatalf("got state %s, want %s", first.To, fsm.StateTesting)
	}
	state.State = first.To
	state.Attempts = first.Attempts
	state.MergeAttempts = first.MergeAttempts
	second := fsm.Next(state, model.StepResult{Role: model.RoleTester, Verdict: fsm.VerdictPass})
	if second.Err != nil {
		t.Fatalf("unexpected error: %v", second.Err)
	}
	if second.To != fsm.StateSecurityReview {
		t.Fatalf("got state %s, want %s", second.To, fsm.StateSecurityReview)
	}
}

func TestReworkReturnsToTesting(t *testing.T) {
	t.Parallel()
	state := fsm.TaskState{
		State:            fsm.StateRework,
		Role:             model.RoleCoder,
		MergeAttempts:    1,
		MaxAttempts:      3,
		MaxMergeAttempts: 2,
	}
	cases := []struct {
		name   string
		result model.StepResult
		want   fsm.State
	}{
		{
			name:   "rework completes to testing",
			result: model.StepResult{Role: model.RoleCoder, Status: model.StatusReview},
			want:   fsm.StateTesting,
		},
		{
			name:   "rework blocked",
			result: model.StepResult{Role: model.RoleCoder, Status: model.StatusBlocked},
			want:   fsm.StateBlocked,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			transition := fsm.Next(state, tc.result)
			if transition.Err != nil {
				t.Fatalf("unexpected error: %v", transition.Err)
			}
			if transition.To != tc.want {
				t.Fatalf("got state %s, want %s", transition.To, tc.want)
			}
			if transition.Attempts != state.Attempts {
				t.Fatalf("attempts changed from %d to %d", state.Attempts, transition.Attempts)
			}
			if transition.MergeAttempts != state.MergeAttempts {
				t.Fatalf("merge attempts changed from %d to %d", state.MergeAttempts, transition.MergeAttempts)
			}
		})
	}
}

func TestUnexpectedVerdictReturnsError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		state  fsm.TaskState
		result model.StepResult
	}{
		{
			name:   "testing unexpected verdict",
			state:  fsm.TaskState{State: fsm.StateTesting, Role: model.RoleCoder, Attempts: 1, MaxAttempts: 3, MaxMergeAttempts: 2},
			result: model.StepResult{Role: model.RoleTester, Verdict: "UNKNOWN"},
		},
		{
			name:   "security review unexpected verdict",
			state:  fsm.TaskState{State: fsm.StateSecurityReview, Role: model.RoleCoder, Attempts: 1, MaxAttempts: 3, MaxMergeAttempts: 2},
			result: model.StepResult{Role: model.RoleSecurityReviewer, Verdict: "UNKNOWN"},
		},
		{
			name:   "code review unexpected verdict",
			state:  fsm.TaskState{State: fsm.StateCodeReview, Role: model.RoleCoder, Attempts: 1, MaxAttempts: 3, MaxMergeAttempts: 2},
			result: model.StepResult{Role: model.RoleReviewer, Verdict: "UNKNOWN"},
		},
		{
			name:   "merge unexpected verdict",
			state:  fsm.TaskState{State: fsm.StateMerging, Role: model.RoleCoder, MergeAttempts: 1, MaxAttempts: 3, MaxMergeAttempts: 2},
			result: model.StepResult{Verdict: "UNKNOWN"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			transition := fsm.Next(tc.state, tc.result)
			if transition.Err == nil {
				t.Fatalf("expected error for verdict %q", tc.result.Verdict)
			}
			if transition.To != tc.state.State {
				t.Fatalf("got state %s, want unchanged %s", transition.To, tc.state.State)
			}
			if transition.Attempts != tc.state.Attempts {
				t.Fatalf("attempts changed from %d to %d", tc.state.Attempts, transition.Attempts)
			}
			if transition.MergeAttempts != tc.state.MergeAttempts {
				t.Fatalf("merge attempts changed from %d to %d", tc.state.MergeAttempts, transition.MergeAttempts)
			}
		})
	}
}
