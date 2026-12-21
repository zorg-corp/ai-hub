package engine_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestVerdictMappingAndAttemptsRestore(t *testing.T) {
	t.Parallel()

	t.Run("happy path maps verdicts to next steps", func(t *testing.T) {
		t.Parallel()
		state := newMemoryState()
		state.statuses["0001"] = model.StatusPending
		events := &memoryEvents{replay: []model.Event{
			{
				Event:    engine.EventStepFinished,
				SprintID: "sprint-01",
				TaskID:   "0001",
				Role:     model.RoleTester,
				Status:   model.StatusReview,
				Payload: map[string]any{
					engine.PayloadAttempts:      0,
					engine.PayloadMergeAttempts: 1,
					engine.PayloadVerdict:       fsm.VerdictPass,
				},
			},
		}}
		agent := &scriptedAgent{handler: pipelineHandler(state)}
		merger := &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeMerged}}
		engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
			Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleCoder, model.StatusPending)}},
			State:   state,
			Events:  events,
			Agent:   agent,
			Sandbox: &fakeSandbox{dir: t.TempDir()},
			Merger:  merger,
		})
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		result, err := engineUnderTest.Run(t.Context())
		if err != nil {
			t.Fatalf("run engine: %v", err)
		}
		if !result.OK() {
			t.Fatalf("result is not ok: %v", result.Err())
		}
		if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Completed, want) {
			t.Fatalf("completed %v, want %v", result.Completed, want)
		}
		wantRoles := []model.Role{model.RoleCoder, model.RoleTester, model.RoleSecurityReviewer, model.RoleReviewer}
		if roles := agent.roleList(); !reflect.DeepEqual(roles, wantRoles) {
			t.Fatalf("roles %v, want %v", roles, wantRoles)
		}
		if calls := merger.callCount(); calls != 1 {
			t.Fatalf("merge calls %d, want 1", calls)
		}
		if status, _ := state.Status(t.Context(), "sprint-01", "0001"); status != model.StatusDone {
			t.Fatalf("final status %s, want done", status)
		}
		eventsList := events.snapshot()
		if merged := findEvent(eventsList, engine.EventMergeStarted); merged == nil {
			t.Fatal("merge.started event not found")
		} else if got := payloadIntValue(merged.Payload, engine.PayloadMergeAttempts); got != 2 {
			t.Fatalf("merge attempts %d, want 2", got)
		}
		if finished := findEvent(eventsList, engine.EventMergeFinished); finished == nil {
			t.Fatal("merge.finished event not found")
		} else if finished.Status != model.StatusDone {
			t.Fatalf("merge.finished status %s, want done", finished.Status)
		}
		assertFinishedVerdict(t, eventsList, model.RoleTester, fsm.VerdictPass)
		assertFinishedVerdict(t, eventsList, model.RoleSecurityReviewer, fsm.VerdictApproved)
		assertFinishedVerdict(t, eventsList, model.RoleReviewer, fsm.VerdictApproved)
	})

	t.Run("attempts restored from replay and filtered by sprint", func(t *testing.T) {
		t.Parallel()
		state := newMemoryState()
		state.statuses["0001"] = model.StatusPending
		events := &memoryEvents{replay: []model.Event{
			{
				Event:    engine.EventStepFinished,
				SprintID: "sprint-01",
				TaskID:   "0001",
				Role:     model.RoleTester,
				Status:   model.StatusBlocked,
				Payload: map[string]any{
					engine.PayloadAttempts:      2,
					engine.PayloadMergeAttempts: 1,
					engine.PayloadVerdict:       fsm.VerdictFail,
				},
			},
			{
				Event:    engine.EventStepFinished,
				SprintID: "sprint-02",
				TaskID:   "0001",
				Role:     model.RoleTester,
				Status:   model.StatusBlocked,
				Payload: map[string]any{
					engine.PayloadAttempts:      9,
					engine.PayloadMergeAttempts: 9,
					engine.PayloadVerdict:       fsm.VerdictFail,
				},
			},
		}}
		agent := &scriptedAgent{handler: func(ctx context.Context, request engine.AgentRequest) error {
			switch request.Role {
			case model.RoleCoder:
				return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
			case model.RoleTester:
				state.setVerdict(request.Sprint, request.Task, request.Role, fsm.VerdictFail)
				return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusBlocked)
			default:
				return fmt.Errorf("unexpected role %s", request.Role)
			}
		}}
		engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
			Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleCoder, model.StatusPending)}},
			State:   state,
			Events:  events,
			Agent:   agent,
			Sandbox: &fakeSandbox{dir: t.TempDir()},
			Merger:  &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeMerged}},
		})
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		result, err := engineUnderTest.Run(t.Context())
		if !errors.Is(err, engine.ErrIncomplete) {
			t.Fatalf("run engine error %v, want ErrIncomplete", err)
		}
		if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Blocked, want) {
			t.Fatalf("blocked %v, want %v", result.Blocked, want)
		}
		wantRoles := []model.Role{model.RoleCoder, model.RoleTester}
		if roles := agent.roleList(); !reflect.DeepEqual(roles, wantRoles) {
			t.Fatalf("roles %v, want %v", roles, wantRoles)
		}
		eventsList := events.snapshot()
		if started := findRoleEvent(eventsList, engine.EventStepStarted, model.RoleCoder); started == nil {
			t.Fatal("coder step.started event not found")
		} else if got := payloadIntValue(started.Payload, engine.PayloadAttempts); got != 2 {
			t.Fatalf("coder started with attempts %d, want 2", got)
		}
		if finished := findRoleEvent(eventsList, engine.EventStepFinished, model.RoleTester); finished == nil {
			t.Fatal("tester step.finished event not found")
		} else if got := payloadIntValue(finished.Payload, engine.PayloadAttempts); got != 3 {
			t.Fatalf("tester finished with attempts %d, want 3", got)
		}
		for _, event := range eventsList {
			if event.SprintID != "sprint-01" {
				t.Fatalf("event %s published for sprint %s", event.Event, event.SprintID)
			}
		}
	})

	t.Run("missing verdict blocks the task", func(t *testing.T) {
		t.Parallel()
		state := newMemoryState()
		state.statuses["0001"] = model.StatusPending
		agent := &scriptedAgent{handler: func(ctx context.Context, request engine.AgentRequest) error {
			switch request.Role {
			case model.RoleCoder:
				return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
			case model.RoleTester:
				return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
			default:
				return fmt.Errorf("unexpected role %s", request.Role)
			}
		}}
		engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
			Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleCoder, model.StatusPending)}},
			State:   state,
			Events:  &memoryEvents{},
			Agent:   agent,
			Sandbox: &fakeSandbox{dir: t.TempDir()},
			Merger:  &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeMerged}},
		})
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		result, err := engineUnderTest.Run(t.Context())
		if !errors.Is(err, engine.ErrIncomplete) {
			t.Fatalf("run engine error %v, want ErrIncomplete", err)
		}
		if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Blocked, want) {
			t.Fatalf("blocked %v, want %v", result.Blocked, want)
		}
		if len(result.Failures) != 1 || !strings.Contains(result.Failures[0].Reason, "verdict") {
			t.Fatalf("failures %v, want verdict reason", result.Failures)
		}
		if status, _ := state.Status(t.Context(), "sprint-01", "0001"); status != model.StatusBlocked {
			t.Fatalf("final status %s, want blocked", status)
		}
	})

	t.Run("invalid verdict blocks the task", func(t *testing.T) {
		t.Parallel()
		state := newMemoryState()
		state.statuses["0001"] = model.StatusPending
		agent := &scriptedAgent{handler: func(ctx context.Context, request engine.AgentRequest) error {
			switch request.Role {
			case model.RoleCoder:
				return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
			case model.RoleTester:
				state.setVerdict(request.Sprint, request.Task, request.Role, "maybe")
				return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
			default:
				return fmt.Errorf("unexpected role %s", request.Role)
			}
		}}
		engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
			Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleCoder, model.StatusPending)}},
			State:   state,
			Events:  &memoryEvents{},
			Agent:   agent,
			Sandbox: &fakeSandbox{dir: t.TempDir()},
			Merger:  &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeMerged}},
		})
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		result, err := engineUnderTest.Run(t.Context())
		if !errors.Is(err, engine.ErrIncomplete) {
			t.Fatalf("run engine error %v, want ErrIncomplete", err)
		}
		if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Blocked, want) {
			t.Fatalf("blocked %v, want %v", result.Blocked, want)
		}
		if len(result.Failures) != 1 || !strings.Contains(result.Failures[0].Reason, "invalid") {
			t.Fatalf("failures %v, want invalid verdict reason", result.Failures)
		}
		if status, _ := state.Status(t.Context(), "sprint-01", "0001"); status != model.StatusBlocked {
			t.Fatalf("final status %s, want blocked", status)
		}
		wantRoles := []model.Role{model.RoleCoder, model.RoleTester}
		if roles := agent.roleList(); !reflect.DeepEqual(roles, wantRoles) {
			t.Fatalf("roles %v, want %v", roles, wantRoles)
		}
	})

	t.Run("tester task reworks through coding role from fsm state", func(t *testing.T) {
		t.Parallel()
		state := newMemoryState()
		state.statuses["0001"] = model.StatusPending
		agent := &scriptedAgent{handler: func(ctx context.Context, request engine.AgentRequest) error {
			switch request.Role {
			case model.RoleTester:
				state.setVerdict(request.Sprint, request.Task, request.Role, fsm.VerdictFail)
				return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusBlocked)
			case model.RoleCoder:
				return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
			default:
				return fmt.Errorf("unexpected role %s", request.Role)
			}
		}}
		config := testConfig()
		config.MaxAttempts = 2
		engineUnderTest, err := engine.New(config, engine.Dependencies{
			Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleTester, model.StatusPending)}},
			State:   state,
			Events:  &memoryEvents{},
			Agent:   agent,
			Sandbox: &fakeSandbox{dir: t.TempDir()},
			Merger:  &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeMerged}},
		})
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		result, err := engineUnderTest.Run(t.Context())
		if !errors.Is(err, engine.ErrIncomplete) {
			t.Fatalf("run engine error %v, want ErrIncomplete", err)
		}
		if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Blocked, want) {
			t.Fatalf("blocked %v, want %v", result.Blocked, want)
		}
		wantRoles := []model.Role{model.RoleTester, model.RoleCoder, model.RoleTester}
		if roles := agent.roleList(); !reflect.DeepEqual(roles, wantRoles) {
			t.Fatalf("roles %v, want %v", roles, wantRoles)
		}
	})

	t.Run("merge failure blocks the task", func(t *testing.T) {
		t.Parallel()
		state := newMemoryState()
		state.statuses["0001"] = model.StatusPending
		agent := &scriptedAgent{handler: pipelineHandler(state)}
		merger := &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeBlocked, Reason: "merge conflict"}}
		engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
			Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleCoder, model.StatusPending)}},
			State:   state,
			Events:  &memoryEvents{},
			Agent:   agent,
			Sandbox: &fakeSandbox{dir: t.TempDir()},
			Merger:  merger,
		})
		if err != nil {
			t.Fatalf("create engine: %v", err)
		}
		result, err := engineUnderTest.Run(t.Context())
		if !errors.Is(err, engine.ErrIncomplete) {
			t.Fatalf("run engine error %v, want ErrIncomplete", err)
		}
		if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Blocked, want) {
			t.Fatalf("blocked %v, want %v", result.Blocked, want)
		}
		if len(result.Failures) != 1 || result.Failures[0].Reason != "merge conflict" {
			t.Fatalf("failures %v, want merge conflict reason", result.Failures)
		}
		if status, _ := state.Status(t.Context(), "sprint-01", "0001"); status != model.StatusBlocked {
			t.Fatalf("final status %s, want blocked", status)
		}
	})
}

