package orchestrator_test

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestRunSprintDeclaresParallelBatchOfUnblockedTasks(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)
	step := extractDocumentSection(t, skill, "## Шаг 1: Цикл выполнения очереди спринта", "## Шаг 2: Итог прогона спринта")

	assertDocumentContains(t, "run-sprint батч", step, []string{
		"Собери в батч **все** задачи в статусе `pending`",
		"**все** зависимости из массива `depends_on` уже имеют статус `done`",
		"**Запрещено** искусственно ограничивать батч одной задачей",
		"все они входят в батч",
		"**параллельную группу** и **последовательную очередь**",
		"не пересекаются с изменяемыми файлами",
		"волнами параллельных вызовов `Agent` в одном ходе",
		"`status: in_progress`",
		"`active_agent`",
	})

	assertDocumentOrder(t, "run-sprint батч", step, []string{
		"1. **Формирование батча разблокированных задач:**",
		"3. **Выполнение батча:**",
		"**Параллельная группа.**",
		"**Последовательная очередь.**",
	})
}

func TestArchitectAgentDeclaresTreeOfThoughtsBeforeWriteGate(t *testing.T) {
	t.Parallel()
	_, _, body := readCoreWorkflowAgent(t, "architect")
	stage := extractDocumentSection(t, body, "**Этап 1 (Стандартный режим — Отчет-план):**", "**Передача плана в главный контекст")

	assertDocumentContains(t, "architect ToT", stage, []string{
		"Tree of Thoughts (ToT)",
		"Ветвление (Branching)",
		"2–3 жизнеспособных архитектурных подхода",
		"Оценка и отсечение (Evaluation & Pruning)",
		"влияние на существующие тесты и контракты",
		"риск возвратов от `reviewer`/`tester`",
		"стоимость дальнейшей поддержки",
		"Фиксация выбора (Selection)",
		"«Подход / Плюсы / Минусы / Почему выбран или отклонён»",
		"раздел «Архитектурное решение»",
	})

	assertDocumentOrder(t, "architect ToT", stage, []string{
		"Ветвление (Branching)",
		"Оценка и отсечение (Evaluation & Pruning)",
		"Фиксация выбора (Selection)",
	})

	assertDocumentContains(t, "architect инварианты", body, []string{
		"**Запрет на правку исходного кода:**",
		"Никогда не создавай файлы в директории очередей задач до утверждения плана",
	})
}

func TestReviewerAgentDeclaresLensesAndReflexionWithStableContract(t *testing.T) {
	t.Parallel()
	path, metadata, body := readCoreWorkflowAgent(t, "reviewer")

	lenses := extractDocumentSection(t, body, "## Шаг 1: Три изолированные линзы ревью (Multi-Perspective)", "## Шаг 2: Self-Critique (Reflexion) перед вердиктом")
	assertDocumentOrder(t, "reviewer линзы", lenses, []string{
		"**Линза 1 — контракты и тесты:**",
		"**Линза 2 — краевые случаи и деградация:**",
		"**Линза 3 — синхронизация документации и правил:**",
	})
	assertDocumentContains(t, "reviewer линзы", lenses, []string{
		"строго в указанном порядке",
		"не смешивая выводы соседних линз",
	})

	reflexion := extractDocumentSection(t, body, "## Шаг 2: Self-Critique (Reflexion) перед вердиктом", "## Обязанности и правила")
	assertDocumentContains(t, "reviewer Reflexion", reflexion, []string{
		"Перед выставлением вердикта",
		"перечитай находки всех линз",
		"`CHANGES_REQUESTED`",
		"не маскируется `NOTE-XX`",
		"расхождение с документацией, правилами или заявленным контрактом",
	})

	assertDocumentOrder(t, "reviewer порядок шагов", body, []string{
		"## Шаг 1: Три изолированные линзы ревью (Multi-Perspective)",
		"## Шаг 2: Self-Critique (Reflexion) перед вердиктом",
	})

	if _, ok := metadata["tools"]; ok {
		t.Errorf("%s declares a tools allowlist instead of inheriting the role tool set", path)
	}
	disallowed := frontmatterToolList(t, path, metadata, "disallowedTools")
	for _, tool := range []string{
		"mcp__memory__read_graph",
		"mcp__memory__create_entities",
		"mcp__plugin_memory_memory__read_graph",
		"mcp__plugin_memory_memory__create_entities",
		"mcp__sequential-thinking__sequentialthinking",
		"mcp__plugin_sequential-thinking_sequential-thinking__sequentialthinking",
		"mcp__fetch__fetch",
		"mcp__plugin_fetch_fetch__fetch",
	} {
		if !slices.Contains(disallowed, tool) {
			t.Errorf("%s does not keep MCP tool %q in disallowedTools", path, tool)
		}
	}
	for _, tool := range []string{"Write", "Edit"} {
		if slices.Contains(disallowed, tool) {
			t.Errorf("%s forbids %q required for verdict reports", path, tool)
		}
	}

	verdictTemplate := readDocFile(t, filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "templates", "verdict.md"))
	assertDocumentContains(t, "reviewer вердикт", body, []string{"templates/verdict.md"})
	assertDocumentContains(t, "templates/verdict.md", verdictTemplate, []string{
		"verdict:",
		"APPROVED",
		"CHANGES_REQUESTED",
		"BLOCKED",
	})
}

