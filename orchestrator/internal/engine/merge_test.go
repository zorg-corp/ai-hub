package engine_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type sequencedMerger struct {
	mu       sync.Mutex
	calls    int
	results  []engine.MergeResult
	fallback engine.MergeResult
}

func (merger *sequencedMerger) Merge(context.Context, model.SprintID, model.TaskID) (engine.MergeResult, error) {
	merger.mu.Lock()
	defer merger.mu.Unlock()
	index := merger.calls
	merger.calls++
	if index < len(merger.results) {
		return merger.results[index], nil
	}
	return merger.fallback, nil
}

func (merger *sequencedMerger) callCount() int {
	merger.mu.Lock()
	defer merger.mu.Unlock()
	return merger.calls
}

func TestMergeReworkBelowLimitResumesCoderAndReachesDone(t *testing.T) {
	t.Parallel()
	state := newMemoryState()
	state.statuses["0001"] = model.StatusPending
	agent := &scriptedAgent{handler: pipelineHandler(state)}
	merger := &sequencedMerger{results: []engine.MergeResult{
		{Outcome: engine.MergeRework, Failure: engine.MergeFailureConflict, Reason: "rebase conflict"},
		{Outcome: engine.MergeMerged},
	}}
	events := &memoryEvents{}
	config := testConfig()
	config.MaxMergeAttempts = 2
	engineUnderTest, err := engine.New(config, engine.Dependencies{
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
	wantRoles := []model.Role{
		model.RoleCoder,
		model.RoleTester,
		model.RoleSecurityReviewer,
		model.RoleReviewer,
		model.RoleCoder,
		model.RoleTester,
		model.RoleSecurityReviewer,
		model.RoleReviewer,
	}
	if roles := agent.roleList(); !reflect.DeepEqual(roles, wantRoles) {
		t.Fatalf("roles %v, want %v", roles, wantRoles)
	}
	if calls := merger.callCount(); calls != 2 {
		t.Fatalf("merge calls %d, want 2", calls)
	}
	if status, _ := state.Status(t.Context(), "sprint-01", "0001"); status != model.StatusDone {
		t.Fatalf("final status %s, want done", status)
	}
	finished := mergeFinishedEvents(events.snapshot(), "0001")
	if len(finished) != 2 {
		t.Fatalf("merge.finished events %d, want 2", len(finished))
	}
	if verdict := mergeFinishedVerdict(finished[0]); verdict != fsm.VerdictMergeConflict {
		t.Fatalf("first merge verdict %q, want %q", verdict, fsm.VerdictMergeConflict)
	}
	if finished[0].Status != model.StatusInProgress {
		t.Fatalf("first merge status %s, want in_progress", finished[0].Status)
	}
	if verdict := mergeFinishedVerdict(finished[1]); verdict != fsm.VerdictMergeSuccess {
		t.Fatalf("second merge verdict %q, want %q", verdict, fsm.VerdictMergeSuccess)
	}
	if finished[1].Status != model.StatusDone {
		t.Fatalf("second merge status %s, want done", finished[1].Status)
	}
}

func TestMergeReworkAtLimitBlocksAfterExactlyMaxAttempts(t *testing.T) {
	t.Parallel()
	state := newMemoryState()
	state.statuses["0001"] = model.StatusPending
	agent := &scriptedAgent{handler: pipelineHandler(state)}
	merger := &sequencedMerger{fallback: engine.MergeResult{
		Outcome: engine.MergeRework,
		Failure: engine.MergeFailureChecksFailed,
		Reason:  "checks failed",
	}}
	events := &memoryEvents{}
	config := testConfig()
	config.MaxMergeAttempts = 2
	engineUnderTest, err := engine.New(config, engine.Dependencies{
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
	if !errors.Is(err, engine.ErrIncomplete) {
		t.Fatalf("run engine error %v, want ErrIncomplete", err)
	}
	if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Blocked, want) {
		t.Fatalf("blocked %v, want %v", result.Blocked, want)
	}
	if calls := merger.callCount(); calls != 2 {
		t.Fatalf("merge calls %d, want 2", calls)
	}
	if status, _ := state.Status(t.Context(), "sprint-01", "0001"); status != model.StatusBlocked {
		t.Fatalf("final status %s, want blocked", status)
	}
	finished := mergeFinishedEvents(events.snapshot(), "0001")
	if len(finished) != 2 {
		t.Fatalf("merge.finished events %d, want 2", len(finished))
	}
	last := finished[len(finished)-1]
	if last.Status != model.StatusBlocked {
		t.Fatalf("final merge status %s, want blocked", last.Status)
	}
	if verdict := mergeFinishedVerdict(last); verdict != fsm.VerdictMergeChecksFailed {
		t.Fatalf("final merge verdict %q, want %q", verdict, fsm.VerdictMergeChecksFailed)
	}
	if attempts := payloadIntValue(last.Payload, engine.PayloadMergeAttempts); attempts != 2 {
		t.Fatalf("final merge attempts %d, want 2", attempts)
	}
}

func TestMergeReworkReplayResumesWithCoding(t *testing.T) {
	t.Parallel()
	state := newMemoryState()
	state.statuses["0001"] = model.StatusInProgress
	events := &memoryEvents{replay: []model.Event{
		{
			Event:    engine.EventStepFinished,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleCoder,
			Status:   model.StatusReview,
			Payload: map[string]any{
				engine.PayloadAttempts:      0,
				engine.PayloadMergeAttempts: 1,
			},
		},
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
		{
			Event:    engine.EventStepFinished,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleSecurityReviewer,
			Status:   model.StatusReview,
			Payload: map[string]any{
				engine.PayloadAttempts:      0,
				engine.PayloadMergeAttempts: 1,
				engine.PayloadVerdict:       fsm.VerdictApproved,
			},
		},
		{
			Event:    engine.EventStepFinished,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleReviewer,
			Status:   model.StatusReview,
			Payload: map[string]any{
				engine.PayloadAttempts:      0,
				engine.PayloadMergeAttempts: 1,
				engine.PayloadVerdict:       fsm.VerdictApproved,
			},
		},
		{
			Event:    engine.EventMergeStarted,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleCoder,
			Status:   model.StatusInProgress,
			Payload: map[string]any{
				engine.PayloadAttempts:      0,
				engine.PayloadMergeAttempts: 1,
			},
		},
		{
			Event:    engine.EventMergeFinished,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleCoder,
			Status:   model.StatusInProgress,
			Payload: map[string]any{
				engine.PayloadAttempts:      0,
				engine.PayloadMergeAttempts: 1,
				engine.PayloadVerdict:       fsm.VerdictMergeConflict,
				engine.PayloadReason:        "rebase conflict",
			},
		},
	}}
	agent := &scriptedAgent{handler: pipelineHandler(state)}
	merger := &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeMerged}}
	engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
		Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleCoder, model.StatusInProgress)}},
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
	emitted := events.snapshot()
	firstStep := firstStepEvent(emitted)
	if firstStep == nil {
		t.Fatal("engine emitted no step events after replay")
	}
	if firstStep.Event != engine.EventStepStarted || firstStep.Role != model.RoleCoder {
		t.Fatalf("first step after replay is %s/%s, want step.started/%s", firstStep.Event, firstStep.Role, model.RoleCoder)
	}
	started := findEvent(emitted, engine.EventMergeStarted)
	if started == nil {
		t.Fatal("merge.started event not found")
	}
	if attempts := payloadIntValue(started.Payload, engine.PayloadMergeAttempts); attempts != 2 {
		t.Fatalf("merge attempts after replay %d, want 2", attempts)
	}
}

