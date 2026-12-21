package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/scheduler"
)

const (
	EventStepStarted   = "step.started"
	EventStepFinished  = "step.finished"
	EventMergeStarted  = "merge.started"
	EventMergeFinished = "merge.finished"
	EventTaskBlocked   = "task.blocked"

	PayloadAttempts      = "attempts"
	PayloadMergeAttempts = "merge_attempts"
	PayloadVerdict       = "verdict"
	PayloadReason        = "reason"
	PayloadExitCode      = "exit_code"
	PayloadStderr        = "stderr"

	maxStderrBytes = 4096
)

var (
	ErrInvalidConfig = errors.New("engine: invalid configuration")
	ErrInvalidResult = errors.New("engine: invalid step result")
	ErrIncomplete    = errors.New("engine: sprint incomplete")
)

type Config struct {
	Sprint           model.SprintID
	MaxWorkers       int
	MaxAttempts      int
	MaxMergeAttempts int
}

type Dependencies struct {
	Source  TaskSource
	State   TaskState
	Events  EventLog
	Agent   Agent
	Sandbox Sandbox
	Merger  Merger
}

type Failure struct {
	TaskID model.TaskID
	Reason string
}

type Result struct {
	Sprint      model.SprintID
	Completed   []model.TaskID
	Blocked     []model.TaskID
	Unreachable []model.TaskID
	Failures    []Failure
}

func (result Result) OK() bool {
	return len(result.Blocked) == 0 && len(result.Unreachable) == 0 && len(result.Failures) == 0
}

func (result Result) Err() error {
	if result.OK() {
		return nil
	}
	parts := make([]string, 0, 3)
	if len(result.Blocked) > 0 {
		parts = append(parts, "blocked ["+joinTaskIDs(result.Blocked)+"]")
	}
	if len(result.Unreachable) > 0 {
		parts = append(parts, "unreachable ["+joinTaskIDs(result.Unreachable)+"]")
	}
	if len(result.Failures) > 0 {
		values := make([]string, 0, len(result.Failures))
		for _, failure := range result.Failures {
			values = append(values, fmt.Sprintf("%s: %s", failure.TaskID, failure.Reason))
		}
		parts = append(parts, "failures ["+strings.Join(values, "; ")+"]")
	}
	return fmt.Errorf("%w: %s", ErrIncomplete, strings.Join(parts, ", "))
}

type taskProgress struct {
	Attempts      int
	MergeAttempts int
	Open          int
	FinishedSteps int
	LastStepRole  model.Role
	LastVerdict   string
}

type stepDiagnostics struct {
	ExitCode int
	Stderr   string
}

type Engine struct {
	config Config
	deps   Dependencies

	locksMu sync.Mutex
	locks   map[model.TaskID]*sync.Mutex

	progressMu sync.Mutex
	progress   map[model.TaskID]*taskProgress

	reasonsMu sync.Mutex
	reasons   map[model.TaskID]string

	workspacesMu sync.Mutex
	workspaces   map[model.TaskID]Workspace
}

func New(config Config, deps Dependencies) (*Engine, error) {
	if err := config.Sprint.Validate(); err != nil {
		return nil, fmt.Errorf("%w: sprint: %v", ErrInvalidConfig, err)
	}
	if config.MaxWorkers < 1 {
		return nil, fmt.Errorf("%w: max workers must be at least 1, got %d", ErrInvalidConfig, config.MaxWorkers)
	}
	if config.MaxAttempts < 1 {
		return nil, fmt.Errorf("%w: max attempts must be at least 1, got %d", ErrInvalidConfig, config.MaxAttempts)
	}
	if config.MaxMergeAttempts < 1 {
		return nil, fmt.Errorf("%w: max merge attempts must be at least 1, got %d", ErrInvalidConfig, config.MaxMergeAttempts)
	}
	switch {
	case deps.Source == nil:
		return nil, fmt.Errorf("%w: nil task source", ErrInvalidConfig)
	case deps.State == nil:
		return nil, fmt.Errorf("%w: nil task state", ErrInvalidConfig)
	case deps.Events == nil:
		return nil, fmt.Errorf("%w: nil event log", ErrInvalidConfig)
	case deps.Agent == nil:
		return nil, fmt.Errorf("%w: nil agent", ErrInvalidConfig)
	case deps.Sandbox == nil:
		return nil, fmt.Errorf("%w: nil sandbox", ErrInvalidConfig)
	case deps.Merger == nil:
		return nil, fmt.Errorf("%w: nil merger", ErrInvalidConfig)
	}
	return &Engine{
		config:     config,
		deps:       deps,
		locks:      make(map[model.TaskID]*sync.Mutex),
		progress:   make(map[model.TaskID]*taskProgress),
		reasons:    make(map[model.TaskID]string),
		workspaces: make(map[model.TaskID]Workspace),
	}, nil
}

