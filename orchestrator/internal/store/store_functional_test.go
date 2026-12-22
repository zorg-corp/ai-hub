package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	progress := replay.Tasks[store.TaskKey{Sprint: "sprint-01", Task: "0001"}]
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

func TestUpdateHeaderWritesCanonicalLockOnly(t *testing.T) {
	t.Parallel()
	root := newWorkspace(t)
	writer, err := store.NewFileTaskWriter(root)
	if err != nil {
		t.Fatalf("new writer: %v", err)
	}
	if err := writer.UpdateHeader(context.Background(), "sprint-01", "0001", store.HeaderPatch{"status": model.StatusReview}); err != nil {
		t.Fatalf("update header: %v", err)
	}
	canonical := filepath.Join(root, ".ai-workspace", ".locks", "sprint-01-0001.lock")
	if _, err := os.Stat(canonical); err != nil {
		t.Fatalf("canonical lock %s: %v", canonical, err)
	}
	legacy := taskPath(root, "sprint-01", "coder", "0001-alpha.md") + ".lock"
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy lock %s exists or stat failed: %v", legacy, err)
	}
}

func TestEmitConcurrentWritesSingleLinePerEvent(t *testing.T) {
	t.Parallel()
	root := newWorkspace(t)
	sink, err := store.NewJSONLFileSink(root, "ai-hub")
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	const workers = 16
	var waitGroup sync.WaitGroup
	errs := make(chan error, workers)
	for index := 0; index < workers; index++ {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			event := model.Event{
				Event:    store.EventStepStarted,
				SprintID: "sprint-01",
				TaskID:   "0001",
				Role:     model.RoleCoder,
				Status:   model.StatusInProgress,
			}
			errs <- sink.Emit(context.Background(), event)
		}()
	}
	waitGroup.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent emit: %v", err)
		}
	}
	data, err := os.ReadFile(eventsPath(root))
	if err != nil {
		t.Fatalf("read events file: %v", err)
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Fatal("events file does not end with newline")
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != workers {
		t.Fatalf("unexpected line count: want %d, got %d", workers, len(lines))
	}
	eventIDs := make(map[string]struct{}, workers)
	for index, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatalf("line %d is not valid json: %q", index+1, line)
		}
		var event model.Event
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decode line %d: %v", index+1, err)
		}
		if event.EventID == "" || event.Event == "" || event.ProjectID != "ai-hub" {
			t.Fatalf("missing required event fields on line %d: %#v", index+1, event)
		}
		eventIDs[event.EventID] = struct{}{}
	}
	if len(eventIDs) != workers {
		t.Fatalf("event ids are not unique: %d", len(eventIDs))
	}
	replay, err := sink.Replay(context.Background())
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if len(replay.Events) != workers {
		t.Fatalf("unexpected replayed events: want %d, got %d", workers, len(replay.Events))
	}
}
