package scheduler

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

const (
	EventTaskStarted  = "task.started"
	EventTaskFinished = "task.finished"
	emitTimeout       = 5 * time.Second
)

type StepFunc func(ctx context.Context, task model.Task) (model.Status, error)

type Runner struct {
	source     TaskSource
	sink       fsm.EventSink
	step       StepFunc
	maxWorkers int
	emitMu     sync.Mutex
	locksMu    sync.Mutex
	locks      map[model.TaskID]*sync.Mutex
}

func New(source TaskSource, sink fsm.EventSink, step StepFunc, maxWorkers int) (*Runner, error) {
	if source == nil {
		return nil, fmt.Errorf("scheduler: nil task source")
	}
	if sink == nil {
		return nil, fmt.Errorf("scheduler: nil event sink")
	}
	if step == nil {
		return nil, fmt.Errorf("scheduler: nil step")
	}
	if maxWorkers < 1 {
		return nil, fmt.Errorf("scheduler: max workers must be at least 1, got %d", maxWorkers)
	}
	return &Runner{
		source:     source,
		sink:       sink,
		step:       step,
		maxWorkers: maxWorkers,
		locks:      make(map[model.TaskID]*sync.Mutex),
	}, nil
}

func (runner *Runner) Run(ctx context.Context, sprint model.SprintID) (Result, error) {
	if ctx == nil {
		return Result{}, fmt.Errorf("scheduler: nil context")
	}
	if err := sprint.Validate(); err != nil {
		return Result{}, fmt.Errorf("scheduler: invalid sprint: %w", err)
	}
	tasks, err := runner.source.Tasks(ctx, sprint)
	if err != nil {
		return Result{}, fmt.Errorf("scheduler: read tasks: %w", err)
	}
	graph, err := newGraph(tasks, sprint)
	if err != nil {
		return Result{}, err
	}
	failures := make(map[model.TaskID]error)
	for {
		if err := ctx.Err(); err != nil {
			return Result{}, fmt.Errorf("scheduler: run sprint: %w", err)
		}
		graph.propagateUnreachable()
		ready := graph.ready()
		if len(ready) == 0 {
			break
		}
		if err := runner.runWave(ctx, graph, ready, failures); err != nil {
			return Result{}, err
		}
	}
	graph.propagateUnreachable()
	graph.markCyclesUnreachable()
	result := graph.result(failures)
	return result, result.Err()
}

func (runner *Runner) runWave(ctx context.Context, graph *graph, ready []model.TaskID, failures map[model.TaskID]error) error {
	outcomes := make([]outcome, len(ready))
	var waitGroup sync.WaitGroup
	semaphore := make(chan struct{}, runner.maxWorkers)
	for index, id := range ready {
		index, id := index, id
		task := graph.tasks[id]
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			outcomes[index] = runner.runTask(ctx, task, semaphore)
		}()
	}
	waitGroup.Wait()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("scheduler: run wave: %w", err)
	}
	for index, id := range ready {
		current := outcomes[index]
		if current.emitErr != nil {
			return fmt.Errorf("scheduler: emit finished event for %s: %w", id, current.emitErr)
		}
		if !current.started {
			graph.state[id] = stateBlocked
			if current.err != nil {
				failures[id] = current.err
			} else {
				failures[id] = fmt.Errorf("scheduler: task %s did not start", id)
			}
			continue
		}
		if current.err == nil && current.status == model.StatusDone {
			graph.state[id] = stateDone
			continue
		}
		graph.state[id] = stateBlocked
		if current.err != nil {
			failures[id] = current.err
			continue
		}
		failures[id] = fmt.Errorf("scheduler: task %s finished with status %q", id, current.status)
	}
	return nil
}

func (runner *Runner) runTask(ctx context.Context, task model.Task, semaphore chan struct{}) outcome {
	select {
	case semaphore <- struct{}{}:
		defer func() { <-semaphore }()
	case <-ctx.Done():
		return outcome{err: ctx.Err()}
	}
	if err := ctx.Err(); err != nil {
		return outcome{err: err}
	}
	started := model.Event{
		Event:    EventTaskStarted,
		SprintID: task.Sprint,
		TaskID:   task.ID,
		Role:     task.Role,
		Status:   model.StatusInProgress,
		Payload:  map[string]any{},
	}
	if err := runner.emit(ctx, started); err != nil {
		return outcome{err: fmt.Errorf("scheduler: emit started event for %s: %w", task.ID, err)}
	}
	lock := runner.taskLock(task.ID)
	lock.Lock()
	status, stepErr := runner.step(ctx, task)
	lock.Unlock()
	finishedStatus := model.StatusBlocked
	if stepErr == nil && status == model.StatusDone {
		finishedStatus = model.StatusDone
	}
	finished := model.Event{
		Event:    EventTaskFinished,
		SprintID: task.Sprint,
		TaskID:   task.ID,
		Role:     task.Role,
		Status:   finishedStatus,
		Payload:  map[string]any{},
	}
	emitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), emitTimeout)
	defer cancel()
	emitErr := runner.emit(emitCtx, finished)
	return outcome{started: true, status: status, err: stepErr, emitErr: emitErr}
}