func (engine *Engine) Run(ctx context.Context) (Result, error) {
	if ctx == nil {
		return Result{}, fmt.Errorf("%w: nil context", ErrInvalidConfig)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("engine: run: %w", err)
	}
	replayed, err := engine.deps.Events.Replay(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("engine: replay events: %w", err)
	}
	engine.reset(replayed.Events)
	tasks, err := engine.deps.Source.Tasks(ctx, engine.config.Sprint)
	if err != nil {
		return Result{}, fmt.Errorf("engine: read tasks: %w", err)
	}
	recovered, err := engine.recover(ctx, tasks)
	if err != nil {
		return Result{}, err
	}
	runner, err := scheduler.New(staticSource{tasks: recovered}, engine.deps.Events, engine.step, engine.config.MaxWorkers)
	if err != nil {
		return Result{}, fmt.Errorf("engine: create scheduler: %w", err)
	}
	scheduled, runErr := runner.Run(ctx, engine.config.Sprint)
	if runErr != nil && !errors.Is(runErr, scheduler.ErrIncomplete) {
		return Result{}, runErr
	}
	result := engine.result(scheduled)
	return result, result.Err()
}

func (engine *Engine) reset(events []model.Event) {
	engine.progressMu.Lock()
	engine.progress = make(map[model.TaskID]*taskProgress)
	engine.progressMu.Unlock()

	engine.reasonsMu.Lock()
	engine.reasons = make(map[model.TaskID]string)
	engine.reasonsMu.Unlock()

	engine.workspacesMu.Lock()
	engine.workspaces = make(map[model.TaskID]Workspace)
	engine.workspacesMu.Unlock()

	engine.progressMu.Lock()
	defer engine.progressMu.Unlock()
	for _, event := range events {
		if event.SprintID != engine.config.Sprint {
			continue
		}
		if model.IsPlanEvent(event.Event) {
			continue
		}
		if err := event.TaskID.Validate(); err != nil {
			continue
		}
		progress, ok := engine.progress[event.TaskID]
		if !ok {
			progress = &taskProgress{}
			engine.progress[event.TaskID] = progress
		}
		if attempts, ok := payloadInt(event.Payload, PayloadAttempts); ok {
			progress.Attempts = attempts
		}
		if mergeAttempts, ok := payloadInt(event.Payload, PayloadMergeAttempts); ok {
			progress.MergeAttempts = mergeAttempts
		}
		switch event.Event {
		case EventStepStarted, EventMergeStarted, scheduler.EventTaskStarted:
			progress.Open++
		case EventStepFinished:
			if progress.Open > 0 {
				progress.Open--
			}
			progress.FinishedSteps++
			progress.LastStepRole = event.Role
			progress.LastVerdict = payloadString(event.Payload, PayloadVerdict)
		case EventMergeFinished:
			if progress.Open > 0 {
				progress.Open--
			}
			progress.FinishedSteps++
			switch payloadString(event.Payload, PayloadVerdict) {
			case fsm.VerdictMergeConflict, fsm.VerdictMergeChecksFailed:
				progress.LastStepRole = ""
				progress.LastVerdict = ""
			}
		case scheduler.EventTaskFinished:
			if progress.Open > 0 {
				progress.Open--
			}
		}
	}
}

