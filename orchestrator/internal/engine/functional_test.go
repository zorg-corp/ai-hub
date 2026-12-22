package engine_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

func TestFunctionalPipelineReachesDone(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	source, writer, sink := newWorkspaceHarness(t, root)
	writeTaskFile(t, root, "0001", model.RoleCoder, model.StatusPending)
	state := storeState{source: source, writer: writer, root: root}
	events := storeEvents{sink: sink}
	agent := &scriptedAgent{handler: func(ctx context.Context, request engine.AgentRequest) error {
		switch request.Role {
		case model.RoleCoder:
			return writer.UpdateHeader(ctx, request.Sprint, request.Task, store.HeaderPatch{"status": model.StatusReview})
		case model.RoleTester:
			if err := writeVerdictFile(root, "sprint-01", "tester", string(request.Task), fsm.VerdictPass); err != nil {
				return err
			}
			return writer.UpdateHeader(ctx, request.Sprint, request.Task, store.HeaderPatch{"status": model.StatusReview})
		case model.RoleSecurityReviewer:
			if err := writeVerdictFile(root, "sprint-01", "security", string(request.Task), fsm.VerdictApproved); err != nil {
				return err
			}
			return writer.UpdateHeader(ctx, request.Sprint, request.Task, store.HeaderPatch{"status": model.StatusReview})
		case model.RoleReviewer:
			if err := writeVerdictFile(root, "sprint-01", "reviewer", string(request.Task), fsm.VerdictApproved); err != nil {
				return err
			}
			return writer.UpdateHeader(ctx, request.Sprint, request.Task, store.HeaderPatch{"status": model.StatusDone})
		default:
			return fmt.Errorf("unexpected role %s", request.Role)
		}
	}}
	merger := &fakeMerger{result: engine.MergeResult{Outcome: engine.MergeMerged}}
	engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
		Source:  source,
		State:   state,
		Events:  events,
		Agent:   agent,
		Sandbox: &fakeSandbox{dir: root},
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
	status, err := state.Status(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != model.StatusDone {
		t.Fatalf("final status %s, want done", status)
	}
	if calls := merger.callCount(); calls != 1 {
		t.Fatalf("merge calls %d, want 1", calls)
	}
	replayed, err := sink.Replay(t.Context())
	if err != nil {
		t.Fatalf("replay events: %v", err)
	}
	names := make(map[string]int)
	for _, event := range replayed.Events {
		names[event.Event]++
	}
	for _, name := range []string{engine.EventStepStarted, engine.EventStepFinished, engine.EventMergeStarted, engine.EventMergeFinished} {
		if names[name] == 0 {
			t.Fatalf("event %s not recorded", name)
		}
	}
	if merged := findEvent(replayed.Events, engine.EventMergeFinished); merged == nil {
		t.Fatal("merge.finished event not found")
	} else if merged.Status != model.StatusDone {
		t.Fatalf("merge.finished status %s, want done", merged.Status)
	}
}

func TestFunctionalStaleInProgressBlocks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	source, writer, sink := newWorkspaceHarness(t, root)
	writeTaskFile(t, root, "0001", model.RoleCoder, model.StatusInProgress)
	if err := sink.Emit(t.Context(), model.Event{
		Event:    engine.EventStepStarted,
		SprintID: "sprint-01",
		TaskID:   "0001",
		Role:     model.RoleCoder,
		Status:   model.StatusInProgress,
		Payload:  map[string]any{},
	}); err != nil {
		t.Fatalf("seed event: %v", err)
	}
	var calls atomic.Int32
	agent := &scriptedAgent{handler: func(context.Context, engine.AgentRequest) error {
		calls.Add(1)
		return nil
	}}
	state := storeState{source: source, writer: writer, root: root}
	engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
		Source:  source,
		State:   state,
		Events:  storeEvents{sink: sink},
		Agent:   agent,
		Sandbox: &fakeSandbox{dir: root},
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
	if calls.Load() != 0 {
		t.Fatalf("agent was called %d times, want 0", calls.Load())
	}
	status, err := state.Status(t.Context(), "sprint-01", "0001")
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != model.StatusBlocked {
		t.Fatalf("final status %s, want blocked", status)
	}
	replayed, err := sink.Replay(t.Context())
	if err != nil {
		t.Fatalf("replay events: %v", err)
	}
	blocked := findEvent(replayed.Events, engine.EventTaskBlocked)
	if blocked == nil {
		t.Fatal("task.blocked event not found")
	}
	reason, _ := blocked.Payload[engine.PayloadReason].(string)
	if !strings.Contains(reason, "stale") {
		t.Fatalf("blocked reason %q does not mention stale", reason)
	}
	if len(result.Failures) != 1 || !strings.Contains(result.Failures[0].Reason, "stale") {
		t.Fatalf("failures %v, want stale reason", result.Failures)
	}
}

