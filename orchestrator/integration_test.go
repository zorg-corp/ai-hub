package orchestrator_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/engine"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/merge"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/sandbox"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

const (
	integrationSprint  model.SprintID = "sprint-01"
	integrationBase                   = "main"
	integrationTimeout                = 3 * time.Minute
)

type integrationHarness struct {
	root   string
	source *store.FileTaskSource
	writer *store.FileTaskWriter
	events *store.JSONLFileSink
	agent  *integrationAgent
	queue  *merge.Queue
}

func newIntegrationHarness(t *testing.T) *integrationHarness {
	t.Helper()
	root := initIntegrationRepository(t)
	tasksDirectory := filepath.Join(root, ".ai-workspace", "tasks", string(integrationSprint), string(model.RoleCoder))
	if err := os.MkdirAll(tasksDirectory, 0o755); err != nil {
		t.Fatalf("create tasks directory: %v", err)
	}
	source, err := store.NewFileTaskSource(root)
	if err != nil {
		t.Fatalf("create task source: %v", err)
	}
	writer, err := store.NewFileTaskWriter(root)
	if err != nil {
		t.Fatalf("create task writer: %v", err)
	}
	events, err := store.NewJSONLFileSink(root, "integration-test")
	if err != nil {
		t.Fatalf("create event sink: %v", err)
	}
	queue, err := merge.New(merge.Config{
		RepoRoot:         root,
		WorkspaceRoot:    root,
		BaseBranch:       integrationBase,
		Checks:           [][]string{{"git", "status", "--porcelain"}},
		KeepTaskBranches: true,
		EnvAllowlist:     []string{"PATH", "HOME"},
		KillGrace:        time.Second,
		CheckTimeout:     30 * time.Second,
	})
	if err != nil {
		t.Fatalf("create merge queue: %v", err)
	}
	return &integrationHarness{
		root:   root,
		source: source,
		writer: writer,
		events: events,
		agent:  newIntegrationAgent(root, writer),
		queue:  queue,
	}
}

func (harness *integrationHarness) addTask(t *testing.T, id model.TaskID) {
	t.Helper()
	content := fmt.Sprintf("---\nid: %q\nsprint: %q\ntitle: %q\nrole: %q\nstatus: %q\ntarget_apps: []\ndepends_on: []\nstatement_path: %q\nreport_path: %q\ntest_cases: []\n---\n## Context\n",
		id,
		integrationSprint,
		"Integration task "+string(id),
		model.RoleCoder,
		model.StatusPending,
		".ai-workspace/reports/sprint-01/statements/0001.md",
		".ai-workspace/reports/sprint-01/coder/"+string(id)+".md",
	)
	path := filepath.Join(harness.root, ".ai-workspace", "tasks", string(integrationSprint), string(model.RoleCoder), string(id)+"-integration.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write task %s: %v", id, err)
	}
}

func (harness *integrationHarness) newEngine(t *testing.T, workers int, mergeAttempts int) *engine.Engine {
	t.Helper()
	engineUnderTest, err := engine.New(engine.Config{
		Sprint:           integrationSprint,
		MaxWorkers:       workers,
		MaxAttempts:      3,
		MaxMergeAttempts: mergeAttempts,
	}, engine.Dependencies{
		Source: harness.source,
		State: integrationState{
			root:   harness.root,
			source: harness.source,
			writer: harness.writer,
		},
		Events:  integrationEvents{sink: harness.events},
		Agent:   harness.agent,
		Sandbox: integrationSandbox{root: harness.root},
		Merger:  integrationMerger{queue: harness.queue},
	})
	if err != nil {
		t.Fatalf("create engine: %v", err)
	}
	return engineUnderTest
}

func (harness *integrationHarness) taskStatus(t *testing.T, id model.TaskID) model.Status {
	t.Helper()
	tasks, err := harness.source.Tasks(t.Context(), integrationSprint)
	if err != nil {
		t.Fatalf("read tasks: %v", err)
	}
	for _, task := range tasks {
		if task.ID == id {
			return task.Status
		}
	}
	t.Fatalf("task %s not found", id)
	return ""
}

func (harness *integrationHarness) sprintFile(t *testing.T, file string) string {
	t.Helper()
	return mustIntegrationGit(t, harness.root, "show", "sprint/"+string(integrationSprint)+":"+file)
}