func (engine *Engine) recover(ctx context.Context, tasks []model.Task) ([]model.Task, error) {
	recovered := make([]model.Task, len(tasks))
	copy(recovered, tasks)
	for index := range recovered {
		task := &recovered[index]
		if task.Status != model.StatusInProgress {
			continue
		}
		if !engine.stale(task.ID) {
			continue
		}
		reason := "stale in_progress without a completed step"
		if err := engine.setStatus(ctx, *task, model.StatusBlocked); err != nil {
			return nil, fmt.Errorf("engine: block stale task %s: %w", task.ID, err)
		}
		task.Status = model.StatusBlocked
		engine.recordReason(task.ID, reason)
		progress := engine.progressFor(task.ID)
		if err := engine.emit(ctx, model.Event{
			Event:    EventTaskBlocked,
			SprintID: task.Sprint,
			TaskID:   task.ID,
			Role:     task.Role,
			Status:   model.StatusBlocked,
			Payload: map[string]any{
				PayloadReason:        reason,
				PayloadAttempts:      progress.Attempts,
				PayloadMergeAttempts: progress.MergeAttempts,
			},
		}); err != nil {
			return nil, err
		}
	}
	return recovered, nil
}

func (engine *Engine) step(ctx context.Context, task model.Task) (model.Status, error) {
	lock := engine.taskLock(task.ID)
	lock.Lock()
	defer lock.Unlock()

	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("engine: task %s: %w", task.ID, err)
	}
	progress := engine.progressFor(task.ID)
	state := fsm.TaskState{
		State:            engine.initialState(task, progress),
		Role:             task.Role,
		Attempts:         progress.Attempts,
		MaxAttempts:      engine.config.MaxAttempts,
		MergeAttempts:    progress.MergeAttempts,
		MaxMergeAttempts: engine.config.MaxMergeAttempts,
	}
	for {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("engine: task %s: %w", task.ID, err)
		}
		switch state.State {
		case fsm.StateNew:
			transition := fsm.Next(state, model.StepResult{})
			if transition.Err != nil {
				return engine.block(ctx, task, state, transition.Err.Error())
			}
			state = nextState(state, transition)
		case fsm.StateCoding, fsm.StateRework, fsm.StateTesting, fsm.StateSecurityReview, fsm.StateCodeReview:
			role := stepRole(state.State)
			result, headerStatus, diagnostics, err := engine.executeStep(ctx, task, role, state)
			if err != nil {
				failureErr := stepFailureError(err, diagnostics)
				emitErr := engine.emitStepFinished(ctx, task, role, model.StatusBlocked, state, "", failureErr.Error(), diagnostics)
				return engine.block(ctx, task, state, errors.Join(failureErr, emitErr).Error())
			}
			transition := fsm.Next(state, result)
			if transition.Err != nil {
				emitErr := engine.emitStepFinished(ctx, task, role, headerStatus, state, result.Verdict, transition.Err.Error(), diagnostics)
				return engine.block(ctx, task, state, errors.Join(transition.Err, emitErr).Error())
			}
			state = nextState(state, transition)
			engine.saveProgress(task.ID, state)
			if err := engine.emitStepFinished(ctx, task, role, headerStatus, state, result.Verdict, "", diagnostics); err != nil {
				return engine.block(ctx, task, state, err.Error())
			}
			if state.State == fsm.StateBlocked {
				return engine.block(ctx, task, state, stepBlockReason(result))
			}
		case fsm.StateMerging:
			next, status, err := engine.merge(ctx, task, state)
			if err != nil {
				return status, err
			}
			if status != "" {
				return status, nil
			}
			state = next
		case fsm.StateDone:
			engine.saveProgress(task.ID, state)
			return model.StatusDone, nil
		case fsm.StateBlocked:
			return engine.block(ctx, task, state, "task reached blocked state")
		default:
			return engine.block(ctx, task, state, fmt.Sprintf("unexpected state %s", state.State))
		}
	}
}

