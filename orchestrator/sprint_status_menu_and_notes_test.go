package orchestrator_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func coreWorkflowSkillPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "skills", name, "SKILL.md")
}

func menuCompositionRows(t *testing.T, skill string) []string {
	t.Helper()
	section := extractDocumentSection(t, skill, "### 1. Состав и условная рекомендация", "### 2. Меню и текстовый дубль")
	var rows []string
	for _, line := range strings.Split(section, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		if strings.HasPrefix(line, "| :---") || strings.Contains(line, "Условие показа") {
			continue
		}
		rows = append(rows, line)
	}
	return rows
}

func TestSprintStatusSkillDeclaresReadOnlyMenuMatchingRunSprint(t *testing.T) {
	t.Parallel()
	path := coreWorkflowSkillPath(t, "sprint-status")
	header, body := splitAnalystFrontmatter(t, path)

	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Read, Glob, AskUserQuestion, Skill" {
		t.Errorf("%s allowed-tools = %q, want %q", path, got, "Read, Glob, AskUserQuestion, Skill")
	}
	description := fmt.Sprint(metadata["description"])
	for _, token := range []string{"read-only по задачам и отчётам", "notes.md", "analyst:consult"} {
		if !strings.Contains(description, token) {
			t.Errorf("%s description does not declare %q: %s", path, token, description)
		}
	}

	statusRows := menuCompositionRows(t, body)
	runSprintRows := menuCompositionRows(t, readRunSprintSkill(t))
	if !reflect.DeepEqual(statusRows, runSprintRows) {
		t.Errorf("sprint-status menu composition diverges from run-sprint:\n got: %v\nwant: %v", statusRows, runSprintRows)
	}
	if len(statusRows) != 4 {
		t.Errorf("sprint-status menu composition has %d condition rows, want 4", len(statusRows))
	}
	for _, label := range []string{
		"`Отправить разбор аналитику`",
		"`Запустить run-sprint/run-task`",
		"`Архивировать спринт`",
		"`Завершить`",
	} {
		if !strings.Contains(body, label) {
			t.Errorf("sprint-status does not declare canonical menu label %q", label)
		}
	}

	recommendation := extractDocumentSection(t, body, "Пометка `(Recommended)`", "### 2. Меню и текстовый дубль")
	previous := -1
	for _, token := range []string{
		"`Отправить разбор аналитику (Recommended)`",
		"`Архивировать спринт (Recommended)`",
		"`Запустить run-sprint/run-task (Recommended)`",
	} {
		index := strings.Index(recommendation, token)
		if index < 0 {
			t.Errorf("sprint-status recommendation does not declare %q", token)
			continue
		}
		if index <= previous {
			t.Errorf("sprint-status recommendation places %q before the previous token", token)
		}
		previous = index
	}
	if strings.Contains(body, "`Завершить (Recommended)`") {
		t.Error("sprint-status marks the unconditional option as (Recommended)")
	}

	for _, token := range []string{
		"Порядок «сводка → меню» обязателен",
		"Набор вариантов единый с `core-workflow:run-sprint`",
		"`--no-menu`",
		"меню выводится только текстом",
		"повторно выведи меню через `AskUserQuestion`",
		"при открытых `NOTE-XX`",
	} {
		if !strings.Contains(body, token) {
			t.Errorf("sprint-status does not declare %q", token)
		}
	}
}

func TestRunTaskEscalationPassesNoMenuWithoutStatusChanges(t *testing.T) {
	t.Parallel()
	path := coreWorkflowSkillPath(t, "run-task")
	_, body := splitAnalystFrontmatter(t, path)
	section := extractDocumentSection(t, body, "## Эскалация к аналитику", "## Шаг 1:")

	for _, token := range []string{
		"`--no-menu --task <путь к файлу задачи>`",
		"`--no-menu` обязателен при любой эскалации",
		"/analyst:consult --no-menu --task <путь к файлу задачи> --report <путь к отчёту или вердикту>",
		"не меняй `status` задачи, счётчик `attempt` и `active_agent`",
	} {
		if !strings.Contains(section, token) {
			t.Errorf("run-task escalation does not declare %q", token)
		}
	}

	for _, line := range strings.Split(section, "\n") {
		if strings.Contains(line, "/analyst:consult") && !strings.Contains(line, "--no-menu") {
			t.Errorf("run-task consult invocation misses --no-menu: %s", strings.TrimSpace(line))
		}
	}
}

func TestWorkspacePathsListsConsultAsSessionPointerWriter(t *testing.T) {
	t.Parallel()
	path := coreWorkflowSkillPath(t, "workspace-paths")
	body := readDocFile(t, path)

	line := documentLineContaining(t, body, "**Кто обновляет:**")
	var writers []string
	for _, match := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(line, -1) {
		writers = append(writers, match[1])
	}
	want := []string{"analyst", "discuss", "finish", "resume", "impact-analysis", "consult", "to-task", "status"}
	if !reflect.DeepEqual(writers, want) {
		t.Errorf("workspace-paths session pointer writers = %v, want %v", writers, want)
	}

	for _, token := range []string{
		"`active | summarized | handed_off | archived`",
		"`draft | validating | accepted | rejected | in_sprint | archived`",
		"`pending` -> `in_progress` -> `review` -> `done` (или `blocked`)",
		"`success` — этап выполнен",
		"`changes_requested` — требуется доработка",
		"`open` — замечание актуально",
		"`resolved` — замечание закрыто",
		"`PASS` (соответствует `success`) | `FAIL`",
		"`APPROVED` (соответствует `success`) | `CHANGES_REQUESTED`",
	} {
		if !strings.Contains(body, token) {
			t.Errorf("workspace-paths no longer declares status contract %q", token)
		}
	}

	allowedRoots := map[string]bool{
		"...": true, "tasks": true, "reports": true, "plan": true, "analysis": true,
		"memory": true, "archive": true, ".locks": true, "time-tracking": true, "events.jsonl": true,
	}
	pathRoots := regexp.MustCompile(`\.ai-workspace/([A-Za-z0-9._-]+)`).FindAllStringSubmatch(body, -1)
	for _, match := range pathRoots {
		if !allowedRoots[match[1]] {
			t.Errorf("workspace-paths declares a new workspace path root %q", match[0])
		}
	}
}