type integrationState struct {
	root   string
	source *store.FileTaskSource
	writer *store.FileTaskWriter
}

func (state integrationState) Status(ctx context.Context, sprint model.SprintID, task model.TaskID) (model.Status, error) {
	tasks, err := state.source.Tasks(ctx, sprint)
	if err != nil {
		return "", err
	}
	for _, current := range tasks {
		if current.ID == task {
			return current.Status, nil
		}
	}
	return "", fmt.Errorf("integration state: task %s/%s not found", sprint, task)
}

func (state integrationState) SetStatus(ctx context.Context, sprint model.SprintID, task model.TaskID, status model.Status) error {
	return state.writer.UpdateHeader(ctx, sprint, task, store.HeaderPatch{"status": status})
}

func (state integrationState) Verdict(_ context.Context, sprint model.SprintID, task model.TaskID, role model.Role) (string, error) {
	directory, err := integrationVerdictDirectory(role)
	if err != nil {
		return "", err
	}
	path := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, string(task)+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("integration state: read verdict %s: %w", path, err)
	}
	header, err := splitIntegrationHeader(data)
	if err != nil {
		return "", err
	}
	var raw struct {
		Verdict string `yaml:"verdict"`
	}
	if err := yaml.Unmarshal(header, &raw); err != nil {
		return "", fmt.Errorf("integration state: parse verdict %s: %w", path, err)
	}
	verdict := strings.TrimSpace(raw.Verdict)
	if verdict == "" {
		return "", fmt.Errorf("integration state: verdict is missing in %s", path)
	}
	return verdict, nil
}

func (state integrationState) ResetVerdict(_ context.Context, sprint model.SprintID, task model.TaskID, role model.Role) error {
	directory, err := integrationVerdictDirectory(role)
	if err != nil {
		return err
	}
	path := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, string(task)+".md")
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("integration state: inspect verdict %s: %w", path, err)
	}
	archive := filepath.Join(state.root, ".ai-workspace", "reports", string(sprint), directory, "archive")
	if err := os.MkdirAll(archive, 0o755); err != nil {
		return fmt.Errorf("integration state: create verdict archive %s: %w", archive, err)
	}
	target := filepath.Join(archive, fmt.Sprintf("%s-attempt-%d-merge-%d.md", task, 0, 0))
	if err := os.Rename(path, target); err != nil {
		return fmt.Errorf("integration state: archive verdict %s: %w", path, err)
	}
	return nil
}

type integrationEvents struct {
	sink *store.JSONLFileSink
}

func (log integrationEvents) Emit(ctx context.Context, event model.Event) error {
	return log.sink.Emit(ctx, event)
}

func (log integrationEvents) Replay(ctx context.Context) (engine.ReplayData, error) {
	replayed, err := log.sink.Replay(ctx)
	if err != nil {
		return engine.ReplayData{}, err
	}
	return engine.ReplayData{Events: replayed.Events}, nil
}

type integrationSandbox struct {
	root string
}

func (adapter integrationSandbox) Ensure(ctx context.Context, sprint model.SprintID, task model.TaskID) (engine.Workspace, error) {
	worktrees := sandbox.GitWorktreeSandbox{RepoRoot: adapter.root, BaseBranch: integrationBase}
	spec, err := worktrees.Ensure(ctx, sprint, task)
	if err != nil {
		return engine.Workspace{}, err
	}
	return engine.Workspace{Dir: spec.Path}, nil
}

type integrationMerger struct {
	queue *merge.Queue
}

func (adapter integrationMerger) Merge(ctx context.Context, sprint model.SprintID, task model.TaskID) (engine.MergeResult, error) {
	result, err := adapter.queue.Merge(ctx, merge.Request{Sprint: sprint, Task: task})
	outcome := engine.MergeBlocked
	switch result.Outcome {
	case merge.OutcomeMerged:
		outcome = engine.MergeMerged
	case merge.OutcomeRework:
		outcome = engine.MergeRework
	}
	failure := ""
	switch result.Failure {
	case merge.FailureConflict:
		failure = engine.MergeFailureConflict
	case merge.FailureChecks:
		failure = engine.MergeFailureChecksFailed
	}
	return engine.MergeResult{Outcome: outcome, Failure: failure, Reason: result.Reason}, err
}

