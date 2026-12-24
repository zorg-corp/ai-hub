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
	wantTools := "Agent, AskUserQuestion, Read, Glob, Write, Edit"
	if got := fmt.Sprint(metadata["allowed-tools"]); got != wantTools {
		t.Errorf("discuss allowed-tools = %q, want %q", got, wantTools)
	}
	if value, ok := metadata["disable-model-invocation"]; ok {
		t.Errorf("discuss must stay model-invocable, but declares disable-model-invocation: %v", value)
	}
	if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "mcp__") {
		t.Errorf("discuss declares direct MCP tools: %q", tools)
	}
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
		"askuserquestion",
		"(recommended)",
		"--finish",
		"подхвати текущую сессию",
		"главном контексте",
		"материализац",
		"валидир",
	})
}

func TestAnalystFinishSkillDeclaresOrchestratorTools(t *testing.T) {
	t.Parallel()
	metadata, _ := readAnalystSkill(t, "finish")
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Agent, AskUserQuestion, Read, Glob, Write, Edit" {
		t.Errorf("finish allowed-tools = %q, want %q", got, "Agent, AskUserQuestion, Read, Glob, Write, Edit")
	}
	if metadata["disable-model-invocation"] != true {
		t.Errorf("finish must set disable-model-invocation: true, got %v", metadata["disable-model-invocation"])
	}
}

func TestAnalystFinishSkillReferencesSummaryAndHandoff(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "finish")
	assertAnalystSkillContains(t, "finish", body, []string{
		"--session",
		"summary.md",
		"/analyst:memory-sync",
		"/analyst:to-task",
	})
}

func TestAnalystFinishSkillForbidsDirectCreateTaskSuggestion(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "finish")
	lower := strings.ToLower(body)
	if !strings.Contains(lower, "запрещено предлагать прямой вызов `/core-workflow:create-task`") {
		t.Errorf("finish skill does not forbid suggesting direct /core-workflow:create-task")
	}
	if !strings.Contains(lower, "при переходе в разработку всегда используется `/analyst:to-task`") {
		t.Errorf("finish skill does not require /analyst:to-task for the development handoff")
	}
	assertNoDirectCreateTaskSuggestion(t, "finish", body)
}

func assertNoDirectCreateTaskSuggestion(t *testing.T, name string, body string) {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		if !strings.Contains(line, "/core-workflow:create-task") {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "запрещено") || strings.Contains(lower, "не предлагай") || strings.Contains(lower, "не рекомендуй") {
			continue
		}
		t.Errorf("%s skill suggests direct /core-workflow:create-task: %q", name, strings.TrimSpace(line))
	}
}

func TestAnalystFinishSkillOffersNextStepMenu(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "finish")
	if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "Skill") {
		t.Errorf("finish must not declare the Skill tool: chains are shown as copyable commands, got %q", tools)
	}
	assertAnalystSkillContains(t, "finish", body, []string{
		"askuserquestion",
		"продублируй полный список обычным текстом",
		"/analyst:memory-sync` → `/analyst:to-task",
		"/analyst:impact-analysis` → `/analyst:to-task",
		"/analyst:archive",
		"(recommended)",
		"пайплайн дискуссии",
		"утверждения плана",
	})
}

func TestAnalystDiscussSkillOffersSessionControlAndHandoffMenus(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "discuss")
	if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "Skill") {
		t.Errorf("discuss must not declare the Skill tool: chains are shown as copyable commands, got %q", tools)
	}
	assertAnalystSkillContains(t, "discuss", body, []string{
		"продолжить обсуждение по вопросам выше",
		"(recommended — если остались критичные развилки)",
		"/analyst:impact-analysis",
		"/analyst:hypothesis",
		"/analyst:finish",
		"не предлагай",
		"/analyst:memory-sync` → `/analyst:to-task",
		"/analyst:archive",
		"пайплайн дискуссии",
	})
}

func TestAnalystDiscussSkillForbidsDirectCreateTaskSuggestion(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "discuss")
	lower := strings.ToLower(body)
	if !strings.Contains(lower, "прямой вызов `/core-workflow:create-task` не предлагай") {
		t.Errorf("discuss skill does not forbid suggesting direct /core-workflow:create-task")
	}
	if !strings.Contains(lower, "при переходе в разработку всегда используется `/analyst:to-task`") {
		t.Errorf("discuss skill does not require /analyst:to-task for the development handoff")
	}
	assertNoDirectCreateTaskSuggestion(t, "discuss", body)
}

func TestAnalystResumeSkillOffersSessionControlMenu(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "resume")
	if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "Skill") {
		t.Errorf("resume must not declare the Skill tool: commands are shown for manual runs, got %q", tools)
	}
	assertAnalystSkillContains(t, "resume", body, []string{
		"продолжить обсуждение по вопросам выше",
		"/analyst:impact-analysis",
		"/analyst:hypothesis",
		"/analyst:finish",
		"askuserquestion",
		"(recommended)",
	})
}

func TestAnalystResumeSkillRestoresActiveSession(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "resume")
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Agent, AskUserQuestion" {
		t.Errorf("resume allowed-tools = %q, want %q", got, "Agent, AskUserQuestion")
	}
	if metadata["disable-model-invocation"] != true {
		t.Errorf("resume must set disable-model-invocation: true, got %v", metadata["disable-model-invocation"])
	}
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
		"askuserquestion",
		"текущую сессию",
	})
}

func TestAnalystImpactAnalysisDefaultsToSessionArtifact(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "impact-analysis")
	assertAnalystSkillOrchestratorTools(t, "impact-analysis", metadata, "Agent, AskUserQuestion")
	if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "mcp__") {
		t.Errorf("impact-analysis declares direct MCP tools: %q", tools)
	}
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
		"askuserquestion",
		"(recommended)",
		"текущую сессию",
		"указател",
		"повторным запуском",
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
		"указатель",
		"только читай",
		"read-only",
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
