package orchestrator_test

import (
	"path/filepath"
	"strings"
	"testing"
)

func readRunSprintSkill(t *testing.T) string {
	t.Helper()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "skills", "run-sprint", "SKILL.md")
	return readDocFile(t, path)
}

func assertRunSprintContains(t *testing.T, label string, body string, tokens []string) {
	t.Helper()
	for _, token := range tokens {
		if !strings.Contains(body, token) {
			t.Errorf("run-sprint %s does not declare %q", label, token)
		}
	}
}

func assertRunSprintOrder(t *testing.T, label string, body string, tokens []string) {
	t.Helper()
	previous := -1
	for _, token := range tokens {
		index := strings.Index(body, token)
		if index < 0 {
			t.Errorf("run-sprint %s does not contain %q", label, token)
			continue
		}
		if index <= previous {
			t.Errorf("run-sprint %s places %q before the previous token", label, token)
		}
		previous = index
	}
}

func fencedRunSprintLines(document string) map[int]bool {
	inside := false
	fenced := make(map[int]bool)
	for number, line := range strings.Split(document, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inside = !inside
			fenced[number] = true
			continue
		}
		fenced[number] = inside
	}
	return fenced
}

func TestRunSprintStepTwoSummaryPrecedesMenuAndSurvivesStopPoints(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	stepTwo := extractDocumentSection(t, skill, "## Шаг 2: Итог прогона спринта", "## Меню остановки и после спринта")
	assertRunSprintContains(t, "Шаг 2", stepTwo, []string{
		"Сводка прогона печатается всегда и строго до меню",
		"независимо от того, закрыт спринт полностью или прогон остановлен на точке 1.2/1.4",
		"**Обязательное меню «после спринта»** показывается только после сводки пункта 2",
		"после выбора «Завершить прогон» управление переходит в этот шаг",
		"Шаг 2 (сводка и меню «после спринта») всё равно выводится",
	})

	stopPoints := map[string]string{
		"дедлок зависимостей":     "останови цикл",
		"остановка после blocked": "немедленно останови прогон спринта",
	}
	for name, marker := range stopPoints {
		line := documentLineContaining(t, skill, marker)
		assertRunSprintOrder(t, "точка "+name, line, []string{"сводку", "меню остановки"})
	}

	actions := extractDocumentSection(t, skill, "### 3. Действия по выбору", "### 4. Запрет изменений при эскалации")
	finishLine := documentLineContaining(t, actions, "`Завершить прогон` (точки 1.2/1.4)")
	assertRunSprintContains(t, "действие «Завершить прогон»", finishLine, []string{
		"переходи к **Шагу 2**",
		"выводятся всегда",
	})
}

func TestRunSprintMenuVariantsAndRecommendationFollowQueueState(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	composition := extractDocumentSection(t, skill, "### 1. Состав и условная рекомендация", "### 2. Меню и текстовый дубль")
	cases := []struct {
		variant string
		tokens  []string
	}{
		{variant: "`Отправить разбор аналитику`", tokens: []string{"`blocked`", "`NOTE-XX`", "`open`"}},
		{variant: "`Запустить run-sprint/run-task`", tokens: []string{"`pending`", "`in_progress`", "`review`"}},
		{variant: "`Архивировать спринт`", tokens: []string{"очередь чистая", "`pending`/`in_progress`/`review`/`blocked`", "`open` `NOTE-XX`"}},
		{variant: "`Завершить`", tokens: []string{"всегда"}},
	}
	for _, tc := range cases {
		line := documentLineContaining(t, composition, tc.variant+" |")
		assertRunSprintContains(t, "вариант "+tc.variant, line, tc.tokens)
	}

	recommendation := extractDocumentSection(t, skill, "Пометка `(Recommended)`", "### 2. Меню и текстовый дубль")
	assertRunSprintContains(t, "рекомендация", recommendation, []string{"по первому выполнившемуся условию"})
	assertRunSprintOrder(t, "рекомендация", recommendation, []string{
		"`Отправить разбор аналитику (Recommended)`",
		"`Запустить run-sprint/run-task (Recommended)`",
		"`Архивировать спринт (Recommended)`",
	})
	if strings.Contains(recommendation, "`Завершить (Recommended)`") || strings.Contains(recommendation, "`Завершить прогон (Recommended)`") {
		t.Error("run-sprint recommendation marks the unconditional option as (Recommended)")
	}
	assertRunSprintContains(t, "рекомендация", recommendation, []string{"Безусловный вариант `(Recommended)` не получает"})
}