type integrationPlan struct {
	tester       []string
	reviewer     []string
	coderFile    string
	coderContent string
}

type integrationAgent struct {
	root          string
	writer        *store.FileTaskWriter
	mu            sync.Mutex
	plans         map[model.TaskID]integrationPlan
	coderCalls    map[model.TaskID]int
	testerCalls   map[model.TaskID]int
	reviewerCalls map[model.TaskID]int
	coderHook     func(ctx context.Context, task model.TaskID, call int) error
	total         atomic.Int64
}

func newIntegrationAgent(root string, writer *store.FileTaskWriter) *integrationAgent {
	return &integrationAgent{
		root:          root,
		writer:        writer,
		plans:         make(map[model.TaskID]integrationPlan),
		coderCalls:    make(map[model.TaskID]int),
		testerCalls:   make(map[model.TaskID]int),
		reviewerCalls: make(map[model.TaskID]int),
	}
}

func (agent *integrationAgent) setPlan(task model.TaskID, plan integrationPlan) {
	agent.mu.Lock()
	defer agent.mu.Unlock()
	agent.plans[task] = plan
}

func (agent *integrationAgent) setCoderHook(hook func(ctx context.Context, task model.TaskID, call int) error) {
	agent.mu.Lock()
	defer agent.mu.Unlock()
	agent.coderHook = hook
}

func (agent *integrationAgent) callCounts(task model.TaskID) (int, int, int) {
	agent.mu.Lock()
	defer agent.mu.Unlock()
	return agent.coderCalls[task], agent.testerCalls[task], agent.reviewerCalls[task]
}

func (agent *integrationAgent) totalCalls() int64 {
	return agent.total.Load()
}

func (agent *integrationAgent) Run(ctx context.Context, request engine.AgentRequest) (engine.AgentResult, error) {
	agent.total.Add(1)
	switch request.Role {
	case model.RoleCoder:
		return agent.runCoder(ctx, request)
	case model.RoleTester:
		return agent.runTester(ctx, request)
	case model.RoleSecurityReviewer:
		return agent.runSecurity(ctx, request)
	case model.RoleReviewer:
		return agent.runReviewer(ctx, request)
	default:
		return engine.AgentResult{}, fmt.Errorf("integration agent: unsupported role %s", request.Role)
	}
}

func (agent *integrationAgent) runCoder(ctx context.Context, request engine.AgentRequest) (engine.AgentResult, error) {
	agent.mu.Lock()
	agent.coderCalls[request.Task]++
	call := agent.coderCalls[request.Task]
	plan := agent.plans[request.Task]
	hook := agent.coderHook
	agent.mu.Unlock()
	file := plan.coderFile
	content := plan.coderContent
	if file == "" {
		file = fmt.Sprintf("task-%s-%d.txt", request.Task, call)
		content = fmt.Sprintf("%s call %d\n", request.Task, call)
	}
	if err := commitIntegrationFile(ctx, request.Dir, file, content); err != nil {
		return engine.AgentResult{}, err
	}
	if hook != nil {
		if err := hook(ctx, request.Task, call); err != nil {
			return engine.AgentResult{}, err
		}
	}
	if err := agent.writer.UpdateHeader(ctx, request.Sprint, request.Task, store.HeaderPatch{"status": model.StatusReview}); err != nil {
		return engine.AgentResult{}, err
	}
	return engine.AgentResult{Status: model.StatusReview}, nil
}

func (agent *integrationAgent) runTester(ctx context.Context, request engine.AgentRequest) (engine.AgentResult, error) {
	agent.mu.Lock()
	agent.testerCalls[request.Task]++
	call := agent.testerCalls[request.Task]
	plan := agent.plans[request.Task]
	agent.mu.Unlock()
	verdict := integrationVerdictAt(plan.tester, call, fsm.VerdictPass)
	if err := writeIntegrationVerdict(agent.root, request, "tester", verdict); err != nil {
		return engine.AgentResult{}, err
	}
	status := model.StatusInProgress
	if verdict == fsm.VerdictPass {
		status = model.StatusReview
	}
	if err := agent.writer.UpdateHeader(ctx, request.Sprint, request.Task, store.HeaderPatch{"status": status}); err != nil {
		return engine.AgentResult{}, err
	}
	return engine.AgentResult{Status: status, Verdict: verdict}, nil
}

