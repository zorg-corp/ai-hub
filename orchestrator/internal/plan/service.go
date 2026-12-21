package plan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

var (
	ErrInvalidAgentResult = errors.New("plan: invalid agent result")
	ErrResumeUnavailable  = errors.New("plan: session unavailable")
	ErrBlocked            = errors.New("plan: blocked")
)

type ServiceConfig struct {
	MaxIterations int
}

type Outcome struct {
	Ref       Ref
	State     State
	PlanPath  string
	SessionID string
	Questions []model.Question
	TaskIDs   []model.TaskID
	Reason    string
}

type Service struct {
	source        TaskSource
	events        EventLog
	agent         Agent
	maxIterations int

	locksMu sync.Mutex
	locks   map[string]*sync.Mutex
}

func NewService(source TaskSource, events EventLog, agent Agent, config ServiceConfig) (*Service, error) {
	if source == nil {
		return nil, fmt.Errorf("%w: nil task source", ErrInvalidConfig)
	}
	if events == nil {
		return nil, fmt.Errorf("%w: nil event log", ErrInvalidConfig)
	}
	if agent == nil {
		return nil, fmt.Errorf("%w: nil agent", ErrInvalidConfig)
	}
	if config.MaxIterations < 0 {
		return nil, fmt.Errorf("%w: max iterations must not be negative, got %d", ErrInvalidConfig, config.MaxIterations)
	}
	maxIterations := config.MaxIterations
	if maxIterations == 0 {
		maxIterations = DefaultMaxIterations
	}
	return &Service{
		source:        source,
		events:        events,
		agent:         agent,
		maxIterations: maxIterations,
		locks:         make(map[string]*sync.Mutex),
	}, nil
}

func (service *Service) State(ctx context.Context, ref Ref) (PlanState, error) {
	if ctx == nil {
		return PlanState{}, errors.New("plan: nil context")
	}
	if err := ref.Validate(); err != nil {
		return PlanState{}, err
	}
	events, err := service.events.Replay(ctx)
	if err != nil {
		return PlanState{}, fmt.Errorf("plan: replay events: %w", err)
	}
	return Recover(events, ref, service.maxIterations)
}

func (service *Service) Process(ctx context.Context, sprint model.SprintID) ([]Outcome, error) {
	if ctx == nil {
		return nil, errors.New("plan: nil context")
	}
	if err := sprint.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRef, err)
	}
	commands, err := service.source.Pending(ctx, sprint)
	if err != nil {
		return nil, fmt.Errorf("plan: read pending commands: %w", err)
	}
	outcomes := make([]Outcome, 0, len(commands))
	for _, command := range commands {
		if err := ctx.Err(); err != nil {
			return outcomes, fmt.Errorf("plan: process: %w", err)
		}
		outcome, err := service.Advance(ctx, command)
		if err != nil {
			return outcomes, err
		}
		outcomes = append(outcomes, outcome)
	}
	return outcomes, nil
}

func (service *Service) Advance(ctx context.Context, command Command) (Outcome, error) {
	if ctx == nil {
		return Outcome{}, errors.New("plan: nil context")
	}
	if err := command.Validate(); err != nil {
		return Outcome{}, err
	}
	ref := Ref{Sprint: command.Sprint, Statement: command.Statement}
	lock := service.lockFor(ref)
	lock.Lock()
	defer lock.Unlock()

	state, err := service.State(ctx, ref)
	if err != nil {
		return Outcome{}, err
	}
	switch command.Kind {
	case CommandStatement:
		state, err = service.advanceStatement(ctx, command, state)
	case CommandFeedback:
		state, err = service.advanceFeedback(ctx, command, state)
	default:
		return outcome(state), fmt.Errorf("%w: unsupported kind %q", ErrInvalidCommand, command.Kind)
	}
	return outcome(state), err
}

func (service *Service) advanceStatement(ctx context.Context, command Command, state PlanState) (PlanState, error) {
	switch state.State {
	case StateDrafting:
		return service.draft(ctx, command, state, state.PendingFeedback, state.PendingFeedbackPath)
	case StateSlicing:
		return service.resumeSlice(ctx, command, state)
	case StateNew:
		payload := map[string]any{
			"statement":      string(command.Statement),
			"statement_path": command.Path,
		}
		if err := service.emit(ctx, command.Sprint, EventStatementSubmitted, payload); err != nil {
			return state, err
		}
		next, err := state.Apply(Event{Kind: EventStatementSubmitted})
		if err != nil {
			return state, err
		}
		return service.draft(ctx, command, next, nil, "")
	default:
		return state, nil
	}
}