func (engine *Engine) executeStep(ctx context.Context, task model.Task, role model.Role, state fsm.TaskState) (model.StepResult, model.Status, *stepDiagnostics, error) {
	workspace, err := engine.workspace(ctx, task)
	if err != nil {
		return model.StepResult{}, model.StatusBlocked, nil, err
	}
	if role != model.RoleCoder {
		if err := engine.deps.State.ResetVerdict(ctx, task.Sprint, task.ID, role); err != nil {
			return model.StepResult{}, model.StatusBlocked, nil, fmt.Errorf("engine: task %s %s reset verdict: %w", task.ID, role, err)
		}
	}
	if err := engine.emit(ctx, model.Event{
		Event:    EventStepStarted,
		SprintID: task.Sprint,
		TaskID:   task.ID,
		Role:     role,
		Status:   model.StatusInProgress,
		Payload: map[string]any{
			PayloadAttempts:      state.Attempts,
			PayloadMergeAttempts: state.MergeAttempts,
		},
	}); err != nil {
		return model.StepResult{}, model.StatusBlocked, nil, err
	}
	agentResult, runErr := engine.deps.Agent.Run(ctx, AgentRequest{
		Sprint:        task.Sprint,
		Task:          task.ID,
		Role:          role,
		Dir:           workspace.Dir,
		StatementPath: task.StatementPath,
		ReportPath:    task.ReportPath,
	})
	diagnostics := &stepDiagnostics{ExitCode: agentResult.ExitCode, Stderr: agentResult.Stderr}
	status, statusErr := engine.deps.State.Status(ctx, task.Sprint, task.ID)
	if statusErr != nil {
		return model.StepResult{}, model.StatusBlocked, diagnostics, fmt.Errorf("engine: task %s: %w", task.ID, statusErr)
	}
	step, verifyErr := engine.verifyStep(ctx, task, role, status, runErr)
	if verifyErr != nil {
		return model.StepResult{}, model.StatusBlocked, diagnostics, verifyErr
	}
	return step, status, diagnostics, nil
}

func (engine *Engine) verifyStep(ctx context.Context, task model.Task, role model.Role, status model.Status, runErr error) (model.StepResult, error) {
	if role == model.RoleCoder {
		return verifyCoder(status, runErr)
	}
	verdict, err := engine.deps.State.Verdict(ctx, task.Sprint, task.ID, role)
	if err != nil {
		return model.StepResult{}, errors.Join(
			fmt.Errorf("engine: task %s %s verdict: %w", task.ID, role, err),
			wrapRunError(task.ID, role, runErr),
		)
	}
	normalized, err := normalizeVerdict(role, verdict)
	if err != nil {
		return model.StepResult{}, errors.Join(err, wrapRunError(task.ID, role, runErr))
	}
	if normalized == fsm.VerdictBlocked {
		return model.StepResult{Role: role, Status: model.StatusBlocked, Verdict: normalized}, nil
	}
	approved := normalized == fsm.VerdictPass || normalized == fsm.VerdictApproved
	if approved && status == model.StatusBlocked {
		return model.StepResult{}, fmt.Errorf("engine: task %s %s verdict %s contradicts header status %s", task.ID, role, normalized, status)
	}
	return model.StepResult{Role: role, Status: model.StatusInProgress, Verdict: normalized}, nil
}