func (agent *integrationAgent) runSecurity(ctx context.Context, request engine.AgentRequest) (engine.AgentResult, error) {
	if err := writeIntegrationVerdict(agent.root, request, "security", fsm.VerdictApproved); err != nil {
		return engine.AgentResult{}, err
	}
	if err := agent.writer.UpdateHeader(ctx, request.Sprint, request.Task, store.HeaderPatch{"status": model.StatusReview}); err != nil {
		return engine.AgentResult{}, err
	}
	return engine.AgentResult{Status: model.StatusReview, Verdict: fsm.VerdictApproved}, nil
}

func (agent *integrationAgent) runReviewer(ctx context.Context, request engine.AgentRequest) (engine.AgentResult, error) {
	agent.mu.Lock()
	agent.reviewerCalls[request.Task]++
	call := agent.reviewerCalls[request.Task]
	plan := agent.plans[request.Task]
	agent.mu.Unlock()
	verdict := integrationVerdictAt(plan.reviewer, call, fsm.VerdictApproved)
	if err := writeIntegrationVerdict(agent.root, request, "reviewer", verdict); err != nil {
		return engine.AgentResult{}, err
	}
	status := model.StatusInProgress
	if verdict == fsm.VerdictApproved {
		status = model.StatusDone
	}
	if err := agent.writer.UpdateHeader(ctx, request.Sprint, request.Task, store.HeaderPatch{"status": status}); err != nil {
		return engine.AgentResult{}, err
	}
	return engine.AgentResult{Status: status, Verdict: verdict}, nil
}

func integrationVerdictAt(values []string, call int, fallback string) string {
	if call >= 1 && call <= len(values) {
		return values[call-1]
	}
	return fallback
}

func writeIntegrationVerdict(root string, request engine.AgentRequest, directory string, verdict string) error {
	path := filepath.Join(root, ".ai-workspace", "reports", string(request.Sprint), directory, string(request.Task)+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create verdict directory: %w", err)
	}
	content := fmt.Sprintf("---\ntask_id: %q\nsprint: %q\nrole: %q\nverdict: %q\ndate: %q\n---\n\n## 1. Вердикт\n",
		request.Task, request.Sprint, directory, verdict, "2026-12-21")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write verdict %s: %w", path, err)
	}
	return nil
}

func integrationVerdictDirectory(role model.Role) (string, error) {
	switch role {
	case model.RoleTester:
		return "tester", nil
	case model.RoleReviewer:
		return "reviewer", nil
	case model.RoleSecurityReviewer:
		return "security", nil
	default:
		return "", fmt.Errorf("integration state: role %s has no verdict file", role)
	}
}

func splitIntegrationHeader(data []byte) ([]byte, error) {
	text := string(data)
	if !strings.HasPrefix(text, "---\n") {
		return nil, errors.New("integration state: missing front matter")
	}
	rest := text[len("---\n"):]
	index := strings.Index(rest, "\n---\n")
	if index < 0 {
		return nil, errors.New("integration state: unterminated front matter")
	}
	return []byte(rest[:index]), nil
}

func initIntegrationRepository(t *testing.T) string {
	t.Helper()
	repository := t.TempDir()
	mustIntegrationGit(t, repository, "init", "-b", integrationBase)
	mustIntegrationGit(t, repository, "config", "user.name", "Integration Test")
	mustIntegrationGit(t, repository, "config", "user.email", "integration@example.com")
	writeIntegrationFile(t, filepath.Join(repository, ".gitignore"), ".ai-workspace/\n.worktrees/\n")
	writeIntegrationFile(t, filepath.Join(repository, "README.md"), "seed\n")
	mustIntegrationGit(t, repository, "add", ".gitignore", "README.md")
	mustIntegrationGit(t, repository, "commit", "-m", "init")
	return repository
}

