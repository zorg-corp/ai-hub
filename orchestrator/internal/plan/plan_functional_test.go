package plan_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
)

func TestPackageRaceClean(t *testing.T) {
	before := runtime.NumGoroutine()
	state, err := plan.New(testRef(), 0)
	if err != nil {
		t.Fatalf("new state: %v", err)
	}
	for index := 0; index < 1000; index++ {
		state, err = state.Apply(plan.Event{Kind: plan.EventStatementSubmitted})
		if err != nil {
			t.Fatalf("apply statement: %v", err)
		}
	}
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before {
		t.Fatalf("goroutines leaked: before %d, after %d", before, after)
	}
}
