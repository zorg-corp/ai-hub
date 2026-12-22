package plan

import (
	"errors"
	"fmt"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

const DefaultMaxIterations = 10

var (
	ErrInvalidRef        = errors.New("plan: invalid statement reference")
	ErrInvalidConfig     = errors.New("plan: invalid plan configuration")
	ErrInvalidState      = errors.New("plan: invalid plan state")
	ErrInvalidTransition = errors.New("plan: invalid plan transition")
	ErrInvalidEvent      = errors.New("plan: invalid plan event")
)

type State string

const (
	StateNew              State = "New"
	StateDrafting         State = "Drafting"
	StateAwaitingFeedback State = "AwaitingFeedback"
	StateSlicing          State = "Slicing"
	StateReadyToRun       State = "ReadyToRun"
	StateBlocked          State = "Blocked"
)

func (state State) Validate() error {
	switch state {
	case StateNew,
		StateDrafting,
		StateAwaitingFeedback,
		StateSlicing,
		StateReadyToRun,
		StateBlocked:
		return nil
	default:
		return fmt.Errorf("%w: unknown state %q", ErrInvalidState, string(state))
	}
}

type EventKind string

const (
	EventStatementSubmitted EventKind = model.PlanEventStatementSubmitted
	EventPlanReady          EventKind = model.PlanEventPlanReady
	EventPlanFeedback       EventKind = model.PlanEventPlanFeedback
	EventPlanApproved       EventKind = model.PlanEventPlanApproved
	EventTasksSliced        EventKind = model.PlanEventTasksSliced
	EventAgentFailed        EventKind = "agent.failed"
	EventBlock              EventKind = "block"
)

type Ref struct {
	Sprint    model.SprintID
	Statement model.TaskID
}

func (ref Ref) Validate() error {
	if err := ref.Sprint.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidRef, err)
	}
	if err := ref.Statement.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidRef, err)
	}
	return nil
}

type Event struct {
	Kind         EventKind
	PlanPath     string
	SessionID    string
	Questions    []model.Question
	Feedback     *Feedback
	FeedbackPath string
	TaskIDs      []model.TaskID
	Reason       string
}

type PlanState struct {
	Ref                 Ref
	State               State
	SessionID           string
	PlanPath            string
	Questions           []model.Question
	TaskIDs             []model.TaskID
	FeedbackIDs         []string
	PendingFeedback     *Feedback
	PendingFeedbackPath string
	ApprovalRecorded    bool
	Iterations          int
	MaxIterations       int
	Reason              string
}

func New(ref Ref, maxIterations int) (PlanState, error) {
	if err := ref.Validate(); err != nil {
		return PlanState{}, err
	}
	if maxIterations < 0 {
		return PlanState{}, fmt.Errorf("%w: max iterations must not be negative, got %d", ErrInvalidConfig, maxIterations)
	}
	if maxIterations == 0 {
		maxIterations = DefaultMaxIterations
	}
	return PlanState{
		Ref:           ref,
		State:         StateNew,
		MaxIterations: maxIterations,
	}, nil
}

func (state PlanState) Apply(event Event) (PlanState, error) {
	if err := state.validate(); err != nil {
		return state, err
	}
	switch event.Kind {
	case EventStatementSubmitted:
		return state.statementSubmitted()
	case EventPlanReady:
		return state.planReady(event)
	case EventPlanFeedback:
		return state.planFeedback(event)
	case EventPlanApproved:
		return state.planApproved(event)
	case EventTasksSliced:
		return state.tasksSliced(event)
	case EventAgentFailed:
		return state.agentFailed(event)
	case EventBlock:
		return state.block(event)
	default:
		return state, fmt.Errorf("%w: unsupported kind %q", ErrInvalidEvent, event.Kind)
	}
}

func (state PlanState) validate() error {
	if err := state.Ref.Validate(); err != nil {
		return err
	}
	if err := state.State.Validate(); err != nil {
		return err
	}
	if state.Iterations < 0 {
		return fmt.Errorf("%w: iterations must not be negative, got %d", ErrInvalidState, state.Iterations)
	}
	if state.MaxIterations < 1 {
		return fmt.Errorf("%w: max iterations must be at least 1, got %d", ErrInvalidState, state.MaxIterations)
	}
	return nil
}

func (state PlanState) statementSubmitted() (PlanState, error) {
	if state.State != StateNew {
		return state, nil
	}
	next := state
	next.State = StateDrafting
	return next, nil
}

func (state PlanState) planReady(event Event) (PlanState, error) {
	if state.State != StateDrafting {
		return state, fmt.Errorf("%w: plan.ready from state %s", ErrInvalidTransition, state.State)
	}
	if event.PlanPath == "" {
		return state, fmt.Errorf("%w: plan.ready without plan path", ErrInvalidEvent)
	}
	if err := validateQuestions(event.Questions); err != nil {
		return state, err
	}
	next := state
	next.State = StateAwaitingFeedback
	next.PlanPath = event.PlanPath
	next.SessionID = event.SessionID
	next.Questions = append([]model.Question(nil), event.Questions...)
	next.PendingFeedback = nil
	next.PendingFeedbackPath = ""
	return next, nil
}