func (engine *Engine) merge(ctx context.Context, task model.Task, state fsm.TaskState) (fsm.TaskState, model.Status, error) {
	attempt := state.MergeAttempts + 1
	if err := engine.ensureStatus(ctx, task, model.StatusInProgress); err != nil {
		status, blockErr := engine.block(ctx, task, state, fmt.Sprintf("merge: set %s: %v", model.StatusInProgress, err))
		return state, status, blockErr
	}
	if err := engine.emit(ctx, model.Event{
		Event:    EventMergeStarted,
		SprintID: task.Sprint,
		TaskID:   task.ID,
		Role:     task.Role,
		Status:   model.StatusInProgress,
		Payload: map[string]any{
			PayloadAttempts:      state.Attempts,
			PayloadMergeAttempts: attempt,
		},
	}); err != nil {
		status, blockErr := engine.block(ctx, task, state, err.Error())
		return state, status, blockErr
	}
	merged, mergeErr := engine.deps.Merger.Merge(ctx, task.Sprint, task.ID)
	if mergeErr == nil && merged.Outcome == MergeRework {
		return engine.reworkMerge(ctx, task, state, merged)
	}
	if mergeErr == nil && merged.Outcome == MergeMerged {
		return engine.finishMerge(ctx, task, state, merged, attempt)
	}
	reason := mergeFailure(merged, mergeErr)
	emitErr := engine.emitMergeFinished(ctx, task, state, model.StatusBlocked, "", reason, attempt)
	status, blockErr := engine.block(ctx, task, state, errors.Join(errors.New(reason), emitErr).Error())
	return state, status, blockErr
}

func (engine *Engine) finishMerge(ctx context.Context, task model.Task, state fsm.TaskState, merged MergeResult, attempt int) (fsm.TaskState, model.Status, error) {
	transition := fsm.Next(state, model.StepResult{Verdict: fsm.VerdictMergeSuccess})
	if transition.Err != nil {
		emitErr := engine.emitMergeFinished(ctx, task, state, model.StatusBlocked, "", transition.Err.Error(), attempt)
		status, blockErr := engine.block(ctx, task, state, errors.Join(transition.Err, emitErr).Error())
		return state, status, blockErr
	}
	next := nextState(state, transition)
	engine.saveProgress(task.ID, next)
	if err := engine.ensureStatus(ctx, task, model.StatusDone); err != nil {
		status, blockErr := engine.block(ctx, task, next, fmt.Sprintf("merge: set %s: %v", model.StatusDone, err))
		return next, status, blockErr
	}
	if err := engine.emitMergeFinished(ctx, task, next, model.StatusDone, fsm.VerdictMergeSuccess, strings.TrimSpace(merged.Reason), attempt); err != nil {
		status, blockErr := engine.block(ctx, task, next, err.Error())
		return next, status, blockErr
	}
	return next, model.StatusDone, nil
}

func (engine *Engine) reworkMerge(ctx context.Context, task model.Task, state fsm.TaskState, merged MergeResult) (fsm.TaskState, model.Status, error) {
	verdict := mergeVerdict(merged.Failure)
	transition := fsm.Next(state, model.StepResult{Verdict: verdict})
	if transition.Err != nil {
		emitErr := engine.emitMergeFinished(ctx, task, state, model.StatusBlocked, verdict, merged.Reason, state.MergeAttempts+1)
		status, blockErr := engine.block(ctx, task, state, errors.Join(transition.Err, emitErr).Error())
		return state, status, blockErr
	}
	next := nextState(state, transition)
	engine.saveProgress(task.ID, next)
	reason := mergeReworkReason(merged.Reason, verdict)
	if next.State == fsm.StateBlocked {
		emitErr := engine.emitMergeFinished(ctx, task, next, model.StatusBlocked, verdict, reason, next.MergeAttempts)
		status, blockErr := engine.block(ctx, task, next, errors.Join(errors.New(reason), emitErr).Error())
		return next, status, blockErr
	}
	if err := engine.emitMergeFinished(ctx, task, next, model.StatusInProgress, verdict, reason, next.MergeAttempts); err != nil {
		status, blockErr := engine.block(ctx, task, next, err.Error())
		return next, status, blockErr
	}
	return next, "", nil
}

func (engine *Engine) block(ctx context.Context, task model.Task, state fsm.TaskState, reason string) (model.Status, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "blocked"
	}
	engine.recordReason(task.ID, reason)
	statusErr := engine.setStatus(ctx, task, model.StatusBlocked)
	emitErr := engine.emit(ctx, model.Event{
		Event:    EventTaskBlocked,
		SprintID: task.Sprint,
		TaskID:   task.ID,
		Role:     task.Role,
		Status:   model.StatusBlocked,
		Payload: map[string]any{
			PayloadReason:        reason,
			PayloadAttempts:      state.Attempts,
			PayloadMergeAttempts: state.MergeAttempts,
		},
	})
	base := fmt.Errorf("engine: task %s blocked: %s", task.ID, reason)
	return model.StatusBlocked, errors.Join(base, statusErr, emitErr)
}