func TestStepsSerializedPerTask(t *testing.T) {
	t.Parallel()
	state := newMemoryState()
	state.statuses["0001"] = model.StatusPending
	state.statuses["0002"] = model.StatusPending

	var mu sync.Mutex
	active := make(map[model.TaskID]int)
	peak := make(map[model.TaskID]int)
	agent := &scriptedAgent{handler: func(ctx context.Context, request engine.AgentRequest) error {
		mu.Lock()
		active[request.Task]++
		if active[request.Task] > peak[request.Task] {
			peak[request.Task] = active[request.Task]
		}
		mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		mu.Lock()
		active[request.Task]--
		mu.Unlock()
		switch request.Role {
		case model.RoleCoder:
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
		case model.RoleTester:
			state.setVerdict(request.Sprint, request.Task, request.Role, fsm.VerdictPass)
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
		case model.RoleSecurityReviewer:
			state.setVerdict(request.Sprint, request.Task, request.Role, fsm.VerdictApproved)
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
		case model.RoleReviewer:
			state.setVerdict(request.Sprint, request.Task, request.Role, fsm.VerdictApproved)
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusDone)
		default:
			return fmt.Errorf("unexpected role %s", request.Role)
		}
	}}
	config := testConfig()
	config.MaxWorkers = 2
	engineUnderTest, err := engine.New(config, engine.Dependencies{
		Source: &fakeSource{tasks: []model.Task{
			newTask("0001", model.RoleCoder, model.StatusPending),
			newTask("0002", model.RoleCoder, model.StatusPending),
		}},
		State:   state,
		Events:  &memoryEvents{},
		Agent:   agent,
		Sandbox: &fakeSandbox{dir: t.TempDir()},
		Merger:  &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeMerged}},
	})
	if err != nil {
		t.Fatalf("create engine: %v", err)
	}
	result, err := engineUnderTest.Run(t.Context())
	if err != nil {
		t.Fatalf("run engine: %v", err)
	}
	if !result.OK() {
		t.Fatalf("result is not ok: %v", result.Err())
	}
	mu.Lock()
	defer mu.Unlock()
	for _, id := range []model.TaskID{"0001", "0002"} {
		if peak[id] != 1 {
			t.Fatalf("task %s peak concurrency %d, want 1", id, peak[id])
		}
	}
}