func TestRunSprintDeclaresStopGuardAfterRunTaskDrainAndMaxAttempts(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)
	step := extractDocumentSection(t, skill, "## Шаг 1: Цикл выполнения очереди спринта", "## Шаг 2: Итог прогона спринта")

	assertDocumentContains(t, "run-sprint стоп-гард дренажа", step, []string{
		"После **каждого** дренажа немедленно перечитывай итоговый статус задачи",
		"при `blocked` либо сохранившемся `in_progress`/`review`",
		"упёрся в `MAX_ATTEMPTS` и не изменил статус",
		"**немедленно останови прогон**",
		"повторный `run-task` по этой задаче в том же прогоне запрещён, исключение — явный выбор пользователя «Запустить run-sprint/run-task»",
		"Автоматический перевод задачи в `blocked` не вводится",
	})

	assertDocumentContains(t, "run-sprint учёт attempt", step, []string{
		"**Учёт `attempt`.**",
		"инициализируй `attempt = 1`",
		"инкрементируй при `tester FAIL` и `reviewer CHANGES_REQUESTED`",
		"`attempt > MAX_ATTEMPTS` (`MAX_ATTEMPTS = 3`)",
		"признак исчерпания читает Шаг 1.4",
		"Для последовательной очереди счётчик ведёт `run-task`",
	})

	assertDocumentContains(t, "run-sprint контроль остановки", step, []string{
		"Проверь итоговые статусы **всех задач, обработанных в итерации**",
		"а не только задачи `pending`-батча",
		"пометки исчерпания `MAX_ATTEMPTS`",
		"**немедленно останови прогон спринта**",
	})

	assertDocumentContains(t, "run-sprint деградация Agent", step, []string{
		"**Деградация `Agent`.**",
		"не повторяй параллельную волну",
		"последовательно через **`core-workflow:run-task`** в порядке возрастания `<NNNN>`",
		"повторные параллельные попытки и зацикливание запрещены",
		"в headless-режиме меню не вызывается",
	})

	assertDocumentContains(t, "run-sprint отложенное меню", step, []string{
		"не показывай меню эскалации посреди волны",
		"единое меню остановки выводится на Шаге 1.4",
		"преждевременный интерактивный стоп посреди волны запрещён",
	})

	assertDocumentOrder(t, "run-sprint порядок стоп-гарда", step, []string{
		"1. **Формирование батча разблокированных задач:**",
		"После **каждого** дренажа немедленно перечитывай итоговый статус задачи",
		"**Учёт `attempt`.**",
		"4. **Контроль остановки после батча:**",
	})
}