func (service *Service) advanceFeedback(ctx context.Context, command Command, state PlanState) (PlanState, error) {
	feedback := command.Feedback
	if state.hasFeedback(feedback.ID) {
		switch state.State {
		case StateDrafting:
			return service.draft(ctx, command, state, state.PendingFeedback, state.PendingFeedbackPath)
		case StateSlicing:
			if state.PendingFeedback != nil && state.PendingFeedback.Approved {
				return service.resumeSlice(ctx, command, state)
			}
		}
		return state, nil
	}
	if state.State != StateAwaitingFeedback {
		return state, fmt.Errorf("%w: plan.feedback from state %s", ErrInvalidTransition, state.State)
	}
	if err := feedback.Validate(state.Ref, state.Questions); err != nil {
		return state, err
	}
	payload := map[string]any{
		"statement":     string(command.Statement),
		"plan_path":     state.PlanPath,
		"session_id":    state.SessionID,
		"iteration":     state.Iterations + 1,
		"feedback_id":   feedback.ID,
		"feedback_path": command.Path,
		"answers":       feedback.Answers,
		"prompt":        feedback.Prompt,
		"approved":      feedback.Approved,
	}
	if err := service.emit(ctx, command.Sprint, EventPlanFeedback, payload); err != nil {
		return state, err
	}
	next, err := state.Apply(Event{
		Kind:         EventPlanFeedback,
		PlanPath:     state.PlanPath,
		SessionID:    state.SessionID,
		Feedback:     feedback,
		FeedbackPath: command.Path,
	})
	if err != nil {
		return state, err
	}
	if next.State == StateBlocked {
		return next, fmt.Errorf("%w: %s", ErrBlocked, next.Reason)
	}
	if !feedback.Approved {
		return service.draft(ctx, command, next, feedback, command.Path)
	}
	return service.resumeSlice(ctx, command, next)
}

func (service *Service) resumeSlice(ctx context.Context, command Command, state PlanState) (PlanState, error) {
	feedback := state.PendingFeedback
	if feedback == nil || !feedback.Approved {
		return state, fmt.Errorf("%w: slicing without approved feedback", ErrInvalidState)
	}
	current := state
	if !state.ApprovalRecorded {
		approvedPayload := map[string]any{
			"statement":  string(command.Statement),
			"plan_path":  state.PlanPath,
			"session_id": state.SessionID,
			"iteration":  state.Iterations + 1,
			"prompt":     feedback.Prompt,
		}
		if err := service.emit(ctx, command.Sprint, EventPlanApproved, approvedPayload); err != nil {
			return state, err
		}
		applied, err := state.Apply(Event{Kind: EventPlanApproved, PlanPath: state.PlanPath, SessionID: state.SessionID})
		if err != nil {
			return state, err
		}
		current = applied
	}
	return service.slice(ctx, command, current, feedback, state.PendingFeedbackPath)
}

func (service *Service) draft(ctx context.Context, command Command, state PlanState, feedback *Feedback, feedbackPath string) (PlanState, error) {
	result, fallback, err := service.runAgent(ctx, AgentRequest{
		Sprint:       command.Sprint,
		Statement:    command.Statement,
		SessionID:    state.SessionID,
		Feedback:     feedback,
		FeedbackPath: feedbackPath,
	})
	if err != nil {
		return service.block(state, err)
	}
	if result.Status == model.PlanStatusBlocked {
		return service.blockReason(state, result.Reason)
	}
	if result.Status != model.PlanStatusAwaitingApproval {
		return service.block(state, fmt.Errorf("%w: status %s in draft mode", ErrInvalidAgentResult, result.Status))
	}
	if err := validateDraftResult(result); err != nil {
		return service.block(state, err)
	}
	sessionID := result.SessionID
	if sessionID == "" {
		sessionID = state.SessionID
	}
	payload := map[string]any{
		"statement":  string(command.Statement),
		"plan_path":  result.PlanPath,
		"session_id": sessionID,
		"iteration":  state.Iterations + 1,
		"questions":  result.Questions,
	}
	if fallback {
		payload["resume_fallback"] = true
	}
	if err := service.emit(ctx, command.Sprint, EventPlanReady, payload); err != nil {
		return state, err
	}
	return state.Apply(Event{
		Kind:      EventPlanReady,
		PlanPath:  result.PlanPath,
		SessionID: sessionID,
		Questions: result.Questions,
	})
}