func commitIntegrationSprintFile(t *testing.T, repository string, file string, content string) {
	t.Helper()
	branch := "sprint/" + string(integrationSprint)
	mustIntegrationGit(t, repository, "branch", branch, integrationBase)
	worktree := filepath.Join(t.TempDir(), "sprint-helper")
	mustIntegrationGit(t, repository, "worktree", "add", worktree, branch)
	writeIntegrationFile(t, filepath.Join(worktree, file), content)
	mustIntegrationGit(t, worktree, "add", file)
	mustIntegrationGit(t, worktree, "commit", "-m", "sprint "+file)
	mustIntegrationGit(t, repository, "worktree", "remove", worktree)
}

func commitIntegrationFile(ctx context.Context, dir string, file string, content string) error {
	path := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create file directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if _, err := gitIntegrationCommand(ctx, dir, "add", file); err != nil {
		return err
	}
	if _, err := gitIntegrationCommand(ctx, dir, "commit", "-m", "integration "+file); err != nil {
		return err
	}
	return nil
}

func gitIntegrationCommand(ctx context.Context, dir string, args ...string) (string, error) {
	commandCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	command := exec.CommandContext(commandCtx, "git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
	)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("git %s in %s: %w: %s", strings.Join(args, " "), dir, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func mustIntegrationGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	output, err := gitIntegrationCommand(t.Context(), dir, args...)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return output
}

func writeIntegrationFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestIntegrationParallelTasksMergeIntoSprintBranch(t *testing.T) {
	t.Parallel()
	harness := newIntegrationHarness(t)
	harness.addTask(t, "0001")
	harness.addTask(t, "0002")
	arrived := make(chan model.TaskID, 2)
	released := make(chan struct{})
	var arrivedCount atomic.Int32
	go func() {
		<-arrived
		<-arrived
		close(released)
	}()
	harness.agent.setCoderHook(func(ctx context.Context, task model.TaskID, call int) error {
		if call != 1 {
			return nil
		}
		arrived <- task
		arrivedCount.Add(1)
		select {
		case <-released:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	engineUnderTest := harness.newEngine(t, 2, 1)
	ctx, cancel := context.WithTimeout(t.Context(), integrationTimeout)
	defer cancel()
	result, err := engineUnderTest.Run(ctx)
	if err != nil {
		t.Fatalf("run engine: %v", err)
	}
	if !result.OK() {
		t.Fatalf("result is not ok: %v", result.Err())
	}
	if want := []model.TaskID{"0001", "0002"}; !reflect.DeepEqual(result.Completed, want) {
		t.Fatalf("completed %v, want %v", result.Completed, want)
	}
	if got := arrivedCount.Load(); got != 2 {
		t.Fatalf("coder steps that overlapped = %d, want 2", got)
	}
	for _, id := range []model.TaskID{"0001", "0002"} {
		if status := harness.taskStatus(t, id); status != model.StatusDone {
			t.Fatalf("task %s status = %s, want done", id, status)
		}
		if got := harness.sprintFile(t, fmt.Sprintf("task-%s-1.txt", id)); !strings.Contains(got, string(id)) {
			t.Fatalf("sprint branch content for %s = %q", id, got)
		}
	}
	assertIntegrationWorktreesClean(t, harness, "0001", "0002")
}

func TestIntegrationReworkCycle(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		plan         integrationPlan
		wantTester   int
		wantReviewer int
		wantVerdict  string
	}{
		{
			name:         "tester fail then pass",
			plan:         integrationPlan{tester: []string{fsm.VerdictFail, fsm.VerdictPass}},
			wantTester:   2,
			wantReviewer: 1,
			wantVerdict:  fsm.VerdictFail,
		},
		{
			name:         "reviewer changes requested then approved",
			plan:         integrationPlan{reviewer: []string{fsm.VerdictChangesRequested, fsm.VerdictApproved}},
			wantTester:   2,
			wantReviewer: 2,
			wantVerdict:  fsm.VerdictChangesRequested,
		},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			harness := newIntegrationHarness(t)
			harness.addTask(t, "0001")
			harness.agent.setPlan("0001", testCase.plan)
			engineUnderTest := harness.newEngine(t, 1, 1)
			ctx, cancel := context.WithTimeout(t.Context(), integrationTimeout)
			defer cancel()
			result, err := engineUnderTest.Run(ctx)
			if err != nil {
				t.Fatalf("run engine: %v", err)
			}
			if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Completed, want) {
				t.Fatalf("completed %v, want %v", result.Completed, want)
			}
			coderCalls, testerCalls, reviewerCalls := harness.agent.callCounts("0001")
			if coderCalls != 2 {
				t.Fatalf("coder calls = %d, want 2", coderCalls)
			}
			if testerCalls != testCase.wantTester {
				t.Fatalf("tester calls = %d, want %d", testerCalls, testCase.wantTester)
			}
			if reviewerCalls != testCase.wantReviewer {
				t.Fatalf("reviewer calls = %d, want %d", reviewerCalls, testCase.wantReviewer)
			}
			if status := harness.taskStatus(t, "0001"); status != model.StatusDone {
				t.Fatalf("final status = %s, want done", status)
			}
			if got := harness.sprintFile(t, "task-0001-2.txt"); !strings.Contains(got, "0001") {
				t.Fatalf("rework commit is missing on sprint branch: %q", got)
			}
			replayed, err := harness.events.Replay(t.Context())
			if err != nil {
				t.Fatalf("replay events: %v", err)
			}
			if !integrationHasVerdict(replayed.Events, "0001", testCase.wantVerdict) {
				t.Fatalf("events do not contain verdict %s for 0001", testCase.wantVerdict)
			}
		})
	}
}

