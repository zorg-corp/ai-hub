package engine_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

type memoryState struct {
	mu       sync.Mutex
	statuses map[model.TaskID]model.Status
	verdicts map[string]string
}

func newMemoryState() *memoryState {
	return &memoryState{
		statuses: make(map[model.TaskID]model.Status),
		verdicts: make(map[string]string),
	}
}

func (state *memoryState) Status(_ context.Context, _ model.SprintID, task model.TaskID) (model.Status, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	status, ok := state.statuses[task]
	if !ok {
		return "", fmt.Errorf("memory state: task %s not found", task)
	}
	return status, nil
}

func (state *memoryState) SetStatus(_ context.Context, _ model.SprintID, task model.TaskID, status model.Status) error {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.statuses[task] = status
	return nil
}

func (state *memoryState) Verdict(_ context.Context, sprint model.SprintID, task model.TaskID, role model.Role) (string, error) {
	state.mu.Lock()
	defer state.mu.Unlock()
	verdict, ok := state.verdicts[verdictKey(sprint, task, role)]
	if !ok {
		return "", fmt.Errorf("memory state: no verdict for %s/%s/%s", sprint, task, role)
	}
	return verdict, nil
}

func (state *memoryState) setVerdict(sprint model.SprintID, task model.TaskID, role model.Role, verdict string) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.verdicts[verdictKey(sprint, task, role)] = verdict
}

func (state *memoryState) ResetVerdict(_ context.Context, sprint model.SprintID, task model.TaskID, role model.Role) error {
	state.mu.Lock()
	defer state.mu.Unlock()
	delete(state.verdicts, verdictKey(sprint, task, role))
	return nil
}

func verdictKey(sprint model.SprintID, task model.TaskID, role model.Role) string {
	return string(sprint) + "/" + string(task) + "/" + string(role)
}

type memoryEvents struct {
	mu     sync.Mutex
	events []model.Event
	replay []model.Event
}

func (log *memoryEvents) Emit(_ context.Context, event model.Event) error {
	log.mu.Lock()
	defer log.mu.Unlock()
	log.events = append(log.events, event)
	return nil
}

func (log *memoryEvents) Replay(context.Context) (engine.ReplayData, error) {
	log.mu.Lock()
	defer log.mu.Unlock()
	events := make([]model.Event, len(log.replay))
	copy(events, log.replay)
	return engine.ReplayData{Events: events}, nil
}

func (log *memoryEvents) snapshot() []model.Event {
	log.mu.Lock()
	defer log.mu.Unlock()
	events := make([]model.Event, len(log.events))
	copy(events, log.events)
	return events
}

type scriptedAgent struct {
	mu      sync.Mutex
	roles   []model.Role
	handler func(ctx context.Context, request engine.AgentRequest) error
	result  engine.AgentResult
}

func (agent *scriptedAgent) Run(ctx context.Context, request engine.AgentRequest) (engine.AgentResult, error) {
	agent.mu.Lock()
	agent.roles = append(agent.roles, request.Role)
	handler := agent.handler
	result := agent.result
	agent.mu.Unlock()
	if handler != nil {
		if err := handler(ctx, request); err != nil {
			return result, err
		}
	}
	return result, nil
}

func (agent *scriptedAgent) roleList() []model.Role {
	agent.mu.Lock()
	defer agent.mu.Unlock()
	roles := make([]model.Role, len(agent.roles))
	copy(roles, agent.roles)
	return roles
}

type fakeSource struct {
	tasks []model.Task
	err   error
}

func (source *fakeSource) Tasks(context.Context, model.SprintID) ([]model.Task, error) {
	if source.err != nil {
		return nil, source.err
	}
	tasks := make([]model.Task, len(source.tasks))
	copy(tasks, source.tasks)
	return tasks, nil
}

type fakeSandbox struct {
	dir string
	err error
}

func (sandbox *fakeSandbox) Ensure(context.Context, model.SprintID, model.TaskID) (engine.Workspace, error) {
	if sandbox.err != nil {
		return engine.Workspace{}, sandbox.err
	}
	return engine.Workspace{Dir: sandbox.dir}, nil
}

type fakeMerger struct {
	mu     sync.Mutex
	calls  int
	result engine.MergeResult
	err    error
}

