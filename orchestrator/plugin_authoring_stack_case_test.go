package orchestrator_test

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginAuthoringRuleDescribesStackCaseBranching(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), ".claude", "rules", "plugin-authoring.md")
	rule := readDocFile(t, path)
	section := extractDocumentSection(t, rule, "6. **Актуализация `README.md` и `bin/`:**", "7. **Исключения из `kebab-case`")

	for _, token := range []string{"ветвлением `case`", "bin/init-project.sh"} {
		if !strings.Contains(section, token) {
			t.Errorf("plugin-authoring.md item 6 does not describe %q", token)
		}
	}

	for _, line := range strings.Split(section, "\n") {
		if strings.Contains(line, "stack_map") && !strings.Contains(line, "нет") {
			t.Errorf("plugin-authoring.md item 6 presents stack_map as the stack plugin mechanism: %q", strings.TrimSpace(line))
		}
	}
}
