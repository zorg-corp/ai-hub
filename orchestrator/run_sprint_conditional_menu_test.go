package orchestrator_test

import (
	"strings"
	"testing"
)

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
	assertDocumentContains(t, "run-sprint Шаг 2", stepTwo, []string{
		"Сводка прогона печатается всегда и строго до меню",
		"независимо от того, закрыт спринт полностью или прогон остановлен на точке 1.2/1.4",
		"Открытые некритические замечания `NOTE-XX`",
		"не включают эскалацию и не блокируют архивацию",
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
		assertDocumentOrder(t, "run-sprint точка "+name, line, []string{"сводку", "меню остановки"})
	}

	actions := extractDocumentSection(t, skill, "### 3. Действия по выбору", "### 4. Запрет изменений при эскалации")
	finishLine := documentLineContaining(t, actions, "`Завершить прогон` (точки 1.2/1.4)")
	assertDocumentContains(t, "run-sprint действие «Завершить прогон»", finishLine, []string{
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
		{variant: "`Отправить разбор аналитику`", tokens: []string{"`blocked`"}},
		{variant: "`Запустить run-sprint/run-task`", tokens: []string{"`pending`", "`in_progress`", "`review`", "нет задач в `blocked`"}},
		{variant: "`Архивировать спринт`", tokens: []string{"`pending`/`in_progress`/`review`/`blocked`", "`NOTE-XX`"}},
		{variant: "`Завершить`", tokens: []string{"всегда"}},
	}
	for _, tc := range cases {
		line := documentLineContaining(t, composition, tc.variant+" |")
		assertDocumentContains(t, "run-sprint вариант "+tc.variant, line, tc.tokens)
	}

	escalation := documentLineContaining(t, composition, "`Отправить разбор аналитику` |")
	if strings.Contains(escalation, "NOTE-XX") {
		t.Errorf("run-sprint escalation variant must not depend on NOTE-XX: %s", strings.TrimSpace(escalation))
	}
	archive := documentLineContaining(t, composition, "`Архивировать спринт` |")
	if !strings.Contains(archive, "`NOTE-XX`") {
		t.Errorf("run-sprint archive variant must stay visible with open NOTE-XX: %s", strings.TrimSpace(archive))
	}

	recommendation := extractDocumentSection(t, skill, "Пометка `(Recommended)`", "### 2. Меню и текстовый дубль")
	assertDocumentContains(t, "run-sprint рекомендация", recommendation, []string{"по первому выполнившемуся условию"})
	assertDocumentOrder(t, "run-sprint рекомендация", recommendation, []string{
		"`Отправить разбор аналитику (Recommended)`",
		"`Архивировать спринт (Recommended)`",
		"`Запустить run-sprint/run-task (Recommended)`",
	})
	if strings.Contains(recommendation, "`Завершить (Recommended)`") || strings.Contains(recommendation, "`Завершить прогон (Recommended)`") {
		t.Error("run-sprint recommendation marks the unconditional option as (Recommended)")
	}
	assertDocumentContains(t, "run-sprint рекомендация", recommendation, []string{"Безусловный вариант `(Recommended)` не получает"})
}

func TestRunSprintCleanQueueTransitionsToStepTwo(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	stepZero := extractDocumentSection(t, skill, "## Шаг 0: Инициализация и выбор спринта", "## Шаг 1: Цикл выполнения очереди спринта")
	assertDocumentContains(t, "run-sprint Шаг 0 чистая очередь", documentLineContaining(t, stepZero, "все задачи в `done`"), []string{
		"не завершай работу",
		"переходи к Шагу 2",
		"сводка прогона",
		"меню «после спринта»",
	})
	assertDocumentContains(t, "run-sprint Шаг 0 пустая очередь", documentLineContaining(t, stepZero, "директория задач пуста"), []string{
		"заверши работу",
	})
	assertDocumentContains(t, "run-sprint Шаг 0 очередь из blocked", documentLineContaining(t, stepZero, "но есть задачи в `blocked`"), []string{
		"не завершай работу",
		"переходи к Шагу 2",
		"меню «после спринта»",
		"эскалацией разбора",
	})
	assertDocumentContains(t, "run-sprint Шаг 0 без активного спринта", documentLineContaining(t, stepZero, "активных спринтов нет"), []string{
		"заверши работу",
	})
}

func TestRunSprintEscalationRepeatsMenuWithoutEscalationSlot(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	actions := extractDocumentSection(t, skill, "### 3. Действия по выбору", "### 4. Запрет изменений при эскалации")
	escalation := documentLineContaining(t, actions, "повторно выведи меню через `AskUserQuestion`")
	assertDocumentContains(t, "run-sprint повторное меню после эскалации", escalation, []string{
		"без слота эскалации",
		"«Архивировать спринт» и безусловный вариант",
		"«Завершить прогон» на точках 1.2/1.4 и «Завершить» на точке `после спринта`",
		"Fallback без `AskUserQuestion` — тот же набор вариантов текстом",
	})
	if strings.Contains(skill, "единственный оставшийся вариант — Завершить") {
		t.Error("run-sprint still collapses the menu to a single textual finish variant")
	}
}

func TestRunSprintMenuAndTextDuplicateMatchVerbatimInSummaryBeforeMenuOrder(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	duplicate := extractDocumentSection(t, skill, "### 2. Меню и текстовый дубль", "### 3. Действия по выбору")
	assertDocumentContains(t, "run-sprint текстовый дубль", duplicate, []string{
		"Подписи в меню и в текстовом дубле совпадают дословно, включая `(Recommended)`",
		"следуют в одном и том же порядке",
		"Если `AskUserQuestion` недоступен, выведи те же подписи с той же пометкой текстом",
	})

	assertDocumentContains(t, "run-sprint порядок вывода", skill, []string{
		"Во всех точках порядок вывода — «сводка → меню»",
	})
	assertDocumentOrder(t, "run-sprint порядок «сводка → меню»", skill, []string{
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
	assertDocumentContains(t, "run-sprint Шаг 2", stepTwo, []string{
		"Литерал пути к сводному отчёту вне копируемых fallback-команд не печатай",
		"путь бери из справочника путей",
	})

	fallback := extractDocumentSection(t, skill, "### 5. Fallback", "### 6. Поведение без интерактивного пользователя")
	assertDocumentContains(t, "run-sprint fallback", fallback, []string{
		"/analyst:consult --no-menu --report .ai-workspace/reports/<sprint-id>/sprint-report.md",
	})

	headlessIndex := strings.Index(skill, "### 6. Поведение без интерактивного пользователя")
	if headlessIndex < 0 {
		t.Fatal("run-sprint is missing the headless section")
	}
	assertDocumentContains(t, "run-sprint headless", skill[headlessIndex:], []string{
		"меню выводится только текстом",
		"не вызывай `Skill` и не жди ответа",
		"Статусы задач, `attempt` и `active_agent` при эскалации не меняются",
	})

	actions := extractDocumentSection(t, skill, "### 3. Действия по выбору", "### 4. Запрет изменений при эскалации")
	assertDocumentContains(t, "run-sprint действия", actions, []string{
		"статусы задач и `active_agent` при выборе не меняются",
		"без дополнительных правок статусов задач, `attempt` и `active_agent`",
	})

	escalation := extractDocumentSection(t, skill, "### 4. Запрет изменений при эскалации", "### 5. Fallback")
	assertDocumentContains(t, "run-sprint эскалация", escalation, []string{
		"не меняй `status` задач, `active_agent` и счётчик `attempt`",
	})
}