func TestMergeCleanupWarningDoesNotBlock(t *testing.T) {
	t.Parallel()
	state := newMemoryState()
	state.statuses["0001"] = model.StatusPending
	agent := &scriptedAgent{handler: pipelineHandler(state)}
	merger := &fakeMerger{result: engine.MergeResult{
		Outcome: engine.MergeMerged,
		Reason:  "merge: cleanup after successful merge failed: worktree is dirty",
	}}
	events := &memoryEvents{}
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
	if status, _ := state.Status(t.Context(), "sprint-01", "0001"); status != model.StatusDone {
		t.Fatalf("final status %s, want done", status)
	}
	finished := mergeFinishedEvents(events.snapshot(), "0001")
	if len(finished) != 1 {
		t.Fatalf("merge.finished events %d, want 1", len(finished))
	}
	if finished[0].Status != model.StatusDone {
		t.Fatalf("merge.finished status %s, want done", finished[0].Status)
	}
	if verdict := mergeFinishedVerdict(finished[0]); verdict != fsm.VerdictMergeSuccess {
		t.Fatalf("merge.finished verdict %q, want %q", verdict, fsm.VerdictMergeSuccess)
	}
	reason, _ := finished[0].Payload[engine.PayloadReason].(string)
	if !strings.Contains(reason, "cleanup") {
		t.Fatalf("merge.finished reason = %q, want cleanup warning", reason)
	}
}

func mergeFinishedEvents(events []model.Event, task model.TaskID) []model.Event {
	result := make([]model.Event, 0, len(events))
	for _, event := range events {
		if event.Event == engine.EventMergeFinished && event.TaskID == task {
			result = append(result, event)
		}
	}
	return result
}

func firstStepEvent(events []model.Event) *model.Event {
	for index := range events {
		if events[index].Event == engine.EventStepStarted || events[index].Event == engine.EventMergeStarted {
			return &events[index]
		}
	}
	return nil
}

func mergeFinishedVerdict(event model.Event) string {
	value, _ := event.Payload[engine.PayloadVerdict].(string)
	return value
}