func (engine *Engine) result(scheduled scheduler.Result) Result {
	result := Result{
		Sprint:      scheduled.Sprint,
		Completed:   append([]model.TaskID(nil), scheduled.Completed...),
		Blocked:     append([]model.TaskID(nil), scheduled.Blocked...),
		Unreachable: append([]model.TaskID(nil), scheduled.Unreachable...),
	}
	seen := make(map[model.TaskID]struct{}, len(scheduled.Failures)+len(result.Blocked))
	for _, failure := range scheduled.Failures {
		reason := failure.Err.Error()
		if stored, ok := engine.reasonFor(failure.TaskID); ok {
			reason = stored
		}
		result.Failures = append(result.Failures, Failure{TaskID: failure.TaskID, Reason: reason})
		seen[failure.TaskID] = struct{}{}
	}
	for _, id := range result.Blocked {
		if _, ok := seen[id]; ok {
			continue
		}
		reason := "blocked"
		if stored, ok := engine.reasonFor(id); ok {
			reason = stored
		}
		result.Failures = append(result.Failures, Failure{TaskID: id, Reason: reason})
		seen[id] = struct{}{}
	}
	sort.Slice(result.Failures, func(left, right int) bool {
		return lessTaskID(result.Failures[left].TaskID, result.Failures[right].TaskID)
	})
	return result
}

func (engine *Engine) emitStepFinished(ctx context.Context, task model.Task, role model.Role, status model.Status, state fsm.TaskState, verdict string, reason string, diagnostics *stepDiagnostics) error {
	payload := map[string]any{
		PayloadAttempts:      state.Attempts,
		PayloadMergeAttempts: state.MergeAttempts,
	}
	if verdict != "" {
		payload[PayloadVerdict] = verdict
	}
	if reason != "" {
		payload[PayloadReason] = reason
	}
	if diagnostics != nil {
		payload[PayloadExitCode] = diagnostics.ExitCode
		payload[PayloadStderr] = truncateStderr(diagnostics.Stderr)
	}
	return engine.emit(ctx, model.Event{
		Event:    EventStepFinished,
		SprintID: task.Sprint,
		TaskID:   task.ID,
		Role:     role,
		Status:   status,
		Payload:  payload,
	})
}

func (engine *Engine) emitMergeFinished(ctx context.Context, task model.Task, state fsm.TaskState, status model.Status, verdict string, reason string, mergeAttempts int) error {
	payload := map[string]any{
		PayloadAttempts:      state.Attempts,
		PayloadMergeAttempts: mergeAttempts,
	}
	if verdict != "" {
		payload[PayloadVerdict] = verdict
	}
	if reason != "" {
		payload[PayloadReason] = reason
	}
	return engine.emit(ctx, model.Event{
		Event:    EventMergeFinished,
		SprintID: task.Sprint,
		TaskID:   task.ID,
		Role:     task.Role,
		Status:   status,
		Payload:  payload,
	})
}

func (engine *Engine) emit(ctx context.Context, event model.Event) error {
	event.Timestamp = time.Now().UTC()
	if event.Payload == nil {
		event.Payload = map[string]any{}
	}
	if err := engine.deps.Events.Emit(ctx, event); err != nil {
		return fmt.Errorf("engine: emit %s for %s: %w", event.Event, event.TaskID, err)
	}
	return nil
}

func (engine *Engine) setStatus(ctx context.Context, task model.Task, status model.Status) error {
	if err := engine.deps.State.SetStatus(ctx, task.Sprint, task.ID, status); err != nil {
		return fmt.Errorf("engine: set status %s for task %s: %w", status, task.ID, err)
	}
	return nil
}

