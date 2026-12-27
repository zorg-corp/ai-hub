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

func assertAnalystHandoffFirstMenuItem(t *testing.T, name string, body string) {
	t.Helper()
	line := strings.TrimSpace(documentLineContaining(t, body, "**Полный цикл одной командой (Recommended):** `/analyst:handoff`"))
	if !strings.HasPrefix(line, "1. **") {
		t.Errorf("%s does not offer /analyst:handoff as the first menu item: %s", name, line)
	}
	if !strings.Contains(strings.ToLower(line), "(recommended)") {
		t.Errorf("%s does not mark /analyst:handoff as (Recommended): %s", name, line)
	}
	assertNoDirectCreateTaskSuggestion(t, name, body)
}

func TestAnalystHandoffSkillDeclaresFrontmatterContract(t *testing.T) {
	t.Parallel()
	metadata, _ := readAnalystSkill(t, "handoff")
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Agent, AskUserQuestion, Read, Glob, Write, Edit, Skill" {
		t.Errorf("handoff allowed-tools = %q, want %q", got, "Agent, AskUserQuestion, Read, Glob, Write, Edit, Skill")
	}
	if value, ok := metadata["disable-model-invocation"]; ok {
		t.Errorf("handoff must stay model-invocable, but declares disable-model-invocation: %v", value)
	}
	if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "mcp__") {
		t.Errorf("handoff declares direct MCP tools: %q", tools)
	}
	wantHint := "[<YYYY-MM-DD>-<slug>|--session=<id>] [--sprint=<sprint-id>] [--skip-memory] [--no-create-task]"
	if got := fmt.Sprint(metadata["argument-hint"]); got != wantHint {
		t.Errorf("handoff argument-hint = %q, want %q", got, wantHint)
	}
}

func TestAnalystHandoffSkillOrdersPipelineStages(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "handoff")
	previous := -1
	for _, stage := range []string{"`finish`", "`memory-sync`", "`to-task`", "`create-task`"} {
		index := strings.Index(body, stage)
		if index < 0 {
			t.Fatalf("handoff skill does not declare pipeline stage %s", stage)
		}
		if index <= previous {
			t.Errorf("handoff skill declares stage %s out of the finish → memory-sync → to-task → create-task order", stage)
		}
		previous = index
	}
	assertAnalystSkillContains(t, "handoff", body, []string{
		"первые три этапа выполняет только субагент `analyst:analyst`",
		"через инструмент `skill` ты вызываешь **ровно один** скилл — `core-workflow:create-task`",
		"`write` и `edit` разрешены ровно для одного файла — `summary.md`",
		"вызывается инструментом `skill` из меню `discuss`, `finish` и `resume`",
		"для уже финализированной сессии (`summarized`) этап 1 пропускается",
		"`memory-sync` → `to-task` → `create-task`",
	})
}

func TestAnalystHandoffSkillRepeatsSafelyAndDegrades(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "handoff")
	assertAnalystSkillContains(t, "handoff", body, []string{
		"единственное исключение — `summary.md` существующей сессии по валидированному пути",
		"финализация пропускается при статусе, отличном от `active`",
		"`summarized` пропускает финализацию",
		"archived — ничего не меняй",
		"первая ошибка этапа останавливает конвейер",
		"отсутствие плагина `memory` не является ошибкой",
		"автозапуск заменяется печатью готовой команды `create-task`",
	})
}

func TestAnalystDiscussSkillCreatesSessionArtifacts(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "discuss")
	wantTools := "Agent, AskUserQuestion, Read, Glob, Write, Edit, Skill"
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
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Agent, AskUserQuestion, Read, Glob, Write, Edit, Skill" {
		t.Errorf("finish allowed-tools = %q, want %q", got, "Agent, AskUserQuestion, Read, Glob, Write, Edit, Skill")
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
		if strings.Contains(lower, "запрещено") || strings.Contains(lower, "запрещён") || strings.Contains(lower, "не предлагай") || strings.Contains(lower, "не рекомендуй") {
			continue
		}
		t.Errorf("%s skill suggests direct /core-workflow:create-task: %q", name, strings.TrimSpace(line))
	}
}

func TestAnalystFinishSkillOffersNextStepMenu(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "finish")
	if tools := fmt.Sprint(metadata["allowed-tools"]); !strings.Contains(tools, "Skill") {
		t.Errorf("finish must declare the Skill tool for analyst:handoff autostart, got %q", tools)
	}
	assertAnalystHandoffFirstMenuItem(t, "finish", body)
	assertAnalystSkillContains(t, "finish", body, []string{
		"askuserquestion",
		"продублируй полный список обычным текстом",
		"/analyst:memory-sync` → `/analyst:to-task",
		"/analyst:impact-analysis` → `/analyst:to-task",
		"/analyst:archive",
		"(recommended)",
		"пайплайн дискуссии",
		"утверждения плана",
		"`skill` разрешён исключительно для вызова `analyst:handoff`",
		"прямой вызов `core-workflow:create-task`",
		"строго запрещён",
		"`skill(skill=\"analyst:handoff\")`",
		"`--sprint=<id>`",
	})
}

