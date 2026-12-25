package orchestrator_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestAnalystConsultSkillBindsRelativeLinksAnswerMarkersAndMenuScope(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "consult")

	report := extractDocumentSection(t, body, "Формирование технического разбора и выжимки Worker:", "Формат ответа")
	assertAnalystSkillContains(t, "consult", report, []string{
		"от корня проекта без ведущего слэша и без URL-схем",
		"WORKSPACE_ROOT",
		"полный разбор остаётся только в notes.md",
	})
	if strings.Contains(report, "1–3 предложениях") {
		t.Errorf("consult short report still declares legacy summary format")
	}

	markers := extractDocumentSection(t, body, "Формат ответа (обязательные маркеры в начале строк):", "ACTION непустой")
	assertAnalystSkillContains(t, "consult", markers, []string{
		"ANSWER_BEGIN",
		"ANSWER_END",
		"между этими строками сжатая выжимка Worker",
	})

	output := extractDocumentSection(t, body, "## Шаг 4: Синтез живого ответа", "## Шаг 5:")
	assertAnalystSkillContains(t, "consult", output, []string{
		"между `ANSWER_BEGIN` и `ANSWER_END`",
		"синтезируй из неё короткий живой разговорный ответ",
		"без канцелярита",
		"1–2 критичных развилок",
		"номера строк и пути к конкретным файлам",
	})

	menu := extractDocumentSection(t, body, "## Шаг 5: Меню следующего шага", "## Graceful degradation")
	assertAnalystSkillContains(t, "consult", menu, []string{
		"Меню показывай только при прямом интерактивном вызове",
		"вызове через `Skill`",
		"в фоновом или headless-режиме не вызывай `AskUserQuestion` и `Skill`",
		"Продублируй вопрос и все четыре варианта обычным текстом",
	})
}

func TestAnalystConsultSkillSuppressesMenuAndRestrictsSkillTool(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "consult")

	if !strings.Contains(fmt.Sprint(metadata["argument-hint"]), "--no-menu") {
		t.Errorf("consult argument-hint does not declare --no-menu: %v", metadata["argument-hint"])
	}

	invocationPattern := regexp.MustCompile(`Skill\(skill="([^"]+)"\)`)
	matches := invocationPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		t.Fatal("consult does not declare a Skill invocation")
	}
	for _, match := range matches {
		if match[1] != "core-workflow:create-task" {
			t.Errorf("consult invokes Skill for forbidden skill %q", match[1])
		}
	}

	assertAnalystSkillContains(t, "consult", body, []string{
		"`Skill` разрешён исключительно для `core-workflow:create-task`",
		"`Skill` разрешён только для этого скилла",
		"подавляет меню следующего шага",
		"Флаг `--no-menu` подавляет это меню полностью",
	})

	escalation := extractDocumentSection(t, body, "## Шаг 5: Меню следующего шага", "## Graceful degradation")
	assertAnalystSkillContains(t, "consult", escalation, []string{
		"напечатай копируемую fallback-команду",
		"/core-workflow:create-task --no-menu <краткое действие> @<путь к notes.md>",
		"Повторный вызов `Skill` в этом цикле не выполняется",
		"меню без слота эскалации",
	})
}

func TestAnalystConsultSkillFrontmatterStaysReadOnlyAndPathFree(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "consult")

	wantTools := "Agent, AskUserQuestion, Read, Glob, Skill"
	if got := fmt.Sprint(metadata["allowed-tools"]); got != wantTools {
		t.Errorf("consult allowed-tools = %q, want %q", got, wantTools)
	}
	tools := fmt.Sprint(metadata["allowed-tools"])
	for _, forbidden := range []string{"Write", "Edit", "Bash", "mcp__"} {
		if strings.Contains(tools, forbidden) {
			t.Errorf("consult allowed-tools %q declares forbidden tool %q", tools, forbidden)
		}
	}
	if _, ok := metadata["disable-model-invocation"]; ok {
		t.Error("consult must stay model-invocable")
	}

	if strings.Contains(body, "file://") {
		t.Error("consult contains an absolute file URL")
	}
	for number, line := range strings.Split(body, "\n") {
		if absoluteFilesystemPathPattern.MatchString(line) {
			t.Errorf("consult line %d contains an absolute path: %s", number+1, strings.TrimSpace(line))
		}
	}

	allowedArtifacts := map[string]bool{
		"shared-standards.md": true,
		"dialogue-style.md":   true,
		"session-notes.md":    true,
		"prompt.md":           true,
		"notes.md":            true,
		"summary.md":          true,
		"impact.md":           true,
	}
	artifactPattern := regexp.MustCompile(`\b[a-z0-9-]+\.md\b`)
	for _, artifact := range artifactPattern.FindAllString(body, -1) {
		if !allowedArtifacts[artifact] {
			t.Errorf("consult introduces new artifact file %q", artifact)
		}
	}

	assertAnalystSkillContains(t, "consult", body, []string{
		"Не создавай и не изменяй файлы",
		"Новых путей, файлов и статусов не вводится",
		"все пути, идентификаторы и порядок резолва берутся из `core-workflow:workspace-paths`",
	})
}
