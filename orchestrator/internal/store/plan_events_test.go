package store_test

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

func TestPlanEventsEmitAndReplay(t *testing.T) {
	t.Parallel()
	root := newWorkspace(t)
	sink, err := store.NewJSONLFileSink(root, "ai-hub")
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	ctx := context.Background()
	taskEvent := model.Event{
		Event:    store.EventStepStarted,
		SprintID: "sprint-01",
		TaskID:   "0001",
		Role:     model.RoleCoder,
		Status:   model.StatusInProgress,
		Payload:  map[string]any{store.PayloadAttempts: 1, store.PayloadMergeAttempts: 2},
	}
	if err := sink.Emit(ctx, taskEvent); err != nil {
		t.Fatalf("emit task event: %v", err)
	}
	before, err := sink.Replay(ctx)
	if err != nil {
		t.Fatalf("replay task event: %v", err)
	}
	planEvents := []model.Event{
		{
			Event:    model.PlanEventStatementSubmitted,
			SprintID: "sprint-02",
			Payload:  map[string]any{"statement": "0001", "statement_path": ".ai-workspace/reports/sprint-02/statements/0001.md"},
		},
		{
			Event:    model.PlanEventPlanReady,
			SprintID: "sprint-02",
			Payload:  map[string]any{"statement": "0001", "plan_path": "plans/0001.md", "session_id": "session-1", "iteration": 1, "questions": []any{}},
		},
		{
			Event:    model.PlanEventPlanFeedback,
			SprintID: "sprint-02",
			Payload:  map[string]any{"statement": "0001", "feedback_id": "fb-1", "approved": false},
		},
		{
			Event:    model.PlanEventPlanApproved,
			SprintID: "sprint-02",
			Payload:  map[string]any{"statement": "0001", "session_id": "session-1"},
		},
		{
			Event:    model.PlanEventTasksSliced,
			SprintID: "sprint-02",
			Payload:  map[string]any{"statement": "0001", "task_ids": []string{"0007", "0008"}},
		},
	}
	for _, event := range planEvents {
		if err := sink.Emit(ctx, event); err != nil {
			t.Fatalf("emit %s: %v", event.Event, err)
		}
	}
	after, err := sink.Replay(ctx)
	if err != nil {
		t.Fatalf("replay plan events: %v", err)
	}
	if len(after.Events) != len(planEvents)+1 {
		t.Fatalf("event count = %d, want %d", len(after.Events), len(planEvents)+1)
	}
	for index, event := range planEvents {
		got := after.Events[index+1]
		if got.Event != event.Event || got.SprintID != event.SprintID {
			t.Fatalf("event %d = %#v, want %q for %q", index+1, got, event.Event, event.SprintID)
		}
		if got.TaskID != "" || got.Role != "" || got.Status != "" {
			t.Fatalf("plan event %s has task fields: %#v", got.Event, got)
		}
	}
	if len(after.Tasks) != 1 {
		t.Fatalf("task count = %d, want 1", len(after.Tasks))
	}
	key := store.TaskKey{Sprint: "sprint-01", Task: "0001"}
	beforeProgress, ok := before.Tasks[key]
	if !ok {
		t.Fatalf("missing progress before plan events: %#v", before.Tasks)
	}
	afterProgress, ok := after.Tasks[key]
	if !ok {
		t.Fatalf("missing progress after plan events: %#v", after.Tasks)
	}
	if !reflect.DeepEqual(afterProgress, beforeProgress) {
		t.Fatalf("progress changed: got %#v, want %#v", afterProgress, beforeProgress)
	}
	for taskKey := range after.Tasks {
		if taskKey != key {
			t.Fatalf("unexpected task progress key: %#v", taskKey)
		}
	}
	data, err := os.ReadFile(eventsPath(root))
	if err != nil {
		t.Fatalf("read events file: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != len(planEvents)+1 {
		t.Fatalf("events file lines = %d, want %d", len(lines), len(planEvents)+1)
	}
}

func TestPlanEventsRejectTaskFields(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		event model.Event
	}{
		{
			name:  "task id",
			event: model.Event{Event: model.PlanEventPlanReady, SprintID: "sprint-02", TaskID: "0001", Payload: map[string]any{}},
		},
		{
			name:  "role",
			event: model.Event{Event: model.PlanEventPlanReady, SprintID: "sprint-02", Role: model.RoleCoder, Payload: map[string]any{}},
		},
		{
			name:  "status",
			event: model.Event{Event: model.PlanEventPlanReady, SprintID: "sprint-02", Status: model.StatusInProgress, Payload: map[string]any{}},
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			root := newWorkspace(t)
			sink, err := store.NewJSONLFileSink(root, "ai-hub")
			if err != nil {
				t.Fatalf("new sink: %v", err)
			}
			if err := sink.Emit(context.Background(), testCase.event); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}