func TestAnalystDiscussSkillOffersSessionControlAndHandoffMenus(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "discuss")
	if tools := fmt.Sprint(metadata["allowed-tools"]); !strings.Contains(tools, "Skill") {
		t.Errorf("discuss must declare the Skill tool for analyst:handoff autostart, got %q", tools)
	}
	assertAnalystHandoffFirstMenuItem(t, "discuss", body)
	assertAnalystSkillContains(t, "discuss", body, []string{
		"1–2 смысловых вопроса",
		"как двигаемся дальше?",
		"продолжить обсуждение и разобрать детали (recommended)",
		"углубиться в пограничные случаи и риски",
		"всё понятно, фиксируем итог (/analyst:finish)",
		"задать свой вопрос",
		"/analyst:finish",
		"не предлагай",
		"/analyst:memory-sync` → `/analyst:to-task",
		"/analyst:archive",
		"пайплайн дискуссии",
		"`skill` разрешён исключительно для вызова `analyst:handoff`",
		"прямой вызов `core-workflow:create-task`",
		"строго запрещён",
		"`skill(skill=\"analyst:handoff\")`",
		"`--sprint=<id>`",
	})
	step3 := extractDocumentSection(t, body, "## Шаг 3: Интерактивные вопросы через AskUserQuestion", "## Шаг 4: Живой цикл продолжения")
	for _, removed := range []string{"/analyst:impact-analysis", "/analyst:hypothesis"} {
		if strings.Contains(step3, removed) {
			t.Errorf("discuss Step 3 still offers %s in the dialogue round", removed)
		}
	}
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
	if tools := fmt.Sprint(metadata["allowed-tools"]); !strings.Contains(tools, "Skill") {
		t.Errorf("resume must declare the Skill tool for analyst:handoff autostart, got %q", tools)
	}
	assertAnalystHandoffFirstMenuItem(t, "resume", body)
	assertAnalystSkillContains(t, "resume", body, []string{
		"продолжить обсуждение по вопросам выше",
		"/analyst:impact-analysis",
		"/analyst:hypothesis",
		"/analyst:finish",
		"askuserquestion",
		"(recommended)",
		"`skill` разрешён исключительно для вызова `analyst:handoff`",
		"прямой вызов `core-workflow:create-task`",
		"строго запрещён",
		"`skill(skill=\"analyst:handoff\")`",
		"`--sprint=<id>`",
	})
}

func TestAnalystResumeSkillRestoresActiveSession(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "resume")
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Agent, AskUserQuestion, Skill" {
		t.Errorf("resume allowed-tools = %q, want %q", got, "Agent, AskUserQuestion, Skill")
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

func TestAnalystDiscussStep3AsksMeaningfulQuestionsAndNavigation(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "discuss")
	step3 := extractDocumentSection(t, body, "## Шаг 3: Интерактивные вопросы через AskUserQuestion", "## Шаг 4: Живой цикл продолжения")
	assertAnalystSkillContains(t, "discuss", step3, []string{
		"1–2 смысловых вопроса по сути задачи",
		"как двигаемся дальше?",
		"продолжить обсуждение и разобрать детали (recommended)",
		"углубиться в пограничные случаи и риски",
		"всё понятно, фиксируем итог (/analyst:finish)",
	})
}

func TestAnalystDiscussSkillSynchronouslyReadsFilesAndOffersHybridCompromise(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "discuss")

	continueMode := extractDocumentSection(t, body, "Режим continue:", "Режим finish:")
	assertAnalystSkillContains(t, "discuss", continueMode, []string{
		"релевантные файлы репозитория",
		"в этом же ходе",
		"гибридный компромисс",
		"(Recommended)",
	})

	step3 := extractDocumentSection(t, body, "## Шаг 3: Интерактивные вопросы через AskUserQuestion", "## Шаг 4: Живой цикл продолжения")
	assertAnalystSkillContains(t, "discuss", step3, []string{
		"промежуточные статус-отчёты о делегировании",
		"синхронно",
		`Agent(subagent_type="analyst:analyst")`,
		"до синтеза ответа пользователю",
	})
}

func TestAnalystConsultSkillAnswersSynchronouslyWithoutDelegationAnnouncements(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "consult")

	step4 := extractDocumentSection(t, body, "## Шаг 4: Синтез живого ответа", "## Шаг 5:")
	assertAnalystSkillContains(t, "consult", step4, []string{
		"анонсом делегирования",
		"синхронно на Шаге 2",
		"готовый вывод",
		"компромиссное решение `(Recommended)`",
		"не более 1–2 развилок",
	})
}

func TestAnalystDiscussSkillPreservesWriteBarrierAndDialogueLoopSteps(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "discuss")

	barrier := extractDocumentSection(t, body, "## Барьер записи главного контекста (строго)", "## Область применения `Skill`")
	assertAnalystSkillContains(t, "discuss", barrier, []string{
		"не создавай файлы сам",
		"единственное исключение — материализация `summary.md`",
		"`write` и `edit` разрешены ровно для одного файла — `summary.md`",
	})

	step4 := extractDocumentSection(t, body, "## Шаг 4: Живой цикл продолжения", "## Шаг 5: Материализация summary.md в главном контексте")
	assertAnalystSkillContains(t, "discuss", step4, []string{
		"не проси вводить команду заново",
		"режиме `continue`",
	})

	step5 := extractDocumentSection(t, body, "## Шаг 5: Материализация summary.md в главном контексте", "## Шаг 6: Ответ пользователю")
	assertAnalystSkillContains(t, "discuss", step5, []string{
		"валидируй путь",
		"summary.md",
		"не пиши файл",
	})

	step6 := extractDocumentSection(t, body, "## Шаг 6: Ответ пользователю", "## Graceful degradation")
	assertAnalystSkillContains(t, "discuss", step6, []string{
		"прямой вызов `/core-workflow:create-task` не предлагай",
		"/analyst:to-task",
	})
}