func pipelineHandler(state *memoryState) func(ctx context.Context, request engine.AgentRequest) error {
	return func(ctx context.Context, request engine.AgentRequest) error {
		switch request.Role {
		case model.RoleCoder:
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
		case model.RoleTester:
			state.setVerdict(request.Sprint, request.Task, request.Role, fsm.VerdictPass)
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
		case model.RoleSecurityReviewer:
			state.setVerdict(request.Sprint, request.Task, request.Role, fsm.VerdictApproved)
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
		case model.RoleReviewer:
			state.setVerdict(request.Sprint, request.Task, request.Role, fsm.VerdictApproved)
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusDone)
		default:
			return fmt.Errorf("unexpected role %s", request.Role)
		}
	}
}

func findEvent(events []model.Event, name string) *model.Event {
	for index := range events {
		if events[index].Event == name {
			return &events[index]
		}
	}
	return nil
}

func findRoleEvent(events []model.Event, name string, role model.Role) *model.Event {
	for index := range events {
		if events[index].Event == name && events[index].Role == role {
			return &events[index]
		}
	}
	return nil
}

func payloadIntValue(payload map[string]any, key string) int {
	value, ok := payload[key]
	if !ok {
		return 0
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}

func assertFinishedVerdict(t *testing.T, events []model.Event, role model.Role, verdict string) {
	t.Helper()
	event := findRoleEvent(events, engine.EventStepFinished, role)
	if event == nil {
		t.Fatalf("step.finished event for role %s not found", role)
	}
	if got, _ := event.Payload[engine.PayloadVerdict].(string); got != verdict {
		t.Fatalf("verdict for role %s is %q, want %q", role, got, verdict)
	}
}