func TestFunctionalBlockedTaskStopsDependents(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	source, writer, sink := newWorkspaceHarness(t, root)
	writeTaskFile(t, root, "0001", model.RoleCoder, model.StatusBlocked)
	writeTaskFile(t, root, "0002", model.RoleCoder, model.StatusPending, "0001")
	var calls atomic.Int32
	agent := &scriptedAgent{handler: func(context.Context, engine.AgentRequest) error {
		calls.Add(1)
		return nil
	}}
	state := storeState{source: source, writer: writer, root: root}
	engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
		Source:  source,
		State:   state,
		Events:  storeEvents{sink: sink},
		Agent:   agent,
		Sandbox: &fakeSandbox{dir: root},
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
	if want := []model.TaskID{"0002"}; !reflect.DeepEqual(result.Unreachable, want) {
		t.Fatalf("unreachable %v, want %v", result.Unreachable, want)
	}
	if calls.Load() != 0 {
		t.Fatalf("agent was called %d times, want 0", calls.Load())
	}
	if !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("error %q does not list unreachable tasks", err)
	}
}

func newWorkspaceHarness(t *testing.T, root string) (*store.FileTaskSource, *store.FileTaskWriter, *store.JSONLFileSink) {
	t.Helper()
	tasksDirectory := filepath.Join(root, ".ai-workspace", "tasks", "sprint-01", "coder")
	if err := os.MkdirAll(tasksDirectory, 0o755); err != nil {
		t.Fatalf("create tasks directory: %v", err)
	}
	source, err := store.NewFileTaskSource(root)
	if err != nil {
		t.Fatalf("create task source: %v", err)
	}
	writer, err := store.NewFileTaskWriter(root)
	if err != nil {
		t.Fatalf("create task writer: %v", err)
	}
	sink, err := store.NewJSONLFileSink(root, "engine-test")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	return source, writer, sink
}

func writeTaskFile(t *testing.T, root string, id string, role model.Role, status model.Status, dependsOn ...string) {
	t.Helper()
	var builder strings.Builder
	builder.WriteString("---\n")
	fmt.Fprintf(&builder, "id: %q\n", id)
	builder.WriteString("sprint: \"sprint-01\"\n")
	fmt.Fprintf(&builder, "title: %q\n", "Task "+id)
	fmt.Fprintf(&builder, "role: %q\n", role)
	fmt.Fprintf(&builder, "status: %q\n", status)
	builder.WriteString("target_apps: []\n")
	if len(dependsOn) == 0 {
		builder.WriteString("depends_on: []\n")
	} else {
		builder.WriteString("depends_on:\n")
		for _, dependency := range dependsOn {
			fmt.Fprintf(&builder, "  - %q\n", dependency)
		}
	}
	builder.WriteString("statement_path: \".ai-workspace/reports/sprint-01/statements/0001.md\"\n")
	fmt.Fprintf(&builder, "report_path: %q\n", ".ai-workspace/reports/sprint-01/coder/"+id+"-task.md")
	builder.WriteString("test_cases: []\n")
	builder.WriteString("---\n## Context\n")
	path := filepath.Join(root, ".ai-workspace", "tasks", "sprint-01", "coder", id+"-task.md")
	if err := os.WriteFile(path, []byte(builder.String()), 0o644); err != nil {
		t.Fatalf("write task file: %v", err)
	}
}

func writeVerdictFile(root string, sprint string, directory string, task string, verdict string) error {
	path := filepath.Join(root, ".ai-workspace", "reports", sprint, directory, task+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create verdict directory: %w", err)
	}
	content := fmt.Sprintf("---\ntask_id: %q\nsprint: %q\nrole: %q\nverdict: %q\ndate: %q\n---\n\n## 1. Вердикт\n", task, sprint, directory, verdict, "2026-12-21")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write verdict file: %w", err)
	}
	return nil
}