func (state PlanState) planFeedback(event Event) (PlanState, error) {
	if state.State != StateAwaitingFeedback {
		return state, fmt.Errorf("%w: plan.feedback from state %s", ErrInvalidTransition, state.State)
	}
	if event.Feedback == nil {
		return state, fmt.Errorf("%w: empty feedback", ErrInvalidFeedback)
	}
	if state.hasFeedback(event.Feedback.ID) {
		return state, nil
	}
	if err := event.Feedback.Validate(state.Ref, state.Questions); err != nil {
		return state, err
	}
	next := state
	next.FeedbackIDs = append(append([]string(nil), state.FeedbackIDs...), event.Feedback.ID)
	next.Iterations = state.Iterations + 1
	stored := *event.Feedback
	next.PendingFeedback = &stored
	next.PendingFeedbackPath = event.FeedbackPath
	if event.PlanPath != "" {
		next.PlanPath = event.PlanPath
	}
	if event.SessionID != "" {
		next.SessionID = event.SessionID
	}
	if next.Iterations > state.MaxIterations {
		next.State = StateBlocked
		next.Reason = "feedback iterations limit exceeded"
		return next, nil
	}
	if event.Feedback.Approved {
		next.State = StateSlicing
		return next, nil
	}
	next.State = StateDrafting
	return next, nil
}

func (state PlanState) planApproved(event Event) (PlanState, error) {
	switch state.State {
	case StateReadyToRun:
		return state, nil
	case StateSlicing:
		next := state
		next.ApprovalRecorded = true
		return next, nil
	case StateAwaitingFeedback:
		next := state
		next.State = StateSlicing
		next.ApprovalRecorded = true
		if event.PlanPath != "" {
			next.PlanPath = event.PlanPath
		}
		if event.SessionID != "" {
			next.SessionID = event.SessionID
		}
		return next, nil
	default:
		return state, fmt.Errorf("%w: plan.approved from state %s", ErrInvalidTransition, state.State)
	}
}

func (state PlanState) tasksSliced(event Event) (PlanState, error) {
	if len(event.TaskIDs) == 0 {
		return state, fmt.Errorf("%w: tasks.sliced without task ids", ErrInvalidEvent)
	}
	if err := validateTaskIDs(event.TaskIDs); err != nil {
		return state, err
	}
	switch state.State {
	case StateReadyToRun:
		return state, nil
	case StateSlicing:
		next := state
		next.State = StateReadyToRun
		next.TaskIDs = append([]model.TaskID(nil), event.TaskIDs...)
		next.PendingFeedback = nil
		next.PendingFeedbackPath = ""
		if event.PlanPath != "" {
			next.PlanPath = event.PlanPath
		}
		if event.SessionID != "" {
			next.SessionID = event.SessionID
		}
		return next, nil
	default:
		return state, fmt.Errorf("%w: tasks.sliced from state %s", ErrInvalidTransition, state.State)
	}
}

func (state PlanState) agentFailed(event Event) (PlanState, error) {
	switch state.State {
	case StateDrafting, StateSlicing:
		next := state
		next.State = StateBlocked
		next.Reason = event.Reason
		if next.Reason == "" {
			next.Reason = "agent failed"
		}
		return next, nil
	default:
		return state, fmt.Errorf("%w: agent failure from state %s", ErrInvalidTransition, state.State)
	}
}

func (state PlanState) block(event Event) (PlanState, error) {
	if state.State == StateBlocked {
		return state, nil
	}
	next := state
	next.State = StateBlocked
	next.Reason = event.Reason
	if next.Reason == "" {
		next.Reason = "plan blocked"
	}
	return next, nil
}

func (state PlanState) hasFeedback(id string) bool {
	for _, existing := range state.FeedbackIDs {
		if existing == id {
			return true
		}
	}
	return false
}

func validateQuestions(questions []model.Question) error {
	seen := make(map[string]struct{}, len(questions))
	for _, question := range questions {
		if question.ID == "" {
			return fmt.Errorf("%w: question without id", ErrInvalidEvent)
		}
		if question.Text == "" {
			return fmt.Errorf("%w: question %q without text", ErrInvalidEvent, question.ID)
		}
		if _, ok := seen[question.ID]; ok {
			return fmt.Errorf("%w: duplicate question %q", ErrInvalidEvent, question.ID)
		}
		seen[question.ID] = struct{}{}
	}
	return nil
}

func validateTaskIDs(taskIDs []model.TaskID) error {
	seen := make(map[model.TaskID]struct{}, len(taskIDs))
	for _, taskID := range taskIDs {
		if err := taskID.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidEvent, err)
		}
		if _, ok := seen[taskID]; ok {
			return fmt.Errorf("%w: duplicate task id %s", ErrInvalidEvent, taskID)
		}
		seen[taskID] = struct{}{}
	}
	return nil
}
