package orchestrator_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestReadmeDocumentedContracts(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	orchestratorDoc := readDocFile(t, filepath.Join(root, "docs", "orchestrator.md"))

	sections := []string{
		"### Команды и флаги",
		"### Конфигурация",
		"### События",
		"### Ограничения MVP",
	}
	for _, section := range sections {
		if !strings.Contains(orchestratorDoc, section) {
			t.Errorf("docs/orchestrator.md is missing section %q", section)
		}
	}

	tokens := []string{
		"ai-runner run",
		"ai-runner daemon",
		"ai-runner version",
		".claude/ai-runner.yaml",
		".ai-workspace/events.jsonl",
		"последовательно",
		"сетевых адаптеров",
	}
	for _, token := range tokens {
		if !strings.Contains(orchestratorDoc, token) {
			t.Errorf("docs/orchestrator.md does not describe %q", token)
		}
	}

	documents := []struct {
		path string
		base string
	}{
		{path: filepath.Join(root, "README.md"), base: root},
		{path: filepath.Join(root, "docs", "index.md"), base: filepath.Join(root, "docs")},
	}
	for _, document := range documents {
		assertDocLinks(t, document.path, document.base)
	}

	rootReadme := readDocFile(t, filepath.Join(root, "README.md"))
	if !strings.HasPrefix(rootReadme, "# Ai-hub\n\n") {
		t.Error("README.md does not have a blank line after the # Ai-hub heading")
	}
	if !strings.Contains(rootReadme, "## Документация\n\n* ") {
		t.Error("README.md does not have a blank line before the ## Документация list")
	}
}

func TestOrchestratorReadmeCoversStatementSections(t *testing.T) {
	t.Parallel()
	readme := readDocFile(t, filepath.Join(moduleRoot(t), "README.md"))

	sections := []string{
		"# Оркестратор `ai-runner`",
		"## 1. Назначение и модель Control Plane / Data Plane",
		"## 2. Структура пакетов и зоны ответственности",
		"### 3.2 Конечный автомат задачи (FSM)",
		"## 4. Команды, флаги и коды выхода",
		"## 5. Пошаговый сценарий на подключённом репозитории",
		"## 6. Точки расширения (Ports & Adapters)",
		"## 7. Восстановление после сбоев",
	}
	for _, section := range sections {
		if !strings.Contains(readme, section) {
			t.Errorf("orchestrator/README.md is missing section %q", section)
		}
	}
}

func TestDocsIndexReferencesOrchestratorReadme(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	const link = "../orchestrator/README.md"

	index := readDocFile(t, filepath.Join(root, "docs", "index.md"))
	if !strings.Contains(index, link) {
		t.Fatalf("docs/index.md does not reference %s", link)
	}
	info, err := os.Stat(filepath.Join(root, "docs", link))
	if err != nil {
		t.Fatalf("docs/index.md link %s does not resolve: %v", link, err)
	}
	if info.IsDir() {
		t.Fatalf("docs/index.md link %s points to a directory", link)
	}
}

func TestDocsUsePrefixedExecStepInvocation(t *testing.T) {
	t.Parallel()
	module := moduleRoot(t)
	root := filepath.Dir(module)
	gettingStarted := filepath.Join(root, "docs", "getting-started.md")
	documents := []string{
		filepath.Join(root, "README.md"),
		filepath.Join(root, "docs", "index.md"),
		gettingStarted,
		filepath.Join(module, "README.md"),
	}

	gettingStartedInvocations := 0
	for _, path := range documents {
		for _, line := range strings.Split(readDocFile(t, path), "\n") {
			if !strings.Contains(line, "exec-step") || !strings.Contains(line, "--role") {
				continue
			}
			if path == gettingStarted {
				gettingStartedInvocations++
			}
			if !strings.Contains(line, "/core-workflow:exec-step") {
				t.Errorf("%s documents an invocation without the /core-workflow: prefix: %s", path, strings.TrimSpace(line))
			}
		}
	}
	if gettingStartedInvocations == 0 {
		t.Error("docs/getting-started.md does not show a /core-workflow:exec-step --role invocation")
	}
}

func readDocFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

var markdownLinkPattern = regexp.MustCompile(`\]\(([^)]+)\)`)

func assertDocLinks(t *testing.T, path string, base string) {
	t.Helper()
	document := readDocFile(t, path)
	matches := markdownLinkPattern.FindAllStringSubmatch(document, -1)
	if len(matches) == 0 {
		t.Fatalf("%s contains no links", path)
	}
	for _, match := range matches {
		target := match[1]
		if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
			continue
		}
		target = strings.SplitN(target, "#", 2)[0]
		if target == "" {
			continue
		}
		info, err := os.Stat(filepath.Join(base, target))
		if err != nil {
			t.Errorf("%s: link %q does not resolve: %v", path, match[1], err)
			continue
		}
		if info.IsDir() {
			t.Errorf("%s: link %q points to a directory", path, match[1])
		}
	}
}
