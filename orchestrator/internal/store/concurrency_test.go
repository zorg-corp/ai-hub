package store_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

func TestUpdateHeaderConcurrent(t *testing.T) {
	t.Parallel()
	root := newWorkspace(t)
	writer, err := store.NewFileTaskWriter(root)
	if err != nil {
		t.Fatalf("new writer: %v", err)
	}
	const workers = 8
	var waitGroup sync.WaitGroup
	errs := make(chan error, workers)
	for index := 0; index < workers; index++ {
		index := index
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			patch := store.HeaderPatch{fmt.Sprintf("extra_field_%d", index): fmt.Sprintf("value-%d", index)}
			errs <- writer.UpdateHeader(context.Background(), "sprint-01", "0001", patch)
		}()
	}
	waitGroup.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent update: %v", err)
		}
	}
	path := taskPath(root, "sprint-01", "coder", "0001-alpha.md")
	updated := readTaskFile(t, path)
	for index := 0; index < workers; index++ {
		key := fmt.Sprintf("extra_field_%d", index)
		if updated.Header[key] != fmt.Sprintf("value-%d", index) {
			t.Fatalf("lost update for %s: %#v", key, updated.Header[key])
		}
	}
	if updated.Header["status"] != "pending" {
		t.Fatalf("status changed: %#v", updated.Header["status"])
	}
	if updated.Header["custom_field"] != "keep-me" {
		t.Fatalf("unknown field lost: %#v", updated.Header["custom_field"])
	}
	if _, ok := updated.Header["work_intervals"]; !ok {
		t.Fatal("work_intervals lost")
	}
}