func TestIntegrationMergeConflictBlocksAtLimit(t *testing.T) {
	t.Parallel()
	harness := newIntegrationHarness(t)
	harness.addTask(t, "0001")
	harness.agent.setPlan("0001", integrationPlan{coderFile: "README.md", coderContent: "task\n"})
	commitIntegrationSprintFile(t, harness.root, "README.md", "sprint\n")
	engineUnderTest := harness.newEngine(t, 1, 1)
	ctx, cancel := context.WithTimeout(t.Context(), integrationTimeout)
	defer cancel()
	result, err := engineUnderTest.Run(ctx)
	if !errors.Is(err, engine.ErrIncomplete) {
		t.Fatalf("run engine error = %v, want ErrIncomplete", err)
	}
	if want := []model.TaskID{"0001"}; !reflect.DeepEqual(result.Blocked, want) {
		t.Fatalf("blocked %v, want %v", result.Blocked, want)
	}
	if status := harness.taskStatus(t, "0001"); status != model.StatusBlocked {
		t.Fatalf("final status = %s, want blocked", status)
	}
	replayed, err := harness.events.Replay(t.Context())
	if err != nil {
		t.Fatalf("replay events: %v", err)
	}
	merged := integrationLastEvent(t, replayed.Events, engine.EventMergeFinished, "0001")
	if merged.Status != model.StatusBlocked {
		t.Fatalf("merge.finished status = %s, want blocked", merged.Status)
	}
	attempts, ok := merged.Payload[engine.PayloadMergeAttempts].(float64)
	if !ok || int(attempts) != 1 {
		t.Fatalf("merge attempts payload = %v, want 1", merged.Payload[engine.PayloadMergeAttempts])
	}
	reason, _ := merged.Payload[engine.PayloadReason].(string)
	if !strings.Contains(reason, "rebase") {
		t.Fatalf("merge failure reason = %q, want rebase conflict", reason)
	}
}

func TestIntegrationReplayRestoresFinalStatuses(t *testing.T) {
	t.Parallel()
	harness := newIntegrationHarness(t)
	harness.addTask(t, "0001")
	harness.addTask(t, "0002")
	engineUnderTest := harness.newEngine(t, 2, 1)
	ctx, cancel := context.WithTimeout(t.Context(), integrationTimeout)
	defer cancel()
	if _, err := engineUnderTest.Run(ctx); err != nil {
		t.Fatalf("run engine: %v", err)
	}
	replayed, err := harness.events.Replay(t.Context())
	if err != nil {
		t.Fatalf("replay events: %v", err)
	}
	for _, id := range []model.TaskID{"0001", "0002"} {
		progress, ok := replayed.Tasks[store.TaskKey{Sprint: integrationSprint, Task: id}]
		if !ok {
			t.Fatalf("replayed events miss task %s", id)
		}
		if progress.Status != model.StatusDone {
			t.Fatalf("replayed status for %s = %s, want done", id, progress.Status)
		}
		if progress.MergeAttempts != 1 {
			t.Fatalf("replayed merge attempts for %s = %d, want 1", id, progress.MergeAttempts)
		}
		if progress.Status != harness.taskStatus(t, id) {
			t.Fatalf("replayed status for %s differs from task header", id)
		}
	}
	before := harness.agent.totalCalls()
	second := harness.newEngine(t, 2, 1)
	secondResult, err := second.Run(ctx)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if want := []model.TaskID{"0001", "0002"}; !reflect.DeepEqual(secondResult.Completed, want) {
		t.Fatalf("second run completed %v, want %v", secondResult.Completed, want)
	}
	if after := harness.agent.totalCalls(); after != before {
		t.Fatalf("agent calls after replay = %d, want unchanged %d", after, before)
	}
}

