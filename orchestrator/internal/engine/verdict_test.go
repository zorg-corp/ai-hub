package engine_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestStaleVerdictDoesNotAdvanceFailedAttempt(t *testing.T) {
	t.Parallel()
	state := newMemoryState()
	state.statuses["0001"] = model.StatusPending
	state.setVerdict("sprint-01", "0001", model.RoleTester, fsm.VerdictPass)
	agent := &scriptedAgent{handler: func(ctx context.Context, request engine.AgentRequest) error {
		switch request.Role {
		case model.RoleCoder:
			return state.SetStatus(ctx, request.Sprint, request.Task, model.StatusReview)
		case model.RoleTester:
			return errors.New("tester attempt failed")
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
	if want := []model.Role{model.RoleCoder, model.RoleTester}; !reflect.DeepEqual(agent.roleList(), want) {
		t.Fatalf("roles %v, want %v", agent.roleList(), want)
	}
	if status, _ := state.Status(t.Context(), "sprint-01", "0001"); status != model.StatusBlocked {
		t.Fatalf("final status %s, want blocked", status)
	}
}
