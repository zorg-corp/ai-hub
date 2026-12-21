package store_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

func TestJSONLFileSinkEmit(t *testing.T) {
	t.Parallel()
	root := newWorkspace(t)
	sink, err := store.NewJSONLFileSink(root, "ai-hub")
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		event := model.Event{
			Event:    store.EventStepStarted,
			SprintID: "sprint-01",
			TaskID:   "0001",
			Role:     model.RoleCoder,
			Status:   model.StatusInProgress,
		}
		if err := sink.Emit(context.Background(), event); err != nil {
			t.Fatalf("emit event: %v", err)
		}
	}
	data, err := os.ReadFile(eventsPath(root))
	if err != nil {
		t.Fatalf("read events file: %v", err)
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		t.Fatal("events file does not end with newline")
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("unexpected line count: %d", len(lines))
	}
	eventIDs := make(map[string]struct{}, len(lines))
	for _, line := range lines {
		var event model.Event
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decode event line: %v", err)
		}
		if event.SchemaVersion != store.CurrentSchemaVersion {
			t.Fatalf("unexpected schema version: %d", event.SchemaVersion)
		}
		if event.EventID == "" || event.Event == "" || event.ProjectID != "ai-hub" {
			t.Fatalf("missing required event fields: %#v", event)
		}
		if event.Payload == nil {
			t.Fatal("payload is nil")
		}
		if event.Timestamp.IsZero() {
			t.Fatal("timestamp is zero")
		}
		eventIDs[event.EventID] = struct{}{}
	}
	if len(eventIDs) != 2 {
		t.Fatalf("event ids are not unique: %v", eventIDs)
	}
	replay, err := sink.Replay(context.Background())
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if len(replay.Events) != 2 {
		t.Fatalf("unexpected replayed events: %d", len(replay.Events))
	}
	progress := replay.Tasks["0001"]
	if !reflect.DeepEqual(progress.UnfinishedRoles, []model.Role{model.RoleCoder}) {
		t.Fatalf("unexpected unfinished roles: %#v", progress.UnfinishedRoles)
	}
	for _, path := range []string{
		filepath.Join(root, ".ai-workspace", ".locks", "events.lock"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("lock file %s: %v", path, err)
		}
	}
}