func (engine *Engine) ensureStatus(ctx context.Context, task model.Task, status model.Status) error {
	current, err := engine.deps.State.Status(ctx, task.Sprint, task.ID)
	if err != nil {
		return err
	}
	if current == status {
		return nil
	}
	return engine.setStatus(ctx, task, status)
}

func (engine *Engine) workspace(ctx context.Context, task model.Task) (Workspace, error) {
	engine.workspacesMu.Lock()
	workspace, ok := engine.workspaces[task.ID]
	engine.workspacesMu.Unlock()
	if ok {
		return workspace, nil
	}
	workspace, err := engine.deps.Sandbox.Ensure(ctx, task.Sprint, task.ID)
	if err != nil {
		return Workspace{}, fmt.Errorf("engine: workspace for task %s: %w", task.ID, err)
	}
	engine.workspacesMu.Lock()
	engine.workspaces[task.ID] = workspace
	engine.workspacesMu.Unlock()
	return workspace, nil
}

func (engine *Engine) initialState(task model.Task, progress taskProgress) fsm.State {
	if task.Status == model.StatusPending {
		return fsm.StateNew
	}
	switch progress.LastStepRole {
	case model.RoleCoder:
		return fsm.StateTesting
	case model.RoleTester:
		switch progress.LastVerdict {
		case fsm.VerdictPass:
			return fsm.StateSecurityReview
		case fsm.VerdictFail:
			return fsm.StateCoding
		}
	case model.RoleSecurityReviewer:
		switch progress.LastVerdict {
		case fsm.VerdictApproved:
			return fsm.StateCodeReview
		case fsm.VerdictChangesRequested:
			return fsm.StateCoding
		}
	case model.RoleReviewer:
		switch progress.LastVerdict {
		case fsm.VerdictApproved:
			return fsm.StateMerging
		case fsm.VerdictChangesRequested:
			return fsm.StateCoding
		}
	}
	return fsm.StateNew
}

func (engine *Engine) stale(id model.TaskID) bool {
	progress := engine.progressFor(id)
	return progress.Open > 0 || progress.FinishedSteps == 0
}

func (engine *Engine) progressFor(id model.TaskID) taskProgress {
	engine.progressMu.Lock()
	defer engine.progressMu.Unlock()
	progress, ok := engine.progress[id]
	if !ok {
		return taskProgress{}
	}
	return *progress
}

func (engine *Engine) saveProgress(id model.TaskID, state fsm.TaskState) {
	engine.progressMu.Lock()
	defer engine.progressMu.Unlock()
	progress, ok := engine.progress[id]
	if !ok {
		progress = &taskProgress{}
		engine.progress[id] = progress
	}
	progress.Attempts = state.Attempts
	progress.MergeAttempts = state.MergeAttempts
}

func (engine *Engine) recordReason(id model.TaskID, reason string) {
	engine.reasonsMu.Lock()
	defer engine.reasonsMu.Unlock()
	engine.reasons[id] = reason
}

func (engine *Engine) reasonFor(id model.TaskID) (string, bool) {
	engine.reasonsMu.Lock()
	defer engine.reasonsMu.Unlock()
	reason, ok := engine.reasons[id]
	return reason, ok
}

func (engine *Engine) taskLock(id model.TaskID) *sync.Mutex {
	engine.locksMu.Lock()
	defer engine.locksMu.Unlock()
	lock, ok := engine.locks[id]
	if !ok {
		lock = &sync.Mutex{}
		engine.locks[id] = lock
	}
	return lock
}

func verifyCoder(status model.Status, runErr error) (model.StepResult, error) {
	switch status {
	case model.StatusBlocked:
		return model.StepResult{Role: model.RoleCoder, Status: model.StatusBlocked}, nil
	case model.StatusReview:
		return model.StepResult{Role: model.RoleCoder, Status: status}, nil
	default:
		return model.StepResult{}, errors.Join(
			fmt.Errorf("engine: coder step left task in status %s", status),
			wrapRunError("", model.RoleCoder, runErr),
		)
	}
}