func TestRunSprintMenuAndTextDuplicateMatchVerbatimInSummaryBeforeMenuOrder(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	duplicate := extractDocumentSection(t, skill, "### 2. Меню и текстовый дубль", "### 3. Действия по выбору")
	assertRunSprintContains(t, "текстовый дубль", duplicate, []string{
		"Подписи в меню и в текстовом дубле совпадают дословно, включая `(Recommended)`",
		"следуют в одном и том же порядке",
		"Если `AskUserQuestion` недоступен, выведи те же подписи с той же пометкой текстом",
	})

	assertRunSprintContains(t, "порядок вывода", skill, []string{
		"Во всех точках порядок вывода — «сводка → меню»",
	})
	assertRunSprintOrder(t, "порядок «сводка → меню»", skill, []string{
		"## Шаг 2: Итог прогона спринта",
		"Сводка прогона печатается всегда и строго до меню",
		"Обязательное меню «после спринта»",
		"## Меню остановки и после спринта",
	})
}

func TestRunSprintSprintReportPathLiteralStaysInFallbackCommandsOnly(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)
	fenced := fencedRunSprintLines(skill)

	occurrences := 0
	for number, line := range strings.Split(skill, "\n") {
		if !strings.Contains(line, "sprint-report.md") {
			continue
		}
		occurrences++
		if !fenced[number] {
			t.Errorf("run-sprint line %d declares sprint-report.md outside fenced fallback commands: %s", number+1, strings.TrimSpace(line))
		}
		if !strings.HasPrefix(strings.TrimSpace(line), "/analyst:consult") {
			t.Errorf("run-sprint line %d declares sprint-report.md outside a copyable fallback command: %s", number+1, strings.TrimSpace(line))
		}
	}
	if occurrences == 0 {
		t.Error("run-sprint fallback block is missing the sprint-report.md command")
	}

	stepTwo := extractDocumentSection(t, skill, "## Шаг 2: Итог прогона спринта", "## Меню остановки и после спринта")
	assertRunSprintContains(t, "Шаг 2", stepTwo, []string{
		"Литерал пути к сводному отчёту вне копируемых fallback-команд не печатай",
		"путь бери из справочника путей",
	})

	fallback := extractDocumentSection(t, skill, "### 5. Fallback", "### 6. Поведение без интерактивного пользователя")
	assertRunSprintContains(t, "fallback", fallback, []string{
		"/analyst:consult --no-menu --report .ai-workspace/reports/<sprint-id>/sprint-report.md",
	})

	headlessIndex := strings.Index(skill, "### 6. Поведение без интерактивного пользователя")
	if headlessIndex < 0 {
		t.Fatal("run-sprint is missing the headless section")
	}
	assertRunSprintContains(t, "headless", skill[headlessIndex:], []string{
		"меню выводится только текстом",
		"не вызывай `Skill` и не жди ответа",
		"Статусы задач, `attempt` и `active_agent` при эскалации не меняются",
	})

	actions := extractDocumentSection(t, skill, "### 3. Действия по выбору", "### 4. Запрет изменений при эскалации")
	assertRunSprintContains(t, "действия", actions, []string{
		"статусы задач, `attempt` и `active_agent` при этом не меняй",
		"без дополнительных правок статусов задач, `attempt` и `active_agent`",
	})

	escalation := extractDocumentSection(t, skill, "### 4. Запрет изменений при эскалации", "### 5. Fallback")
	assertRunSprintContains(t, "эскалация", escalation, []string{
		"не меняй `status` задач, `active_agent` и счётчик `attempt`",
	})
}
