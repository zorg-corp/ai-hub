package orchestrator_test

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginReviewerChecklistRequiresSubagentModels(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), ".claude", "agents", "plugin-reviewer.md")
	document := readDocFile(t, path)

	assertDocumentContains(t, "plugin-reviewer.md", document, []string{
		"нового standalone- или security-агента",
		"`subagentModels`",
		"`<plugin>:<agent>`",
		"пункт 6 `.claude/rules/plugin-authoring.md`",
		"docs/adr/0021-devops-ai-platform-standalone-plugins.md",
	})

	assertDocumentAbsent(t, "plugin-reviewer.md", document, []string{
		"не предъявляется",
		"отдельного требования к `subagentModels`",
	})

	for _, line := range strings.Split(document, "\n") {
		if strings.Contains(line, "stack_map") && !strings.Contains(line, "нет") {
			t.Errorf("plugin-reviewer.md presents stack_map as the stack plugin mechanism: %q", strings.TrimSpace(line))
		}
	}
}
