package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadmeDaemonFlagsMatchUsage(t *testing.T) {
	t.Parallel()
	documented := extractDaemonFlagsBlock(t, readReadmeFile(t))

	var buffer bytes.Buffer
	printDaemonUsage(&buffer)
	actual := strings.TrimSpace(buffer.String())

	if documented != actual {
		t.Fatalf("documented daemon flags do not match printDaemonUsage:\ndocumented:\n%s\nactual:\n%s", documented, actual)
	}
}

func TestReadmesDocumentPlanContracts(t *testing.T) {
	t.Parallel()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	packageDirectory := filepath.Dir(file)
	common := []string{
		"ai-runner plan --sprint=<sprint-id> --statement=<NNNN>",
		"--feedback=<path.json>",
		"--approve",
		"plan_path",
		"questions",
		"session_id",
		"task_ids",
		"`0` — все задачи",
		"`1` — ",
		"`2` — ошибка аргументов",
		"`3` — `plan` ожидает утверждения (`AwaitingFeedback`)",
		"в состоянии `Blocked`",
		"ошибка валидации feedback",
		"prompt-only",
		"восстановление черновика с сохранённым feedback",
		"проверяются с учётом состояния",
		"чистый `--approve`",
		"идемпотентный `ReadyToRun` без `--feedback`/`--prompt`",
		"Несовместимые с состоянием флаги завершаются кодом `2` без plan-событий",
		"statement.submitted",
		"plan.ready",
		"plan.feedback",
		"plan.approved",
		"tasks.sliced",
		"internal/plan",
	}
	documents := []struct {
		name     string
		path     string
		required []string
	}{
		{
			name: "docs orchestrator",
			path: filepath.Join(packageDirectory, "..", "..", "..", "docs", "orchestrator.md"),
			required: append(append([]string(nil), common...),
				"порты `TaskSource`, `EventLog`, `Agent`",
			),
		},
		{
			name: "orchestrator readme",
			path: filepath.Join(packageDirectory, "..", "..", "README.md"),
			required: []string{
				"internal/plan",
				"`plan.TaskSource`",
				"`plan.EventLog`",
				"`plan.Agent`",
			},
		},
	}
	for _, document := range documents {
		document := document
		t.Run(document.name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(document.path)
			if err != nil {
				t.Fatalf("read %s: %v", document.path, err)
			}
			content := string(data)
			for _, want := range document.required {
				if !strings.Contains(content, want) {
					t.Fatalf("%s does not document %q", document.path, want)
				}
			}
		})
	}
}

func readReadmeFile(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "docs", "orchestrator.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func extractDaemonFlagsBlock(t *testing.T, document string) string {
	t.Helper()
	const marker = "Флаги `daemon`"
	start := strings.Index(document, marker)
	if start < 0 {
		t.Fatal("README.md does not document daemon flags")
	}
	rest := document[start:]

	open := strings.Index(rest, "```text\n")
	if open < 0 {
		t.Fatal("daemon flags block is not a text fence")
	}
	rest = rest[open+len("```text\n"):]

	end := strings.Index(rest, "\n```")
	if end < 0 {
		t.Fatal("daemon flags block is not closed")
	}
	return rest[:end]
}
