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
	mu         sync.Mutex
	events     []model.Event
	err        error
	startedErr error
	strictCtx  bool
}

func (sink *fakeSink) Emit(ctx context.Context, event model.Event) error {
	if sink.strictCtx {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if sink.err != nil {
		return sink.err
	}
	if sink.startedErr != nil && event.Event == scheduler.EventTaskStarted {
		return sink.startedErr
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

type sequenceSink struct {
	mu     sync.Mutex
	log    []string
	events []model.Event
}

func (sink *sequenceSink) Emit(_ context.Context, event model.Event) error {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	sink.log = append(sink.log, event.Event+":"+string(event.TaskID))
	sink.events = append(sink.events, event)
	return nil
}

func (sink *sequenceSink) append(entry string) {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	sink.log = append(sink.log, entry)
}

func (sink *sequenceSink) entries() []string {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	entries := make([]string, len(sink.log))
	copy(entries, sink.log)
	return entries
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
	firstWave := map[model.TaskID]bool{"0001": true, "0003": true}
	started := make(map[model.TaskID]bool)
	finished := make(map[model.TaskID]bool)
	secondWaveSeen := false
	for _, event := range sink.snapshot() {
		if !firstWave[event.TaskID] {
			secondWaveSeen = true
		} else if secondWaveSeen {
			t.Fatalf("first wave task %s emitted %s after second wave started", event.TaskID, event.Event)
		}
		switch event.Event {
		case scheduler.EventTaskStarted:
			started[event.TaskID] = true
		case scheduler.EventTaskFinished:
			if !started[event.TaskID] {
				t.Fatalf("task %s finished before started", event.TaskID)
			}
			finished[event.TaskID] = true
		}
	}
	for _, id := range []model.TaskID{"0001", "0002", "0003", "0004"} {
		if !started[id] || !finished[id] {
			t.Fatalf("task %s started=%v finished=%v, want both", id, started[id], finished[id])
		}
	}
}

func TestMaxWorkersOnePublishesOrderedTaskEvents(t *testing.T) {
	t.Parallel()
	tasks := []model.Task{
		newTask("0001", model.StatusPending),
		newTask("0002", model.StatusPending),
	}
	sink := &sequenceSink{}
	stepEntered := make(chan model.TaskID, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	step := func(_ context.Context, task model.Task) (model.Status, error) {
		sink.append("step:" + string(task.ID))
		stepEntered <- task.ID
		<-release
		return model.StatusDone, nil
	}
	runner, err := scheduler.New(&fakeSource{tasks: tasks}, sink, step, 1)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, runErr := runner.Run(t.Context(), "sprint-01")
		done <- runErr
	}()
	var first model.TaskID
	select {
	case first = <-stepEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first step")
	}
	second := model.TaskID("0001")
	if first == second {
		second = "0002"
	}
	prefix := []string{"task.started:" + string(first), "step:" + string(first)}
	deadline := time.Now().Add(100 * time.Millisecond)
	for time.Now().Before(deadline) {
		if entries := sink.entries(); !reflect.DeepEqual(entries, prefix) {
			t.Fatalf("events while slot is busy %v, want %v", entries, prefix)
		}
		time.Sleep(time.Millisecond)
	}
	unblock()
	select {
	case runErr := <-done:
		if runErr != nil {
			t.Fatalf("run scheduler: %v", runErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for scheduler")
	}
	entries := sink.entries()
	want := []string{
		"task.started:" + string(first),
		"step:" + string(first),
		"task.finished:" + string(first),
		"task.started:" + string(second),
		"step:" + string(second),
		"task.finished:" + string(second),
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("event order %v, want %v", entries, want)
	}
}

func TestCancelBeforeSlotPublishesNoEvents(t *testing.T) {
	t.Parallel()
	tasks := []model.Task{
		newTask("0001", model.StatusPending),
		newTask("0002", model.StatusPending),
	}
	sink := &fakeSink{strictCtx: true}
	entered := make(chan struct{}, 1)
	step := func(ctx context.Context, _ model.Task) (model.Status, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return "", ctx.Err()
	}
	runner, err := scheduler.New(&fakeSource{tasks: tasks}, sink, step, 1)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, runErr := runner.Run(ctx, "sprint-01")
		done <- runErr
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for step")
	}
	cancel()
	var runErr error
	select {
	case runErr = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for scheduler")
	}
	if !errors.Is(runErr, context.Canceled) {
		t.Fatalf("run scheduler error %v, want context.Canceled", runErr)
	}
	events := sink.snapshot()
	if len(events) != 2 {
		t.Fatalf("published %d events, want 2: %v", len(events), events)
	}
	startedID := events[0].TaskID
	if events[0].Event != scheduler.EventTaskStarted {
		t.Fatalf("first event %q, want %q", events[0].Event, scheduler.EventTaskStarted)
	}
	if events[1].Event != scheduler.EventTaskFinished || events[1].TaskID != startedID {
		t.Fatalf("second event %q for task %s, want %q for task %s", events[1].Event, events[1].TaskID, scheduler.EventTaskFinished, startedID)
	}
	skipped := model.TaskID("0001")
	if startedID == skipped {
		skipped = "0002"
	}
	for _, event := range events {
		if event.TaskID == skipped {
			t.Fatalf("task %s published %q without owning a slot", skipped, event.Event)
		}
	}
}

func TestCancelDuringStepPublishesFinished(t *testing.T) {
	t.Parallel()
	tasks := []model.Task{
		newTask("0001", model.StatusPending),
	}
	sink := &fakeSink{strictCtx: true}
	entered := make(chan struct{}, 1)
	step := func(ctx context.Context, _ model.Task) (model.Status, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return "", ctx.Err()
	}
	runner, err := scheduler.New(&fakeSource{tasks: tasks}, sink, step, 1)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, runErr := runner.Run(ctx, "sprint-01")
		done <- runErr
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for step")
	}
	cancel()
	var runErr error
	select {
	case runErr = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for scheduler")
	}
	if !errors.Is(runErr, context.Canceled) {
		t.Fatalf("run scheduler error %v, want context.Canceled", runErr)
	}
	events := sink.snapshot()
	if len(events) != 2 {
		t.Fatalf("published %d events, want 2: %v", len(events), events)
	}
	if events[0].Event != scheduler.EventTaskStarted {
		t.Fatalf("first event %q, want %q", events[0].Event, scheduler.EventTaskStarted)
	}
	if events[1].Event != scheduler.EventTaskFinished {
		t.Fatalf("second event %q, want %q", events[1].Event, scheduler.EventTaskFinished)
	}
	if events[1].Status != model.StatusBlocked {
		t.Fatalf("finished status %q, want %q", events[1].Status, model.StatusBlocked)
	}
}

func TestStartedEmitFailureSkipsStepAndRecordsFailure(t *testing.T) {
	t.Parallel()
	sinkErr := errors.New("sink unavailable")
	sink := &fakeSink{startedErr: sinkErr}
	var stepped atomic.Bool
	step := func(_ context.Context, _ model.Task) (model.Status, error) {
		stepped.Store(true)
		return model.StatusDone, nil
	}
	tasks := []model.Task{
		newTask("0001", model.StatusPending),
	}
	runner, err := scheduler.New(&fakeSource{tasks: tasks}, sink, step, 1)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	result, runErr := runner.Run(t.Context(), "sprint-01")
	if !errors.Is(runErr, scheduler.ErrIncomplete) {
		t.Fatalf("run scheduler error %v, want ErrIncomplete", runErr)
	}
	if stepped.Load() {
		t.Fatal("step ran despite started emit failure")
	}
	if len(result.Failures) != 1 {
		t.Fatalf("failures %v, want one entry", result.Failures)
	}
	if result.Failures[0].TaskID != "0001" {
		t.Fatalf("failure task %s, want 0001", result.Failures[0].TaskID)
	}
	if !errors.Is(result.Failures[0].Err, sinkErr) {
		t.Fatalf("failure error %v, want %v", result.Failures[0].Err, sinkErr)
	}
	if events := sink.snapshot(); len(events) != 0 {
		t.Fatalf("published %d events, want none: %v", len(events), events)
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