func TestIntegrationCleanupLeavesNoOrphans(t *testing.T) {
	harness := newIntegrationHarness(t)
	harness.addTask(t, "0001")
	harness.addTask(t, "0002")
	engineUnderTest := harness.newEngine(t, 2, 1)
	ctx, cancel := context.WithTimeout(t.Context(), integrationTimeout)
	defer cancel()
	result, err := engineUnderTest.Run(ctx)
	if err != nil {
		t.Fatalf("run engine: %v", err)
	}
	if !result.OK() {
		t.Fatalf("result is not ok: %v", result.Err())
	}
	assertIntegrationClean(t, harness, "0001", "0002")
}

func assertIntegrationClean(t *testing.T, harness *integrationHarness, tasks ...model.TaskID) {
	t.Helper()
	assertIntegrationWorktreesClean(t, harness, tasks...)
	assertNoIntegrationChildren(t)
}

func assertIntegrationWorktreesClean(t *testing.T, harness *integrationHarness, tasks ...model.TaskID) {
	t.Helper()
	for _, line := range strings.Split(mustIntegrationGit(t, harness.root, "worktree", "list", "--porcelain"), "\n") {
		path, ok := strings.CutPrefix(line, "worktree ")
		if !ok {
			continue
		}
		if strings.HasPrefix(filepath.Base(path), "wt-") {
			t.Fatalf("task worktree left after run: %s", path)
		}
	}
	for _, task := range tasks {
		path := filepath.Join(harness.root, ".worktrees", "wt-"+string(integrationSprint)+"-"+string(task))
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("task worktree directory left after run: %s", path)
		}
	}
	entries, err := os.ReadDir(filepath.Join(harness.root, ".worktrees"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read worktrees directory: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "wt-") {
			t.Fatalf("worktree directory left after run: %s", entry.Name())
		}
	}
	if output := mustIntegrationGit(t, harness.root, "status", "--porcelain"); output != "" {
		t.Fatalf("repository is dirty after run: %q", output)
	}
}

func assertNoIntegrationChildren(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		return
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatalf("inspect /proc: %v", err)
	}
	self := os.Getpid()
	for _, entry := range entries {
		pid, convErr := strconv.Atoi(entry.Name())
		if convErr != nil || pid == self {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
		if readErr != nil {
			continue
		}
		text := string(data)
		index := strings.LastIndexByte(text, ')')
		if index < 0 {
			continue
		}
		fields := strings.Fields(text[index+1:])
		if len(fields) < 2 {
			continue
		}
		ppid, convErr := strconv.Atoi(fields[1])
		if convErr != nil {
			continue
		}
		if ppid == self {
			t.Fatalf("child process %d left after run", pid)
		}
	}
}

func integrationLastEvent(t *testing.T, events []model.Event, name string, task model.TaskID) model.Event {
	t.Helper()
	for index := len(events) - 1; index >= 0; index-- {
		if events[index].Event == name && events[index].TaskID == task {
			return events[index]
		}
	}
	t.Fatalf("event %s for task %s not found", name, task)
	return model.Event{}
}

func integrationHasVerdict(events []model.Event, task model.TaskID, verdict string) bool {
	for _, event := range events {
		if event.TaskID != task || event.Event != engine.EventStepFinished {
			continue
		}
		if value, ok := event.Payload[engine.PayloadVerdict].(string); ok && value == verdict {
			return true
		}
	}
	return false
}
