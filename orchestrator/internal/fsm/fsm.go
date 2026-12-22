package fsm

import (
	"fmt"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type State string

const (
	StateNew            State = "New"
	StateCoding         State = "Coding"
	StateTesting        State = "Testing"
	StateSecurityReview State = "SecurityReview"
	StateCodeReview     State = "CodeReview"
	StateMerging        State = "Merging"
	StateDone           State = "Done"
	StateBlocked        State = "Blocked"
	StateRework         State = "Rework"
)

const (
	VerdictPass              = "PASS"
	VerdictFail              = "FAIL"
	VerdictApproved          = "APPROVED"
	VerdictChangesRequested  = "CHANGES_REQUESTED"
	VerdictBlocked           = "BLOCKED"
	VerdictMergeSuccess      = "SUCCESS"
	VerdictMergeConflict     = "CONFLICT"
	VerdictMergeChecksFailed = "CHECKS_FAILED"
)

type TaskState struct {
	State            State
	Role             model.Role
	Attempts         int
	MaxAttempts      int
	MergeAttempts    int
	MaxMergeAttempts int
}

type Transition struct {
	From          State
	To            State
	Attempts      int
	MergeAttempts int
	Err           error
}

func (state State) Validate() error {
	switch state {
	case StateNew,
		StateCoding,
		StateTesting,
		StateSecurityReview,
		StateCodeReview,
		StateMerging,
		StateDone,
		StateBlocked,
		StateRework:
		return nil
	default:
		return fmt.Errorf("fsm: invalid state %q", string(state))
	}
}

func Next(state TaskState, result model.StepResult) Transition {
	if err := state.validate(); err != nil {
		return failure(state, err)
	}
	switch state.State {
	case StateNew:
		return fromNew(state)
	case StateCoding, StateRework:
		return fromCoding(state, result)
	case StateTesting:
		return fromTesting(state, result)
	case StateSecurityReview:
		return fromSecurityReview(state, result)
	case StateCodeReview:
		return fromCodeReview(state, result)
	case StateMerging:
		return fromMerging(state, result)
	case StateDone, StateBlocked:
		return failure(state, fmt.Errorf("fsm: no transition from terminal state %s", state.State))
	default:
		return failure(state, fmt.Errorf("fsm: no transition from state %s", state.State))
	}
}

func (state TaskState) validate() error {
	if err := state.State.Validate(); err != nil {
		return err
	}
	if err := state.Role.Validate(); err != nil {
		return fmt.Errorf("fsm: invalid role: %w", err)
	}
	if state.Attempts < 0 {
		return fmt.Errorf("fsm: attempts must not be negative, got %d", state.Attempts)
	}
	if state.MaxAttempts < 1 {
		return fmt.Errorf("fsm: max attempts must be at least 1, got %d", state.MaxAttempts)
	}
	if state.MergeAttempts < 0 {
		return fmt.Errorf("fsm: merge attempts must not be negative, got %d", state.MergeAttempts)
	}
	if state.MaxMergeAttempts < 1 {
		return fmt.Errorf("fsm: max merge attempts must be at least 1, got %d", state.MaxMergeAttempts)
	}
	return nil
}

func fromNew(state TaskState) Transition {
	switch state.Role {
	case model.RoleCoder:
		return advance(state, StateCoding)
	case model.RoleTester:
		return advance(state, StateTesting)
	default:
		return failure(state, fmt.Errorf("fsm: task role %s cannot start pipeline", state.Role))
	}
}

func fromCoding(state TaskState, result model.StepResult) Transition {
	if result.Role != model.RoleCoder {
		return failure(state, fmt.Errorf("fsm: coding step returned role %s", result.Role))
	}
	if result.Status == model.StatusBlocked {
		return advance(state, StateBlocked)
	}
	return advance(state, StateTesting)
}

func fromTesting(state TaskState, result model.StepResult) Transition {
	if result.Role != model.RoleTester {
		return failure(state, fmt.Errorf("fsm: testing step returned role %s", result.Role))
	}
	if blocked(result) {
		return advance(state, StateBlocked)
	}
	switch result.Verdict {
	case VerdictPass:
		return advance(state, StateSecurityReview)
	case VerdictFail:
		return retry(state)
	default:
		return failure(state, fmt.Errorf("fsm: unexpected testing verdict %q", result.Verdict))
	}
}

func fromSecurityReview(state TaskState, result model.StepResult) Transition {
	if result.Role != model.RoleSecurityReviewer {
		return failure(state, fmt.Errorf("fsm: security review step returned role %s", result.Role))
	}
	if blocked(result) {
		return advance(state, StateBlocked)
	}
	switch result.Verdict {
	case VerdictApproved:
		return advance(state, StateCodeReview)
	case VerdictChangesRequested:
		return retry(state)
	default:
		return failure(state, fmt.Errorf("fsm: unexpected security review verdict %q", result.Verdict))
	}
}

func fromCodeReview(state TaskState, result model.StepResult) Transition {
	if result.Role != model.RoleReviewer {
		return failure(state, fmt.Errorf("fsm: code review step returned role %s", result.Role))
	}
	if blocked(result) {
		return advance(state, StateBlocked)
	}
	switch result.Verdict {
	case VerdictApproved:
		return advance(state, StateMerging)
	case VerdictChangesRequested:
		return retry(state)
	default:
		return failure(state, fmt.Errorf("fsm: unexpected code review verdict %q", result.Verdict))
	}
}

func fromMerging(state TaskState, result model.StepResult) Transition {
	switch result.Verdict {
	case VerdictMergeSuccess:
		return advance(state, StateDone)
	case VerdictMergeConflict, VerdictMergeChecksFailed:
		return retryMerge(state)
	default:
		return failure(state, fmt.Errorf("fsm: unexpected merge verdict %q", result.Verdict))
	}
}

func retry(state TaskState) Transition {
	attempts := state.Attempts + 1
	if attempts >= state.MaxAttempts {
		return Transition{
			From:          state.State,
			To:            StateBlocked,
			Attempts:      attempts,
			MergeAttempts: state.MergeAttempts,
		}
	}
	return Transition{
		From:          state.State,
		To:            StateCoding,
		Attempts:      attempts,
		MergeAttempts: state.MergeAttempts,
	}
}

func retryMerge(state TaskState) Transition {
	mergeAttempts := state.MergeAttempts + 1
	if mergeAttempts >= state.MaxMergeAttempts {
		return Transition{
			From:          state.State,
			To:            StateBlocked,
			Attempts:      state.Attempts,
			MergeAttempts: mergeAttempts,
		}
	}
	return Transition{
		From:          state.State,
		To:            StateRework,
		Attempts:      state.Attempts,
		MergeAttempts: mergeAttempts,
	}
}

func blocked(result model.StepResult) bool {
	return result.Status == model.StatusBlocked || result.Verdict == VerdictBlocked
}

func advance(state TaskState, to State) Transition {
	return Transition{
		From:          state.State,
		To:            to,
		Attempts:      state.Attempts,
		MergeAttempts: state.MergeAttempts,
	}
}

func failure(state TaskState, err error) Transition {
	return Transition{
		From:          state.State,
		To:            state.State,
		Attempts:      state.Attempts,
		MergeAttempts: state.MergeAttempts,
		Err:           err,
	}
}
