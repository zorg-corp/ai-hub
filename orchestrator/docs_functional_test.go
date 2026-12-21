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
	readme := readDocFile(t, filepath.Join(root, "README.md"))

	sections := []string{
		"### Команды и флаги",
		"### Конфигурация",
		"### События",
		"### Ограничения MVP",
	}
	for _, section := range sections {
		if !strings.Contains(readme, section) {
			t.Errorf("README.md is missing section %q", section)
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
		if !strings.Contains(readme, token) {
			t.Errorf("README.md does not describe %q", token)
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
