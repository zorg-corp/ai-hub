package store_test

import (
	"context"
	"maps"
	"reflect"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

func TestUpdateHeaderPreservesFields(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		taskID model.TaskID
		file   string
		patch  store.HeaderPatch
	}{
		{
			name:   "status changes only target key",
			taskID: "0001",
			file:   "0001-alpha.md",
			patch:  store.HeaderPatch{"status": model.StatusReview},
		},
		{
			name:   "report path changes only target key",
			taskID: "0001",
			file:   "0001-alpha.md",
			patch:  store.HeaderPatch{"report_path": ".ai-workspace/reports/sprint-01/coder/0001-alpha-review.md"},
		},
		{
			name:   "active agent removed",
			taskID: "0001",
			file:   "0001-alpha.md",
			patch:  store.HeaderPatch{"active_agent": nil},
		},
		{
			name:   "active agent set",
			taskID: "0001",
			file:   "0001-alpha.md",
			patch:  store.HeaderPatch{"active_agent": "core-workflow:reviewer", "status": model.StatusInProgress},
		},
		{
			name:   "unknown key added",
			taskID: "0001",
			file:   "0001-alpha.md",
			patch:  store.HeaderPatch{"review_note": "looks good"},
		},
		{
			name:   "nested unknown key preserved",
			taskID: "0002",
			file:   "0002-beta.md",
			patch:  store.HeaderPatch{"status": model.StatusDone},
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			root := newWorkspace(t)
			path := taskPath(root, "sprint-01", "coder", testCase.file)
			original := readTaskFile(t, path)
			writer, err := store.NewFileTaskWriter(root)
			if err != nil {
				t.Fatalf("new writer: %v", err)
			}
			if err := writer.UpdateHeader(context.Background(), "sprint-01", testCase.taskID, testCase.patch); err != nil {
				t.Fatalf("update header: %v", err)
			}
			updated := readTaskFile(t, path)
			expected := maps.Clone(original.Header)
			for key, value := range testCase.patch {
				if value == nil {
					delete(expected, key)
					continue
				}
				expected[key] = expectedPatchValue(value)
			}
			if !reflect.DeepEqual(expected, updated.Header) {
				t.Fatalf("header changed unexpectedly:\nwant: %#v\ngot:  %#v", expected, updated.Header)
			}
			if updated.Body != original.Body {
				t.Fatalf("body changed:\nwant: %q\ngot:  %q", original.Body, updated.Body)
			}
		})
	}
}

func TestUpdateHeaderRejectsInvalidPatch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		patch store.HeaderPatch
	}{
		{name: "empty key", patch: store.HeaderPatch{"": "value"}},
		{name: "invalid status", patch: store.HeaderPatch{"status": "unknown"}},
		{name: "status removed", patch: store.HeaderPatch{"status": nil}},
		{name: "status wrong type", patch: store.HeaderPatch{"status": 42}},
		{name: "active agent wrong type", patch: store.HeaderPatch{"active_agent": 42}},
		{name: "id removed", patch: store.HeaderPatch{"id": nil}},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			root := newWorkspace(t)
			writer, err := store.NewFileTaskWriter(root)
			if err != nil {
				t.Fatalf("new writer: %v", err)
			}
			if err := writer.UpdateHeader(context.Background(), "sprint-01", "0001", testCase.patch); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func TestUpdateHeaderErrors(t *testing.T) {
	t.Parallel()
	root := newWorkspace(t)
	writer, err := store.NewFileTaskWriter(root)
	if err != nil {
		t.Fatalf("new writer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cases := []struct {
		name   string
		ctx    context.Context
		sprint model.SprintID
		taskID model.TaskID
	}{
		{name: "missing task", ctx: context.Background(), sprint: "sprint-01", taskID: "0999"},
		{name: "wrong sprint", ctx: context.Background(), sprint: "sprint-02", taskID: "0001"},
		{name: "invalid sprint", ctx: context.Background(), sprint: "sprint-1", taskID: "0001"},
		{name: "invalid task id", ctx: context.Background(), sprint: "sprint-01", taskID: "1"},
		{name: "canceled context", ctx: ctx, sprint: "sprint-01", taskID: "0001"},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if err := writer.UpdateHeader(testCase.ctx, testCase.sprint, testCase.taskID, store.HeaderPatch{"status": model.StatusReview}); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func expectedPatchValue(value any) any {
	switch typed := value.(type) {
	case model.Status:
		return string(typed)
	default:
		return value
	}
}
