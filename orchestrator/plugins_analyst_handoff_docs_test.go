package orchestrator_test

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginAuthoringRulesDescribeHandoffModelInvocation(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), ".claude", "rules", "plugin-authoring.md")
	rule := strings.ToLower(readDocFile(t, path))
	section := strings.ToLower(extractDocumentSection(t, rule, "4. **скиллы", "5. **скрипты хуков"))

	tokens := []string{
		"`analyst:handoff`",
		"модельно-инвокабельны",
		"`disable-model-invocation`",
		"`skill`",
		"`askuserquestion`",
		"исключительно для `analyst:handoff`",
		"прямой вызов `create-task`",
		"`discuss`",
		"`finish`",
		"`resume`",
		"`create-task`",
		"write-gate",
		"подтверждается человеком",
		"`analyst:to-task`",
	}
	for _, token := range tokens {
		if !strings.Contains(section, token) {
			t.Errorf("%s item 4 does not describe handoff model invocation and Skill boundaries: missing %q", path, token)
		}
	}
}

func TestAnalystADRDeclaresHandoffModelInvocation(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	path := filepath.Join(root, "docs", "adr", "0007-analyst-analysis-workspace.md")
	adr := readDocFile(t, path)
	decision := extractDocumentSection(t, adr, "## Решение (Decision)", "## Альтернативы (Considered Options)")

	tokens := []string{
		"14. Модельная инвокация `handoff`",
		"`disable-model-invocation`",
		"инструментом `Skill`",
		"`discuss`",
		"`finish`",
		"`resume`",
		"`AskUserQuestion`",
		"`summarized`",
		"`--sprint=<id>`",
		"исключительно для `analyst:handoff`",
		"`summary.md`",
		"главный контекст",
		"строго валидированному пути",
		"дословно",
		"не создаёт, не изменяет и не удаляет `summary.md`",
		"Модельная инвокация `create-task`",
		"инструмент `Skill`",
		"`--no-create-task`",
	}
	for _, token := range tokens {
		if !strings.Contains(decision, token) {
			t.Errorf("%s does not declare handoff model invocation and preserve the decision tokens: missing %q", path, token)
		}
	}
}

func TestAnalystReadmesDescribeHandoffMenuAutostart(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	cases := []struct {
		name  string
		path  string
		start string
		end   string
		extra []string
	}{
		{
			name:  "plugins-doc",
			path:  filepath.Join(root, "docs", "plugins", "analyst.md"),
			start: "# analyst",
			end:   "Назад к индексу плагинов",
			extra: []string{"Модельно-инвокабельный `handoff`", "запускается через `Skill` из меню"},
		},
		{
			name:  "analyst-docs-section",
			path:  filepath.Join(root, "docs", "plugins", "analyst.md"),
			start: "**Скиллы (`/analyst:<skill>`):**",
			end:   "**Эскалация из `core-workflow`:**",
			extra: []string{"Модельно-инвокабельный `handoff`", "запускается через `Skill` из меню"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			document := extractDocumentSection(t, readDocFile(t, tc.path), tc.start, tc.end)
			tokens := append([]string{
				"`Skill`",
				"`discuss`",
				"`finish`",
				"`resume`",
				"исключительно для `analyst:handoff`",
				"из меню",
				"`summarized`",
			}, tc.extra...)
			for _, token := range tokens {
				if !strings.Contains(document, token) {
					t.Errorf("%s does not describe handoff menu autostart and Skill boundaries: missing %q", tc.path, token)
				}
			}
		})
	}
}

func TestAnalystManifestsDeclareHandoffReleaseVersion(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	for _, manifest := range []string{".claude-plugin", ".cursor-plugin"} {
		path := filepath.Join(root, "plugins", "analyst", manifest, "plugin.json")
		if got := readPluginManifestVersion(t, path); got != "1.8.5" {
			t.Errorf("%s version = %q, want %q", path, got, "1.8.5")
		}
	}
}

func TestDocsIndexDescribesHandoffMenuInvocation(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	index := readDocFile(t, filepath.Join(root, "docs", "index.md"))
	line := documentLineContaining(t, index, "[0007 —")

	for _, token := range []string{"модельный вызов `handoff`", "из меню `discuss`/`finish`/`resume`", "через `Skill`"} {
		if !strings.Contains(line, token) {
			t.Errorf("docs/index.md ADR 0007 entry does not describe %q: %s", token, line)
		}
	}
}
