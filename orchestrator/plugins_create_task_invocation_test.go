package orchestrator_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func createTaskSkillPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "skills", "create-task", "SKILL.md")
}

func assertCreateTaskSkillContains(t *testing.T, scope string, body string, tokens []string) {
	t.Helper()
	lower := strings.ToLower(body)
	for _, token := range tokens {
		if !strings.Contains(lower, strings.ToLower(token)) {
			t.Errorf("create-task %s does not declare %q", scope, token)
		}
	}
}

func TestCreateTaskSkillFrontmatterIsModelInvocable(t *testing.T) {
	t.Parallel()
	path := createTaskSkillPath(t)
	header, _ := splitAnalystFrontmatter(t, path)
	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}
	if got := fmt.Sprint(metadata["name"]); got != "create-task" {
		t.Errorf("%s declares name %q, want %q", path, got, "create-task")
	}
	if strings.TrimSpace(fmt.Sprint(metadata["description"])) == "" {
		t.Errorf("%s declares empty description", path)
	}
	hint := fmt.Sprint(metadata["argument-hint"])
	for _, flag := range []string{"--quick", "--sprint"} {
		if !strings.Contains(hint, flag) {
			t.Errorf("%s argument-hint %q does not document %q", path, hint, flag)
		}
	}
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Agent, AskUserQuestion, Skill" {
		t.Errorf("%s allowed-tools = %q, want %q", path, got, "Agent, AskUserQuestion, Skill")
	}
	if value, ok := metadata["disable-model-invocation"]; ok {
		t.Errorf("%s must stay model-invocable, but declares disable-model-invocation: %v", path, value)
	}
}

func TestCreateTaskSkillStageOneMenuGatesTaskSlicing(t *testing.T) {
	t.Parallel()
	path := createTaskSkillPath(t)
	_, body := splitAnalystFrontmatter(t, path)
	section := extractDocumentSection(t, body, "## Шаг 4: Меню утверждения после Этапа 1", "## Шаг 5:")
	assertCreateTaskSkillContains(t, "stage-one menu", section, []string{
		"вернул отчёт-план",
		"Утвердить план и нарезать задачи (Recommended)",
		"Ответить на открытые вопросы / внести правки",
		"Отправить план аналитику (/analyst:consult)",
		"Остановиться на отчёте-плане",
		"Продублируй вопрос и все четыре варианта обычным текстом",
		"`--no-menu --plan <путь отчёта-плана>`",
		"/analyst:consult --no-menu --plan",
		"без слота эскалации (три варианта",
		"отчёт-план → меню Шага 4 → Этап 2",
		"без создания файлов задач",
	})
	assertCreateTaskSkillContains(t, "menu composition", body, []string{
		"Состав меню Шага 4 фиксирован: четыре варианта, а после fallback `Skill` — три",
	})

	stageOne := strings.Index(body, "## Шаг 4:")
	stageTwo := strings.Index(body, "## Шаг 5:")
	if stageOne < 0 || stageTwo < 0 || stageOne >= stageTwo {
		t.Fatalf("%s does not place the approval menu before stage two", path)
	}
}

func TestCreateTaskSkillPostSliceMenuPrintsRunnerCommands(t *testing.T) {
	t.Parallel()
	path := createTaskSkillPath(t)
	_, body := splitAnalystFrontmatter(t, path)
	section := extractDocumentSection(t, body, "## Шаг 6: Меню запуска после нарезки (Этап 2 и `--quick`)", "## Headless и fallback")
	assertCreateTaskSkillContains(t, "stage-six menu", section, []string{
		"Запустить весь спринт: /core-workflow:run-sprint <sprint-id> (Recommended)",
		"Запустить первую задачу: /core-workflow:run-task <sprint-id>/<NNNN>",
		"Завершить без запуска (проверю задачи вручную)",
		"Продублируй сводный список задач и все три варианта обычным текстом",
		"напечатай готовую копируемую команду",
		"В режиме `--quick` используй это же меню",
		"Не вызывай команды запуска через инструмент `Skill`",
		"`Skill` разрешён только для `analyst:consult`",
	})
}

func TestCreateTaskSkillHonorsWriteGateAndHeadlessFallback(t *testing.T) {
	t.Parallel()
	path := createTaskSkillPath(t)
	_, body := splitAnalystFrontmatter(t, path)
	fallback := extractDocumentSection(t, body, "## Headless и fallback", "## Write-Gate и границы записи")
	assertCreateTaskSkillContains(t, "headless fallback", fallback, []string{
		"`AskUserQuestion` недоступен",
		"не считай это ошибкой",
		"выведи только текстовую сводку",
		"без вызова инструмента",
		"не жди ответа",
		"без файлов задач в очереди",
	})
	gateIndex := strings.Index(body, "## Write-Gate и границы записи")
	if gateIndex < 0 {
		t.Fatalf("%s is missing the Write-Gate section", path)
	}
	assertCreateTaskSkillContains(t, "write gate", body[gateIndex:], []string{
		"единственное подтверждение записи файлов задач",
		"файлы в очередь не создаются",
		"гарантирует отсутствие новых файлов в очереди",
		"не получает `Write`/`Edit`",
		"текстовый дубль обязателен",
	})
}

func TestPluginAuthoringRulesDescribeModelInvocableInteractiveSkills(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), ".claude", "rules", "plugin-authoring.md")
	rule := strings.ToLower(readDocFile(t, path))
	for _, token := range []string{
		"`discuss`",
		"`create-task`",
		"модельно-инвокабельны",
		"`disable-model-invocation`",
		"write-gate",
		"подтверждается человеком",
		"`analyst:to-task`",
	} {
		if !strings.Contains(rule, token) {
			t.Errorf("%s does not describe model-invocable interactive skills: missing %q", path, token)
		}
	}
}
