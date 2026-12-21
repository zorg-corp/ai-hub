package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/scheduler"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

var (
	_ scheduler.TaskSource = (*store.FileTaskSource)(nil)
	_ fsm.EventSink        = (*store.JSONLFileSink)(nil)
)

func TestFileStoreWorkspaceFixture(t *testing.T) {
	t.Parallel()
	root := newWorkspace(t)
	source, err := store.NewFileTaskSource(root)
	if err != nil {
		t.Fatalf("new source: %v", err)
	}
	tasks, err := source.Tasks(context.Background(), "sprint-01")
	if err != nil {
		t.Fatalf("tasks: %v", err)
	}
	if len(tasks) != 3 {
		t.Fatalf("unexpected task count: %d", len(tasks))
	}
	writer, err := store.NewFileTaskWriter(root)
	if err != nil {
		t.Fatalf("new writer: %v", err)
	}
	patch := store.HeaderPatch{
		"status":       model.StatusReview,
		"active_agent": nil,
		"report_path":  ".ai-workspace/reports/sprint-01/coder/0001-alpha-final.md",
	}
	if err := writer.UpdateHeader(context.Background(), "sprint-01", "0001", patch); err != nil {
		t.Fatalf("update header: %v", err)
	}
	path := taskPath(root, "sprint-01", "coder", "0001-alpha.md")
	updated := readTaskFile(t, path)
	if updated.Header["status"] != "review" {
		t.Fatalf("unexpected status: %#v", updated.Header["status"])
	}
	if _, ok := updated.Header["active_agent"]; ok {
		t.Fatal("active_agent was not removed")
	}
	if updated.Header["report_path"] != ".ai-workspace/reports/sprint-01/coder/0001-alpha-final.md" {
		t.Fatalf("unexpected report path: %#v", updated.Header["report_path"])
	}
	if updated.Header["custom_field"] != "keep-me" {
		t.Fatalf("unknown field lost: %#v", updated.Header["custom_field"])
	}
	if _, ok := updated.Header["work_intervals"]; !ok {
		t.Fatal("work_intervals lost")
	}
	if updated.Header["duration_min"] != 10.0 {
		t.Fatalf("unexpected duration: %#v", updated.Header["duration_min"])
	}
	sink, err := store.NewJSONLFileSink(root, "ai-hub")
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	events := []model.Event{
		{
			Event:    store.EventStepStarted,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleCoder,
			Status:   model.StatusInProgress,
			Payload:  map[string]any{store.PayloadAttempts: 1},
		},
		{
			Event:    store.EventStepFinished,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleCoder,
			Status:   model.StatusReview,
			Payload:  map[string]any{store.PayloadAttempts: 1},
		},
		{
			Event:    store.EventStepStarted,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleTester,
			Status:   model.StatusInProgress,
			Payload:  map[string]any{store.PayloadMergeAttempts: 2},
		},
	}
	for _, event := range events {
		if err := sink.Emit(context.Background(), event); err != nil {
			t.Fatalf("emit event: %v", err)
		}
	}
	replay, err := sink.Replay(context.Background())
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if len(replay.Events) != len(events) {
		t.Fatalf("unexpected replay count: want %d, got %d", len(events), len(replay.Events))
	}
	progress := replay.Tasks["0001"]
	if progress.Attempts != 1 || progress.MergeAttempts != 2 {
		t.Fatalf("unexpected progress: %#v", progress)
	}
	if len(progress.UnfinishedRoles) != 1 || progress.UnfinishedRoles[0] != model.RoleTester {
		t.Fatalf("unexpected unfinished roles: %#v", progress.UnfinishedRoles)
	}
	for _, lockPath := range []string{
		filepath.Join(root, ".ai-workspace", ".locks", "sprint-01-0001.lock"),
		filepath.Join(root, ".ai-workspace", ".locks", "events.lock"),
	} {
		if _, err := os.Stat(lockPath); err != nil {
			t.Fatalf("lock file %s: %v", lockPath, err)
		}
	}
	tempFiles, err := filepath.Glob(filepath.Join(root, ".ai-workspace", "tasks", "sprint-01", "coder", ".task-*.tmp"))
	if err != nil {
		t.Fatalf("glob temporary files: %v", err)
	}
	if len(tempFiles) != 0 {
		t.Fatalf("temporary files left behind: %v", tempFiles)
	}
}