func (runner *Runner) emit(ctx context.Context, event model.Event) error {
	runner.emitMu.Lock()
	defer runner.emitMu.Unlock()
	return runner.sink.Emit(ctx, event)
}

func (runner *Runner) taskLock(id model.TaskID) *sync.Mutex {
	runner.locksMu.Lock()
	defer runner.locksMu.Unlock()
	lock, ok := runner.locks[id]
	if !ok {
		lock = &sync.Mutex{}
		runner.locks[id] = lock
	}
	return lock
}

type taskState int

const (
	statePending taskState = iota
	stateDone
	stateBlocked
	stateUnreachable
)

type outcome struct {
	started bool
	status  model.Status
	err     error
	emitErr error
}

type graph struct {
	sprint     model.SprintID
	tasks      map[model.TaskID]model.Task
	state      map[model.TaskID]taskState
	dependents map[model.TaskID][]model.TaskID
	order      []model.TaskID
}

func newGraph(tasks []model.Task, sprint model.SprintID) (*graph, error) {
	result := &graph{
		sprint:     sprint,
		tasks:      make(map[model.TaskID]model.Task, len(tasks)),
		state:      make(map[model.TaskID]taskState, len(tasks)),
		dependents: make(map[model.TaskID][]model.TaskID, len(tasks)),
		order:      make([]model.TaskID, 0, len(tasks)),
	}
	for _, task := range tasks {
		if task.Sprint != sprint {
			return nil, fmt.Errorf("scheduler: task %s belongs to sprint %s", task.ID, task.Sprint)
		}
		if _, ok := result.tasks[task.ID]; ok {
			return nil, fmt.Errorf("scheduler: duplicate task %s", task.ID)
		}
		result.tasks[task.ID] = task
		result.order = append(result.order, task.ID)
	}
	sortTaskIDs(result.order)
	for _, id := range result.order {
		task := result.tasks[id]
		switch task.Status {
		case model.StatusDone:
			result.state[id] = stateDone
		case model.StatusBlocked:
			result.state[id] = stateBlocked
		default:
			result.state[id] = statePending
		}
		for _, dependency := range task.DependsOn {
			if _, ok := result.tasks[dependency]; !ok {
				continue
			}
			result.dependents[dependency] = append(result.dependents[dependency], id)
		}
	}
	for _, id := range result.order {
		sortTaskIDs(result.dependents[id])
	}
	return result, nil
}

func (graph *graph) propagateUnreachable() {
	queue := make([]model.TaskID, 0, len(graph.order))
	for _, id := range graph.order {
		if graph.state[id] != statePending {
			continue
		}
		for _, dependency := range graph.tasks[id].DependsOn {
			dependencyState, ok := graph.state[dependency]
			if ok && dependencyState != stateBlocked && dependencyState != stateUnreachable {
				continue
			}
			graph.state[id] = stateUnreachable
			queue = append(queue, id)
			break
		}
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, dependent := range graph.dependents[current] {
			if graph.state[dependent] != statePending {
				continue
			}
			graph.state[dependent] = stateUnreachable
			queue = append(queue, dependent)
		}
	}
}

func (graph *graph) ready() []model.TaskID {
	ready := make([]model.TaskID, 0, len(graph.order))
	for _, id := range graph.order {
		if graph.state[id] != statePending {
			continue
		}
		if graph.dependenciesDone(id) {
			ready = append(ready, id)
		}
	}
	return ready
}

func (graph *graph) dependenciesDone(id model.TaskID) bool {
	for _, dependency := range graph.tasks[id].DependsOn {
		if graph.state[dependency] != stateDone {
			return false
		}
	}
	return true
}

func (graph *graph) markCyclesUnreachable() {
	for _, id := range graph.order {
		if graph.state[id] == statePending {
			graph.state[id] = stateUnreachable
		}
	}
}

func (graph *graph) result(failures map[model.TaskID]error) Result {
	result := Result{Sprint: graph.sprint}
	for _, id := range graph.order {
		switch graph.state[id] {
		case stateDone:
			result.Completed = append(result.Completed, id)
		case stateBlocked:
			result.Blocked = append(result.Blocked, id)
		case stateUnreachable:
			result.Unreachable = append(result.Unreachable, id)
		}
	}
	for _, id := range graph.order {
		if err, ok := failures[id]; ok {
			result.Failures = append(result.Failures, Failure{TaskID: id, Err: err})
		}
	}
	return result
}

func sortTaskIDs(ids []model.TaskID) {
	sort.Slice(ids, func(left, right int) bool {
		return lessTaskID(ids[left], ids[right])
	})
}

func lessTaskID(left model.TaskID, right model.TaskID) bool {
	leftValue := string(left)
	rightValue := string(right)
	if len(leftValue) != len(rightValue) {
		return len(leftValue) < len(rightValue)
	}
	return leftValue < rightValue
}
