package scheduler_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/scheduler"
)

type fakeSource struct {
	tasks []model.Task
	err   error
}

func (source *fakeSource) Tasks(_ context.Context, _ model.SprintID) ([]model.Task, error) {
	if source.err != nil {
		return nil, source.err
	}
	return source.tasks, nil
}

type fakeSink struct {
	mu     sync.Mutex
	events []model.Event
	err    error
}

func (sink *fakeSink) Emit(_ context.Context, event model.Event) error {
	if sink.err != nil {
		return sink.err
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	sink.events = append(sink.events, event)
	return nil
}

func (sink *fakeSink) snapshot() []model.Event {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	events := make([]model.Event, len(sink.events))
	copy(events, sink.events)
	return events
}

func newTask(id string, status model.Status, dependsOn ...string) model.Task {
	dependencies := make([]model.TaskID, len(dependsOn))
	for index, dependency := range dependsOn {
		dependencies[index] = model.TaskID(dependency)
	}
	return model.Task{
		ID:        model.TaskID(id),
		Sprint:    "sprint-01",
		Title:     id,
		Role:      model.RoleCoder,
		Status:    status,
		DependsOn: dependencies,
	}
}

func TestWaveRunsOnlyReadyTasks(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		tasks    []model.Task
		expected []model.TaskID
	}{
		{
			name: "dependency already done",
			tasks: []model.Task{
				newTask("0001", model.StatusDone),
				newTask("0002", model.StatusPending, "0001"),
			},
			expected: []model.TaskID{"0002"},
		},
		{
			name: "chain waits for each dependency",
			tasks: []model.Task{
				newTask("0001", model.StatusDone),
				newTask("0002", model.StatusPending, "0001"),
				newTask("0003", model.StatusPending, "0002"),
			},
			expected: []model.TaskID{"0002", "0003"},
		},
		{
			name: "pending dependency runs first",
			tasks: []model.Task{
				newTask("0002", model.StatusPending, "0001"),
				newTask("0001", model.StatusPending),
			},
			expected: []model.TaskID{"0001", "0002"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			completed := make(map[model.TaskID]bool)
			for _, task := range tc.tasks {
				if task.Status == model.StatusDone {
					completed[task.ID] = true
				}
			}
			var executed []model.TaskID
			step := func(_ context.Context, task model.Task) (model.Status, error) {
				mu.Lock()
				defer mu.Unlock()
				for _, dependency := range task.DependsOn {
					if !completed[dependency] {
						return "", fmt.Errorf("task %s started before dependency %s completed", task.ID, dependency)
					}
				}
				executed = append(executed, task.ID)
				completed[task.ID] = true
				return model.StatusDone, nil
			}
			runner, err := scheduler.New(&fakeSource{tasks: tc.tasks}, &fakeSink{}, step, 2)
			if err != nil {
				t.Fatalf("new runner: %v", err)
			}
			result, err := runner.Run(t.Context(), "sprint-01")
			if err != nil {
				t.Fatalf("run scheduler: %v", err)
			}
			if !reflect.DeepEqual(executed, tc.expected) {
				t.Fatalf("executed %v, want %v", executed, tc.expected)
			}
			if !result.OK() {
				t.Fatalf("result is not ok: %v", result.Err())
			}
		})
	}
}

func TestBlockedAndMissingDependenciesReport(t *testing.T) {
	t.Parallel()
	tasks := []model.Task{
		newTask("0001", model.StatusBlocked),
		newTask("0002", model.StatusPending, "0001"),
		newTask("0003", model.StatusPending, "0002"),
		newTask("0004", model.StatusPending, "9999"),
		newTask("0005", model.StatusPending),
	}
	var mu sync.Mutex
	var executed []model.TaskID
	step := func(_ context.Context, task model.Task) (model.Status, error) {
		mu.Lock()
		defer mu.Unlock()
		executed = append(executed, task.ID)
		return model.StatusDone, nil
	}
	runner, err := scheduler.New(&fakeSource{tasks: tasks}, &fakeSink{}, step, 2)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	result, err := runner.Run(t.Context(), "sprint-01")
	if !errors.Is(err, scheduler.ErrIncomplete) {
		t.Fatalf("run scheduler error %v, want ErrIncomplete", err)
	}
	if want := []model.TaskID{"0005"}; !reflect.DeepEqual(executed, want) {
		t.Fatalf("executed %v, want %v", executed, want)
	}
	if want := []model.TaskID{"0005"}; !reflect.DeepEqual(result.Completed, want) {
		t.Fatalf("completed %v, want %v", result.Completed, want)
	}
	if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Blocked, want) {
		t.Fatalf("blocked %v, want %v", result.Blocked, want)
	}
	if want := []model.TaskID{"0002", "0003", "0004"}; !reflect.DeepEqual(result.Unreachable, want) {
		t.Fatalf("unreachable %v, want %v", result.Unreachable, want)
	}
}