func normalizeVerdict(role model.Role, verdict string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(verdict))
	switch role {
	case model.RoleTester:
		switch value {
		case fsm.VerdictPass, fsm.VerdictFail, fsm.VerdictBlocked:
			return value, nil
		}
	case model.RoleReviewer, model.RoleSecurityReviewer:
		switch value {
		case fsm.VerdictApproved, fsm.VerdictChangesRequested, fsm.VerdictBlocked:
			return value, nil
		}
	}
	return "", fmt.Errorf("%w: verdict %q is invalid for role %s", ErrInvalidResult, verdict, role)
}

func mergeFailure(result MergeResult, err error) string {
	if err != nil {
		return fmt.Sprintf("merge failed: %v", err)
	}
	if result.Outcome == MergeMerged {
		return ""
	}
	if strings.TrimSpace(result.Reason) != "" {
		return result.Reason
	}
	return fmt.Sprintf("merge outcome %q", result.Outcome)
}

func mergeVerdict(failure string) string {
	if failure == MergeFailureChecksFailed {
		return fsm.VerdictMergeChecksFailed
	}
	return fsm.VerdictMergeConflict
}

func mergeReworkReason(reason string, verdict string) string {
	if trimmed := strings.TrimSpace(reason); trimmed != "" {
		return trimmed
	}
	return fmt.Sprintf("merge finished with verdict %s", verdict)
}

func wrapRunError(id model.TaskID, role model.Role, err error) error {
	if err == nil {
		return nil
	}
	if id == "" {
		return fmt.Errorf("engine: %s run: %w", role, err)
	}
	return fmt.Errorf("engine: task %s %s run: %w", id, role, err)
}

func stepFailureError(err error, diagnostics *stepDiagnostics) error {
	if err == nil {
		return nil
	}
	if diagnostics == nil || diagnostics.ExitCode == 0 {
		return err
	}
	return fmt.Errorf("%w (exit code %d)", err, diagnostics.ExitCode)
}

func truncateStderr(stderr string) string {
	trimmed := strings.TrimSpace(stderr)
	if len(trimmed) <= maxStderrBytes {
		return trimmed
	}
	end := maxStderrBytes
	for end > 0 && !utf8.RuneStart(trimmed[end]) {
		end--
	}
	return trimmed[:end]
}

func stepBlockReason(result model.StepResult) string {
	if result.Verdict != "" {
		return fmt.Sprintf("step %s finished with verdict %s", result.Role, result.Verdict)
	}
	return fmt.Sprintf("step %s blocked", result.Role)
}

func stepRole(state fsm.State) model.Role {
	switch state {
	case fsm.StateTesting:
		return model.RoleTester
	case fsm.StateSecurityReview:
		return model.RoleSecurityReviewer
	case fsm.StateCodeReview:
		return model.RoleReviewer
	default:
		return model.RoleCoder
	}
}

func nextState(state fsm.TaskState, transition fsm.Transition) fsm.TaskState {
	state.State = transition.To
	state.Attempts = transition.Attempts
	state.MergeAttempts = transition.MergeAttempts
	return state
}

func payloadInt(payload map[string]any, key string) (int, bool) {
	value, ok := payload[key]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	default:
		return 0, false
	}
}

func payloadString(payload map[string]any, key string) string {
	value, ok := payload[key]
	if !ok {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return text
}

func joinTaskIDs(ids []model.TaskID) string {
	values := make([]string, len(ids))
	for index, id := range ids {
		values[index] = string(id)
	}
	return strings.Join(values, ", ")
}

func lessTaskID(left model.TaskID, right model.TaskID) bool {
	leftValue := string(left)
	rightValue := string(right)
	if len(leftValue) != len(rightValue) {
		return len(leftValue) < len(rightValue)
	}
	return leftValue < rightValue
}

type staticSource struct {
	tasks []model.Task
}

func (source staticSource) Tasks(_ context.Context, _ model.SprintID) ([]model.Task, error) {
	return source.tasks, nil
}