func (merger *fakeMerger) Merge(context.Context, model.SprintID, model.TaskID) (engine.MergeResult, error) {
	merger.mu.Lock()
	defer merger.mu.Unlock()
	merger.calls++
	return merger.result, merger.err
}

func (merger *fakeMerger) callCount() int {
	merger.mu.Lock()
	defer merger.mu.Unlock()
	return merger.calls
}

func newTask(id model.TaskID, role model.Role, status model.Status, dependsOn ...model.TaskID) model.Task {
	return model.Task{
		ID:        id,
		Sprint:    "sprint-01",
		Title:     "Task " + string(id),
		Role:      role,
		Status:    status,
		DependsOn: dependsOn,
	}
}

func testConfig() engine.Config {
	return engine.Config{
		Sprint:           "sprint-01",
		MaxWorkers:       1,
		MaxAttempts:      3,
		MaxMergeAttempts: 2,
	}
}

type storeState struct {
	source *store.FileTaskSource
	writer *store.FileTaskWriter
	root   string
}

func (state storeState) Status(ctx context.Context, sprint model.SprintID, task model.TaskID) (model.Status, error) {
	tasks, err := state.source.Tasks(ctx, sprint)
	if err != nil {
		return "", err
	}
	for _, current := range tasks {
		if current.ID == task {
			return current.Status, nil
		}
	}
	return "", fmt.Errorf("store state: task %s not found", task)
}

func (state storeState) SetStatus(ctx context.Context, sprint model.SprintID, task model.TaskID, status model.Status) error {
	return state.writer.UpdateHeader(ctx, sprint, task, store.HeaderPatch{"status": status})
}

func (state storeState) Verdict(_ context.Context, sprint model.SprintID, task model.TaskID, role model.Role) (string, error) {
	directory, err := verdictDirectory(role)
	if err != nil {
		return "", err
	}
	path := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, string(task)+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("store state: read verdict %s: %w", path, err)
	}
	header, err := frontMatter(data)
	if err != nil {
		return "", err
	}
	var raw struct {
		Verdict string `yaml:"verdict"`
	}
	if err := yaml.Unmarshal(header, &raw); err != nil {
		return "", fmt.Errorf("store state: parse verdict %s: %w", path, err)
	}
	if strings.TrimSpace(raw.Verdict) == "" {
		return "", fmt.Errorf("store state: verdict is missing in %s", path)
	}
	return raw.Verdict, nil
}

func (state storeState) ResetVerdict(_ context.Context, sprint model.SprintID, task model.TaskID, role model.Role) error {
	directory, err := verdictDirectory(role)
	if err != nil {
		return err
	}
	path := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, string(task)+".md")
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("store state: inspect verdict %s: %w", path, err)
	}
	archive := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, "archive")
	if err := os.MkdirAll(archive, 0o755); err != nil {
		return fmt.Errorf("store state: create verdict archive %s: %w", archive, err)
	}
	target := filepath.Join(archive, fmt.Sprintf("%s-attempt-%d-merge-%d.md", task, 0, 0))
	if err := os.Rename(path, target); err != nil {
		return fmt.Errorf("store state: archive verdict %s: %w", path, err)
	}
	return nil
}

func verdictDirectory(role model.Role) (string, error) {
	switch role {
	case model.RoleTester:
		return "tester", nil
	case model.RoleReviewer:
		return "reviewer", nil
	case model.RoleSecurityReviewer:
		return "security", nil
	default:
		return "", fmt.Errorf("store state: role %s has no verdict file", role)
	}
}

func frontMatter(data []byte) ([]byte, error) {
	text := string(data)
	if !strings.HasPrefix(text, "---\n") {
		return nil, fmt.Errorf("store state: missing front matter")
	}
	rest := text[len("---\n"):]
	index := strings.Index(rest, "\n---\n")
	if index < 0 {
		return nil, fmt.Errorf("store state: unterminated front matter")
	}
	return []byte(rest[:index]), nil
}

type storeEvents struct {
	sink *store.JSONLFileSink
}

func (log storeEvents) Emit(ctx context.Context, event model.Event) error {
	return log.sink.Emit(ctx, event)
}

func (log storeEvents) Replay(ctx context.Context) (engine.ReplayData, error) {
	replayed, err := log.sink.Replay(ctx)
	if err != nil {
		return engine.ReplayData{}, err
	}
	return engine.ReplayData{Events: replayed.Events}, nil
}