func (service *Service) slice(ctx context.Context, command Command, state PlanState, feedback *Feedback, feedbackPath string) (PlanState, error) {
	result, fallback, err := service.runAgent(ctx, AgentRequest{
		Sprint:       command.Sprint,
		Statement:    command.Statement,
		SessionID:    state.SessionID,
		Approved:     true,
		Feedback:     feedback,
		FeedbackPath: feedbackPath,
	})
	if err != nil {
		return service.block(state, err)
	}
	if result.Status == model.PlanStatusBlocked {
		return service.blockReason(state, result.Reason)
	}
	if result.Status != model.PlanStatusSliced {
		return service.block(state, fmt.Errorf("%w: status %s in approved mode", ErrInvalidAgentResult, result.Status))
	}
	if err := validateSlicedResult(result); err != nil {
		return service.block(state, err)
	}
	sessionID := result.SessionID
	if sessionID == "" {
		sessionID = state.SessionID
	}
	payload := map[string]any{
		"statement":  string(command.Statement),
		"plan_path":  result.PlanPath,
		"session_id": sessionID,
		"task_ids":   result.TaskIDs,
	}
	if result.ADRPath != "" {
		payload["adr_path"] = result.ADRPath
	}
	if fallback {
		payload["resume_fallback"] = true
	}
	if err := service.emit(ctx, command.Sprint, EventTasksSliced, payload); err != nil {
		return state, err
	}
	return state.Apply(Event{
		Kind:      EventTasksSliced,
		PlanPath:  result.PlanPath,
		SessionID: sessionID,
		TaskIDs:   result.TaskIDs,
	})
}

func (service *Service) runAgent(ctx context.Context, request AgentRequest) (AgentResult, bool, error) {
	result, err := service.agent.Run(ctx, request)
	if err == nil {
		return result, false, nil
	}
	if request.SessionID == "" || ctx.Err() != nil || !errors.Is(err, ErrResumeUnavailable) {
		return result, false, err
	}
	request.SessionID = ""
	retried, retryErr := service.agent.Run(ctx, request)
	if retryErr != nil {
		return retried, false, retryErr
	}
	return retried, true, nil
}

func (service *Service) block(state PlanState, err error) (PlanState, error) {
	reason := err.Error()
	next, applyErr := state.Apply(Event{Kind: EventAgentFailed, Reason: reason})
	blocked := fmt.Errorf("%w: %v", ErrBlocked, err)
	if applyErr != nil {
		return state, errors.Join(blocked, applyErr)
	}
	return next, blocked
}

func (service *Service) blockReason(state PlanState, reason string) (PlanState, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "agent blocked"
	}
	next, err := state.Apply(Event{Kind: EventBlock, Reason: reason})
	if err != nil {
		return state, err
	}
	return next, fmt.Errorf("%w: %s", ErrBlocked, reason)
}

func (service *Service) emit(ctx context.Context, sprint model.SprintID, kind EventKind, payload map[string]any) error {
	event := model.Event{
		Event:    string(kind),
		SprintID: sprint,
		Payload:  payload,
	}
	if err := service.events.Emit(ctx, event); err != nil {
		return fmt.Errorf("plan: emit %s: %w", kind, err)
	}
	return nil
}

func (service *Service) lockFor(ref Ref) *sync.Mutex {
	key := string(ref.Sprint) + "/" + string(ref.Statement)
	service.locksMu.Lock()
	defer service.locksMu.Unlock()
	lock, ok := service.locks[key]
	if !ok {
		lock = &sync.Mutex{}
		service.locks[key] = lock
	}
	return lock
}

func validateDraftResult(result AgentResult) error {
	if strings.TrimSpace(result.PlanPath) == "" {
		return fmt.Errorf("%w: missing plan path", ErrInvalidAgentResult)
	}
	return validateQuestions(result.Questions)
}

func validateSlicedResult(result AgentResult) error {
	if strings.TrimSpace(result.PlanPath) == "" {
		return fmt.Errorf("%w: missing plan path", ErrInvalidAgentResult)
	}
	if len(result.TaskIDs) == 0 {
		return fmt.Errorf("%w: sliced without task ids", ErrInvalidAgentResult)
	}
	return validateTaskIDs(result.TaskIDs)
}

func outcome(state PlanState) Outcome {
	return Outcome{
		Ref:       state.Ref,
		State:     state.State,
		PlanPath:  state.PlanPath,
		SessionID: state.SessionID,
		Questions: append([]model.Question(nil), state.Questions...),
		TaskIDs:   append([]model.TaskID(nil), state.TaskIDs...),
		Reason:    state.Reason,
	}
}