func TestRunSprintRejectsRegressiveStopGuardWording(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	assertDocumentAbsent(t, "run-sprint регрессия стоп-гарда", skill, []string{
		"задачи обработанного батча",
		"повтори `run-task` по этой задаче",
		"повторно запусти `run-task` по этой задаче",
		"без остановки прогона",
		"сбрасывай `attempt`",
		"запрещён без исключения",
		"безусловно запрещён",
		"не останавливай прогон",
		"снимает стоп-гард",
	})

	assertDocumentContains(t, "run-sprint якорь стоп-гарда", skill, []string{
		"повторный `run-task` по этой задаче в том же прогоне запрещён",
		"всех задач, обработанных в итерации",
	})

	prohibition := documentLineContaining(t, skill, "повторный `run-task` по этой задаче в том же прогоне запрещён")
	assertDocumentContains(t, "run-sprint запрет повтора с исключением", prohibition, []string{
		"исключение — явный выбор пользователя «Запустить run-sprint/run-task»",
	})
}

func TestRunSprintMenuSelectionExceptionStartsNewRun(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	step := extractDocumentSection(t, skill, "## Шаг 1: Цикл выполнения очереди спринта", "## Шаг 2: Итог прогона спринта")
	assertDocumentContains(t, "run-sprint граница прогона", step, []string{
		"Запрет повторного `run-task` по этой задаче и счётчик `attempt` параллельной группы действуют в рамках одного прогона",
		"от запуска до остановки с меню",
		"повторный `run-task` по этой задаче в том же прогоне запрещён, исключение — явный выбор пользователя «Запустить run-sprint/run-task» в меню остановки",
		"который начинает новый прогон по правилам раздела «Меню остановки и после спринта»",
	})

	actions := extractDocumentSection(t, skill, "### 3. Действия по выбору", "### 4. Запрет изменений при эскалации")
	selection := documentLineContaining(t, actions, "`Запустить run-sprint/run-task` — перечитай актуальные YAML-шапки задач")
	assertDocumentContains(t, "run-sprint новый прогон по выбору меню", selection, []string{
		"Явный выбор начинает **новый прогон**",
		"снимает запрет повторного дренажа из Шага 1.1 для задач, поправленных вручную",
		"не переносит `attempt` и исчерпание `MAX_ATTEMPTS` прежнего прогона",
		"статусы задач и `active_agent` при выборе не меняются",
		"`attempt = 1` перед первой волной",
		"Стоп-гард Шага 1.4 в новом прогоне действует без изменений",
	})

	assertDocumentOrder(t, "run-sprint семантика нового прогона", selection, []string{
		"**новый прогон**",
		"не переносит `attempt`",
		"статусы задач и `active_agent` при выборе не меняются",
		"Стоп-гард Шага 1.4 в новом прогоне действует без изменений",
	})
}

func TestRunSprintPreservesBlockedDeadlockAndFourVariantMenu(t *testing.T) {
	t.Parallel()
	skill := readRunSprintSkill(t)

	deadlock := extractDocumentSection(t, skill, "2. **Проверка тупика (Deadlock / Blocked):**", "3. **Выполнение батча:**")
	assertDocumentContains(t, "run-sprint дедлок", deadlock, []string{
		"**ни у одной** из них не выполнены зависимости `depends_on`",
		"**останови цикл**",
		"точка `дедлок зависимостей`",
	})

	blockedStop := documentLineContaining(t, skill, "Если хотя бы одна задача стала `blocked`")
	assertDocumentContains(t, "run-sprint остановка после blocked", blockedStop, []string{
		"**немедленно останови прогон спринта**",
		"чтобы не каскадировать сбой на зависимые задачи",
		"точка `остановка после blocked`",
	})

	assertDocumentContains(t, "run-sprint сохранение blocked", skill, []string{
		"Автоматический перевод задачи в `blocked` не вводится",
		"Меню показывается в трёх обязательных точках",
	})

	composition := extractDocumentSection(t, skill, "### 1. Состав и условная рекомендация", "### 2. Меню и текстовый дубль")
	assertDocumentContains(t, "run-sprint меню", composition, []string{
		"Набор вариантов единый и содержит не более четырёх пунктов",
	})
	assertDocumentOrder(t, "run-sprint меню из четырёх вариантов", composition, []string{
		"`Отправить разбор аналитику`",
		"`Запустить run-sprint/run-task`",
		"`Архивировать спринт`",
		"`Завершить`",
	})
}
