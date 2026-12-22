package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

type daemonTaskState struct {
	mu     sync.Mutex
	status map[model.TaskID]model.Status
}

func newDaemonTaskState() *daemonTaskState {
	return &daemonTaskState{status: make(map[model.TaskID]model.Status)}
}

func (state *daemonTaskState) Status(_ context.Context, _ model.SprintID, task model.TaskID) (model.Status, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	if status, ok := state.status[task]; ok {
		return status, nil
	}
	return model.StatusPending, nil
}

func (state *daemonTaskState) SetStatus(_ context.Context, _ model.SprintID, task model.TaskID, status model.Status) error {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.status[task] = status
	return nil
}

func (state *daemonTaskState) Verdict(_ context.Context, _ model.SprintID, _ model.TaskID, _ model.Role) (string, error) {
	return "", nil
}

func (state *daemonTaskState) ResetVerdict(_ context.Context, _ model.SprintID, _ model.TaskID, _ model.Role) error {
	return nil
}

type daemonExecutionAgent struct {
	calls chan engine.AgentRequest
}

func (agent *daemonExecutionAgent) Run(_ context.Context, request engine.AgentRequest) (engine.AgentResult, error) {
	select {
	case agent.calls <- request:
	default:
	}
	return engine.AgentResult{Status: model.StatusBlocked}, errors.New("fake execution")
}

type daemonSandbox struct {
	root string
}

func (sandbox daemonSandbox) Ensure(_ context.Context, _ model.SprintID, _ model.TaskID) (engine.Workspace, error) {
	return engine.Workspace{Dir: sandbox.root}, nil
}

type daemonMerger struct{}

func (daemonMerger) Merge(_ context.Context, _ model.SprintID, _ model.TaskID) (engine.MergeResult, error) {
	return engine.MergeResult{Outcome: engine.MergeMerged}, nil
}

func TestFunctionalDaemonStartsExecutionAfterTasksSliced(t *testing.T) {
	root, _ := writeCycleWorkspace(t)
	cycle := newCycleAgent(root, cycleTasks())
	planner, planSource := newCycleService(t, root, cycle)
	if _, err := planner.Process(t.Context(), cycleSprint); err != nil {
		t.Fatalf("process statement: %v", err)
	}

	feedback := plan.Feedback{
		ID:        "fb-daemon-1",
		Sprint:    cycleSprint,
		Statement: cycleStatement,
		Approved:  true,
		Prompt:    "утверждаю",
	}
	if _, err := planSource.WriteFeedback(t.Context(), feedback); err != nil {
		t.Fatalf("write feedback: %v", err)
	}

	taskSource, err := store.NewFileTaskSource(root)
	if err != nil {
		t.Fatalf("create task source: %v", err)
	}
	sink, err := store.NewJSONLFileSink(root, "daemon-handoff")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	execution := &daemonExecutionAgent{calls: make(chan engine.AgentRequest, 1)}
	runner, err := engine.New(engine.Config{
		Sprint:           cycleSprint,
		MaxWorkers:       1,
		MaxAttempts:      2,
		MaxMergeAttempts: 1,
	}, engine.Dependencies{
		Source:  taskSource,
		State:   newDaemonTaskState(),
		Events:  eventLog{sink: sink},
		Agent:   execution,
		Sandbox: daemonSandbox{root: root},
		Merger:  daemonMerger{},
	})
	if err != nil {
		t.Fatalf("create engine: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runDaemon(ctx, runner, planner, taskSource, cycleSprint, time.Hour, &stdout, &stderr)
	}()

	select {
	case request := <-execution.calls:
		wantRoles := map[model.TaskID]model.Role{"0001": model.RoleCoder, "0002": model.RoleTester}
		if request.Sprint != cycleSprint || request.Role != wantRoles[request.Task] {
			t.Fatalf("execution request = %+v, want a sliced task of sprint %s", request, cycleSprint)
		}
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatalf("daemon did not start execution after tasks.sliced\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}

	cancel()
	select {
	case code := <-done:
		if code != exitOK {
			t.Fatalf("daemon exit code = %d, want %d\nstderr:\n%s", code, exitOK, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("daemon did not stop after cancellation")
	}

	events := cycleEvents(t, root)
	sliced := -1
	started := -1
	for index, event := range events {
		switch event.Event {
		case model.PlanEventTasksSliced:
			if sliced < 0 {
				sliced = index
			}
		case engine.EventStepStarted:
			if started < 0 {
				started = index
			}
		}
	}
	if sliced < 0 || started < 0 || sliced >= started {
		t.Fatalf("tasks.sliced index = %d, step.started index = %d, want tasks.sliced first", sliced, started)
	}
	if !strings.Contains(stdout.String(), "task_ids: 0001,0002") {
		t.Fatalf("daemon did not report sliced task ids:\n%s", stdout.String())
	}
}