func TestMaxWorkersLimitsConcurrency(t *testing.T) {
	t.Parallel()
	tasks := []model.Task{
		newTask("0001", model.StatusPending),
		newTask("0002", model.StatusPending),
		newTask("0003", model.StatusPending),
		newTask("0004", model.StatusPending),
	}
	const maxWorkers = 2
	arrived := make(chan struct{}, len(tasks))
	release := make(chan struct{})
	var active int32
	var peak int32
	step := func(ctx context.Context, _ model.Task) (model.Status, error) {
		current := atomic.AddInt32(&active, 1)
		for {
			observed := atomic.LoadInt32(&peak)
			if current <= observed || atomic.CompareAndSwapInt32(&peak, observed, current) {
				break
			}
		}
		arrived <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		atomic.AddInt32(&active, -1)
		return model.StatusDone, nil
	}
	runner, err := scheduler.New(&fakeSource{tasks: tasks}, &fakeSink{}, step, maxWorkers)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	type runOutcome struct {
		result scheduler.Result
		err    error
	}
	done := make(chan runOutcome, 1)
	go func() {
		result, runErr := runner.Run(ctx, "sprint-01")
		done <- runOutcome{result: result, err: runErr}
	}()
	for index := 0; index < maxWorkers; index++ {
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Fatal("timed out waiting for concurrent steps")
		}
	}
	close(release)
	select {
	case outcome := <-done:
		if outcome.err != nil {
			t.Fatalf("run scheduler: %v", outcome.err)
		}
		if len(outcome.result.Completed) != len(tasks) {
			t.Fatalf("completed %v, want all tasks", outcome.result.Completed)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for scheduler")
	}
	if observed := atomic.LoadInt32(&peak); observed != maxWorkers {
		t.Fatalf("peak concurrency %d, want %d", observed, maxWorkers)
	}
}

func TestDeterministicWaveOrder(t *testing.T) {
	t.Parallel()
	tasks := []model.Task{
		newTask("0004", model.StatusPending, "0003"),
		newTask("0002", model.StatusPending, "0001"),
		newTask("0003", model.StatusPending),
		newTask("0001", model.StatusPending),
	}
	sink := &fakeSink{}
	step := func(_ context.Context, _ model.Task) (model.Status, error) {
		return model.StatusDone, nil
	}
	runner, err := scheduler.New(&fakeSource{tasks: tasks}, sink, step, 4)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	if _, err := runner.Run(t.Context(), "sprint-01"); err != nil {
		t.Fatalf("run scheduler: %v", err)
	}
	var started []model.TaskID
	for _, event := range sink.snapshot() {
		if event.Event == scheduler.EventTaskStarted {
			started = append(started, event.TaskID)
		}
	}
	want := []model.TaskID{"0001", "0003", "0002", "0004"}
	if !reflect.DeepEqual(started, want) {
		t.Fatalf("started order %v, want %v", started, want)
	}
}

func TestEventsPublished(t *testing.T) {
	t.Parallel()
	tasks := []model.Task{
		newTask("0001", model.StatusPending),
		newTask("0002", model.StatusPending, "0001"),
	}
	sink := &fakeSink{}
	step := func(_ context.Context, _ model.Task) (model.Status, error) {
		return model.StatusDone, nil
	}
	runner, err := scheduler.New(&fakeSource{tasks: tasks}, sink, step, 2)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	if _, err := runner.Run(t.Context(), "sprint-01"); err != nil {
		t.Fatalf("run scheduler: %v", err)
	}
	want := []struct {
		event  string
		taskID model.TaskID
		status model.Status
	}{
		{scheduler.EventTaskStarted, "0001", model.StatusInProgress},
		{scheduler.EventTaskFinished, "0001", model.StatusDone},
		{scheduler.EventTaskStarted, "0002", model.StatusInProgress},
		{scheduler.EventTaskFinished, "0002", model.StatusDone},
	}
	events := sink.snapshot()
	if len(events) != len(want) {
		t.Fatalf("published %d events, want %d", len(events), len(want))
	}
	for index, expected := range want {
		event := events[index]
		if event.Event != expected.event {
			t.Fatalf("event %d name %q, want %q", index, event.Event, expected.event)
		}
		if event.TaskID != expected.taskID {
			t.Fatalf("event %d task %s, want %s", index, event.TaskID, expected.taskID)
		}
		if event.Status != expected.status {
			t.Fatalf("event %d status %s, want %s", index, event.Status, expected.status)
		}
		if event.SprintID != "sprint-01" {
			t.Fatalf("event %d sprint %s, want sprint-01", index, event.SprintID)
		}
		if event.Role != model.RoleCoder {
			t.Fatalf("event %d role %s, want coder", index, event.Role)
		}
	}
}
