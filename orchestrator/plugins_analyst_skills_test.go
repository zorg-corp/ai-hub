package orchestrator_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func readAnalystSkill(t *testing.T, name string) (map[string]any, string) {
	t.Helper()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "skills", name, "SKILL.md")
	header, body := splitAnalystFrontmatter(t, path)
	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}
	if got := fmt.Sprint(metadata["name"]); got != name {
		t.Errorf("%s declares name %q, want %q", path, got, name)
	}
	return metadata, body
}

func assertAnalystSkillOrchestratorTools(t *testing.T, name string, metadata map[string]any, want string) {
	t.Helper()
	if got := fmt.Sprint(metadata["allowed-tools"]); got != want {
		t.Errorf("%s allowed-tools = %q, want %q", name, got, want)
	}
	if metadata["disable-model-invocation"] != true {
		t.Errorf("%s must set disable-model-invocation: true, got %v", name, metadata["disable-model-invocation"])
	}
}

func assertAnalystSkillOrchestrator(t *testing.T, name string, metadata map[string]any) {
	t.Helper()
	assertAnalystSkillOrchestratorTools(t, name, metadata, "Agent")
}

func assertAnalystSkillContains(t *testing.T, name string, body string, tokens []string) {
	t.Helper()
	lower := strings.ToLower(body)
	for _, token := range tokens {
		if !strings.Contains(lower, strings.ToLower(token)) {
			t.Errorf("%s skill does not declare %q", name, token)
		}
	}
}

func TestAnalystDiscussSkillCreatesSessionArtifacts(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "discuss")
	assertAnalystSkillOrchestrator(t, "discuss", metadata)
	assertAnalystSkillContains(t, "discuss", body, []string{
		"analyst:analyst",
		"ровно один раз",
		"не создавай файлы сам",
		"prompt.md",
		"notes.md",
		"summary.md",
		"session-notes.md",
		"session-summary.md",
		"docs/index.md",
		"search_nodes",
		"open_nodes",
		"sequential-thinking",
		"/analyst:memory-sync",
		"дословн",
	})
}

func TestAnalystResumeSkillRestoresActiveSession(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "resume")
	assertAnalystSkillOrchestrator(t, "resume", metadata)
	assertAnalystSkillContains(t, "resume", body, []string{
		"analyst:analyst",
		"status active",
		"prompt.md",
		"notes.md",
		"open_questions",
		"search_nodes",
		"open_nodes",
		"выбор пользователя",
		"не ищи сессии",
	})
}

func TestAnalystImpactAnalysisDefaultsToSessionArtifact(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "impact-analysis")
	assertAnalystSkillOrchestrator(t, "impact-analysis", metadata)
	assertAnalystSkillContains(t, "impact-analysis", body, []string{
		"analyst:analyst",
		"impact.md",
		"каталоге черновиков",
		"draft.md",
		"каталоге долгосрочных аудитов",
		"core-workflow:workspace-paths",
		"единственный случай записи",
		"--audit",
		"исходный код приложения, конфигурацию и инфраструктуру не изменяй",
		"read-only db mcp",
		"search_nodes",
		"open_nodes",
	})
}

func TestAnalystStatusSkillIsReadOnly(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "status")
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Read, Glob" {
		t.Errorf("status allowed-tools = %q, want %q", got, "Read, Glob")
	}
	tools := fmt.Sprint(metadata["allowed-tools"])
	for _, forbidden := range []string{"Write", "Edit", "Agent", "Bash", "mcp__"} {
		if strings.Contains(tools, forbidden) {
			t.Errorf("status allowed-tools %q declares forbidden tool %q", tools, forbidden)
		}
	}
	assertAnalystSkillContains(t, "status", body, []string{
		"не изменяй ни один файл",
		"не изменяет файлы",
		"набор инструментов ограничен `read` и `glob`",
		"mcp-инструменты не вызываются",
	})
}

func TestAnalystSkillsDegradeWithoutMCP(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"discuss": {
			"graceful degradation",
			"проверить доступность",
			"не является ошибкой",
			"markdown",
		},
		"resume": {
			"graceful degradation",
			"проверить доступность",
			"не является ошибкой",
			"markdown",
		},
		"impact-analysis": {
			"graceful degradation",
			"проверить доступность",
			"не является ошибкой",
			"markdown",
		},
		"status": {
			"graceful degradation",
			"mcp-инструменты не вызываются",
			"не вызывает ошибок",
			"markdown",
		},
	}
	for name, tokens := range cases {
		name, tokens := name, tokens
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			metadata, body := readAnalystSkill(t, name)
			if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "mcp__") {
				t.Errorf("%s declares direct MCP tools: %q", name, tools)
			}
			assertAnalystSkillContains(t, name, body, tokens)
		})
	}
}