func TestReplayJSONL(t *testing.T) {
	t.Parallel()
	fixed := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	started := model.Event{
		SchemaVersion: 1,
		EventID:       "e1",
		Event:         store.EventStepStarted,
		ProjectID:     "ai-hub",
		SprintID:      "sprint-01",
		TaskID:        "0001",
		Role:          model.RoleCoder,
		Status:        model.StatusInProgress,
		Payload:       map[string]any{store.PayloadAttempts: 1},
		Timestamp:     fixed,
	}
	finished := model.Event{
		SchemaVersion: 1,
		EventID:       "e2",
		Event:         store.EventStepFinished,
		ProjectID:     "ai-hub",
		SprintID:      "sprint-01",
		TaskID:        "0001",
		Role:          model.RoleCoder,
		Status:        model.StatusReview,
		Payload:       map[string]any{store.PayloadAttempts: 2},
		Timestamp:     fixed,
	}
	testerStarted := model.Event{
		SchemaVersion: 1,
		EventID:       "e3",
		Event:         store.EventStepStarted,
		ProjectID:     "ai-hub",
		SprintID:      "sprint-01",
		TaskID:        "0001",
		Role:          model.RoleTester,
		Status:        model.StatusInProgress,
		Payload:       map[string]any{},
		Timestamp:     fixed,
	}
	mergeStarted := model.Event{
		SchemaVersion: 1,
		EventID:       "e4",
		Event:         store.EventStepStarted,
		ProjectID:     "ai-hub",
		SprintID:      "sprint-01",
		TaskID:        "0001",
		Role:          model.RoleReviewer,
		Status:        model.StatusInProgress,
		Payload:       map[string]any{store.PayloadMergeAttempts: 2},
		Timestamp:     fixed,
	}
	missingPayload := model.Event{
		SchemaVersion: 1,
		EventID:       "e5",
		Event:         store.EventStepStarted,
		ProjectID:     "ai-hub",
		SprintID:      "sprint-01",
		TaskID:        "0001",
		Role:          model.RoleCoder,
		Status:        model.StatusInProgress,
		Timestamp:     fixed,
	}
	cases := []struct {
		name           string
		input          func() string
		cancel         bool
		wantEvents     int
		wantAttempts   int
		wantMerge      int
		wantUnfinished []model.Role
		wantErr        bool
	}{
		{
			name:       "complete events",
			input:      func() string { return marshalEvents(t, started, finished) },
			wantEvents: 2, wantAttempts: 2,
		},
		{
			name:       "unfinished step detected",
			input:      func() string { return marshalEvents(t, started, finished, testerStarted) },
			wantEvents: 3, wantAttempts: 2, wantUnfinished: []model.Role{model.RoleTester},
		},
		{
			name:       "truncated last line discarded",
			input:      func() string { return marshalEvents(t, started) + `{"schema_version":1,"event":"step.` },
			wantEvents: 1, wantAttempts: 1, wantUnfinished: []model.Role{model.RoleCoder},
		},
		{
			name: "complete json without trailing newline discarded",
			input: func() string {
				return marshalEvents(t, started) + strings.TrimSuffix(marshalEvent(t, finished), "\n")
			},
			wantEvents: 1, wantAttempts: 1, wantUnfinished: []model.Role{model.RoleCoder},
		},
		{
			name: "invalid middle line",
			input: func() string {
				return marshalEvents(t, started) + "not-json\n" + marshalEvents(t, finished)
			},
			wantErr: true,
		},
		{
			name:    "missing payload",
			input:   func() string { return marshalEvents(t, missingPayload) },
			wantErr: true,
		},
		{
			name:           "merge attempts restored",
			input:          func() string { return marshalEvents(t, mergeStarted) },
			wantEvents:     1,
			wantMerge:      2,
			wantUnfinished: []model.Role{model.RoleReviewer},
		},
		{
			name:       "blank line ignored",
			input:      func() string { return marshalEvents(t, started) + "\n" + marshalEvents(t, finished) },
			wantEvents: 2, wantAttempts: 2,
		},
		{
			name:    "empty input",
			input:   func() string { return "" },
			wantErr: false,
		},
		{
			name:    "canceled context",
			input:   func() string { return marshalEvents(t, started) },
			cancel:  true,
			wantErr: true,
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			if testCase.cancel {
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = canceled
			}
			result, err := store.ReplayJSONL(ctx, strings.NewReader(testCase.input()))
			if testCase.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("replay: %v", err)
			}
			if len(result.Events) != testCase.wantEvents {
				t.Fatalf("unexpected event count: want %d, got %d", testCase.wantEvents, len(result.Events))
			}
			if testCase.wantEvents == 0 {
				return
			}
			progress := result.Tasks["0001"]
			if progress.Attempts != testCase.wantAttempts {
				t.Fatalf("unexpected attempts: want %d, got %d", testCase.wantAttempts, progress.Attempts)
			}
			if progress.MergeAttempts != testCase.wantMerge {
				t.Fatalf("unexpected merge attempts: want %d, got %d", testCase.wantMerge, progress.MergeAttempts)
			}
			if !reflect.DeepEqual(progress.UnfinishedRoles, testCase.wantUnfinished) {
				t.Fatalf("unexpected unfinished roles: want %#v, got %#v", testCase.wantUnfinished, progress.UnfinishedRoles)
			}
		})
	}
}

func marshalEvents(t *testing.T, events ...model.Event) string {
	t.Helper()
	var builder strings.Builder
	for _, event := range events {
		builder.WriteString(marshalEvent(t, event))
	}
	return builder.String()
}

func marshalEvent(t *testing.T, event model.Event) string {
	t.Helper()
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	return string(data) + "\n"
}
