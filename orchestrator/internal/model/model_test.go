package model_test

import (
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestSprintIDValidate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		value   model.SprintID
		wantErr bool
	}{
		{name: "minimum width", value: "sprint-01"},
		{name: "two digits", value: "sprint-42"},
		{name: "three digits", value: "sprint-123"},
		{name: "single digit", value: "sprint-1", wantErr: true},
		{name: "empty", value: "", wantErr: true},
		{name: "uppercase prefix", value: "Sprint-01", wantErr: true},
		{name: "suffix", value: "sprint-01x", wantErr: true},
		{name: "traversal", value: "sprint-01/../sprint-02", wantErr: true},
		{name: "space", value: "sprint- 01", wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.value.Validate()
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %q", tc.value)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.value, err)
			}
		})
	}
}

func TestTaskIDValidate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		value   model.TaskID
		wantErr bool
	}{
		{name: "four digits", value: "0001"},
		{name: "multiple digits", value: "123456"},
		{name: "three digits", value: "123", wantErr: true},
		{name: "empty", value: "", wantErr: true},
		{name: "letter", value: "000a", wantErr: true},
		{name: "negative", value: "-001", wantErr: true},
		{name: "traversal", value: "../0001", wantErr: true},
		{name: "slash", value: "0001/0002", wantErr: true},
		{name: "non ascii digits", value: "٠٠٠١", wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.value.Validate()
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %q", tc.value)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.value, err)
			}
		})
	}
}

func TestParseTaskRef(t *testing.T) {
	t.Parallel()
	sprint := model.SprintID("sprint-01")
	cases := []struct {
		name    string
		ref     string
		want    model.TaskID
		wantErr bool
	}{
		{name: "valid", ref: "sprint-01/0001", want: "0001"},
		{name: "long task id", ref: "sprint-01/12345", want: "12345"},
		{name: "foreign sprint", ref: "sprint-02/0001", wantErr: true},
		{name: "foreign sprint prefix", ref: "sprint-010/0001", wantErr: true},
		{name: "parent traversal", ref: "sprint-01/../0001", wantErr: true},
		{name: "leading traversal", ref: "../sprint-01/0001", wantErr: true},
		{name: "absolute", ref: "/sprint-01/0001", wantErr: true},
		{name: "backslash", ref: `sprint-01\0001`, wantErr: true},
		{name: "extra segment", ref: "sprint-01/0001/extra", wantErr: true},
		{name: "double slash", ref: "sprint-01//0001", wantErr: true},
		{name: "dot segment", ref: "sprint-01/./0001", wantErr: true},
		{name: "trailing parent", ref: "sprint-01/0001/..", wantErr: true},
		{name: "short task id", ref: "sprint-01/001", wantErr: true},
		{name: "missing sprint", ref: "0001", wantErr: true},
		{name: "empty", ref: "", wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := model.ParseTaskRef(sprint, tc.ref)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tc.ref, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.ref, err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseTaskRefRejectsInvalidSprint(t *testing.T) {
	t.Parallel()
	if _, err := model.ParseTaskRef("sprint-1", "sprint-1/0001"); err == nil {
		t.Fatal("expected error for invalid sprint id")
	}
}

func TestRoleValidate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		role    model.Role
		wantErr bool
	}{
		{name: "coder", role: model.RoleCoder},
		{name: "tester", role: model.RoleTester},
		{name: "reviewer", role: model.RoleReviewer},
		{name: "security reviewer", role: model.RoleSecurityReviewer},
		{name: "unknown", role: "architect", wantErr: true},
		{name: "empty", role: "", wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.role.Validate()
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %q", tc.role)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.role, err)
			}
		})
	}
}

func TestStatusValidate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		status  model.Status
		wantErr bool
	}{
		{name: "pending", status: model.StatusPending},
		{name: "in progress", status: model.StatusInProgress},
		{name: "review", status: model.StatusReview},
		{name: "done", status: model.StatusDone},
		{name: "blocked", status: model.StatusBlocked},
		{name: "unknown", status: "merged", wantErr: true},
		{name: "empty", status: "", wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.status.Validate()
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %q", tc.status)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.status, err)
			}
		})
	}
}

func TestTaskValidate(t *testing.T) {
	t.Parallel()
	valid := model.Task{
		ID:        "0001",
		Sprint:    "sprint-01",
		Title:     "task",
		Role:      model.RoleCoder,
		Status:    model.StatusPending,
		DependsOn: []model.TaskID{"0002"},
	}
	cases := []struct {
		name    string
		mutate  func(task *model.Task)
		wantErr bool
	}{
		{name: "valid", mutate: func(task *model.Task) {}},
		{name: "invalid id", mutate: func(task *model.Task) { task.ID = "1" }, wantErr: true},
		{name: "invalid sprint", mutate: func(task *model.Task) { task.Sprint = "sprint-1" }, wantErr: true},
		{name: "invalid role", mutate: func(task *model.Task) { task.Role = "architect" }, wantErr: true},
		{name: "invalid status", mutate: func(task *model.Task) { task.Status = "" }, wantErr: true},
		{name: "invalid dependency", mutate: func(task *model.Task) { task.DependsOn = []model.TaskID{"1"} }, wantErr: true},
		{name: "self dependency", mutate: func(task *model.Task) { task.DependsOn = []model.TaskID{"0001"} }, wantErr: true},
		{name: "duplicate dependency", mutate: func(task *model.Task) {
			task.DependsOn = []model.TaskID{"0002", "0002"}
		}, wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := valid
			task.DependsOn = append([]model.TaskID(nil), valid.DependsOn...)
			tc.mutate(&task)
			err := task.Validate()
			if tc.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
