package store

import (
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestTaskLockNameCanonical(t *testing.T) {
	if got := taskLockName(model.SprintID("sprint-01"), model.TaskID("0001")); got != "sprint-01-0001.lock" {
		t.Fatalf("unexpected lock name: %q", got)
	}
}

func TestTaskLockNameDistinctSprints(t *testing.T) {
	first := taskLockName(model.SprintID("sprint-01"), model.TaskID("0001"))
	second := taskLockName(model.SprintID("sprint-02"), model.TaskID("0001"))
	if first == second {
		t.Fatalf("lock names collide across sprints: %q", first)
	}
}
