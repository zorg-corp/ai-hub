package engine_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestStepFailureEmitsExitCodeAndStderr(t *testing.T) {
	t.Parallel()
	state := newMemoryState()
	state.statuses["0001"] = model.StatusPending
	agent := &scriptedAgent{
		result: engine.AgentResult{ExitCode: 17, Stderr: "  fatal: boom\n"},
		handler: func(_ context.Context, request engine.AgentRequest) error {
			if request.Role != model.RoleCoder {
				return fmt.Errorf("unexpected role %s", request.Role)
			}
			return errors.New("agent failed")
		},
	}
	events := &memoryEvents{}
	engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
		Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleCoder, model.StatusPending)}},
		State:   state,
		Events:  events,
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
	finished := findRoleEvent(events.snapshot(), engine.EventStepFinished, model.RoleCoder)
	if finished == nil {
		t.Fatal("coder step.finished event not found")
	}
	if got := payloadIntValue(finished.Payload, engine.PayloadExitCode); got != 17 {
		t.Fatalf("step.finished exit_code %d, want 17", got)
	}
	stderr, ok := finished.Payload[engine.PayloadStderr].(string)
	if !ok {
		t.Fatalf("step.finished stderr is missing: %v", finished.Payload)
	}
	if stderr != "fatal: boom" {
		t.Fatalf("step.finished stderr = %q, want %q", stderr, "fatal: boom")
	}
}

func TestBlockedReasonContainsExitCodeAndTruncatesStderr(t *testing.T) {
	t.Parallel()
	state := newMemoryState()
	state.statuses["0001"] = model.StatusPending
	longStderr := strings.Repeat("a", 4095) + "Ω"
	agent := &scriptedAgent{
		result: engine.AgentResult{ExitCode: 3, Stderr: longStderr + "\n"},
		handler: func(_ context.Context, request engine.AgentRequest) error {
			if request.Role != model.RoleCoder {
				return fmt.Errorf("unexpected role %s", request.Role)
			}
			return errors.New("agent failed")
		},
	}
	events := &memoryEvents{}
	engineUnderTest, err := engine.New(testConfig(), engine.Dependencies{
		Source:  &fakeSource{tasks: []model.Task{newTask("0001", model.RoleCoder, model.StatusPending)}},
		State:   state,
		Events:  events,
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
	if len(result.Failures) != 1 || !strings.Contains(result.Failures[0].Reason, "exit code 3") {
		t.Fatalf("failures %v, want exit code 3 reason", result.Failures)
	}
	blocked := findEvent(events.snapshot(), engine.EventTaskBlocked)
	if blocked == nil {
		t.Fatal("task.blocked event not found")
	}
	reason, _ := blocked.Payload[engine.PayloadReason].(string)
	if !strings.Contains(reason, "exit code 3") {
		t.Fatalf("task.blocked reason = %q, want exit code 3", reason)
	}
	finished := findRoleEvent(events.snapshot(), engine.EventStepFinished, model.RoleCoder)
	if finished == nil {
		t.Fatal("coder step.finished event not found")
	}
	stderr, _ := finished.Payload[engine.PayloadStderr].(string)
	if len(stderr) > 4096 {
		t.Fatalf("step.finished stderr length %d, want at most 4096", len(stderr))
	}
	if !utf8.ValidString(stderr) {
		t.Fatalf("step.finished stderr is not valid UTF-8: %q", stderr)
	}
	if want := strings.Repeat("a", 4095); stderr != want {
		t.Fatalf("step.finished stderr length %d, want %d", len(stderr), len(want))
	}
}
