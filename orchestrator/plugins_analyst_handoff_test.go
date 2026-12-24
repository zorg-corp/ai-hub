package orchestrator_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func loadAnalystTemplateMetadata(t *testing.T, name string) map[string]any {
	t.Helper()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "templates", name)
	header, body := splitAnalystFrontmatter(t, path)
	if strings.TrimSpace(body) == "" {
		t.Fatalf("%s has empty body", path)
	}
	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}
	return metadata
}

func assertAnalystTemplateStatuses(t *testing.T, name string, metadata map[string]any, want string) {
	t.Helper()
	raw, ok := metadata["status"]
	if !ok {
		t.Fatalf("%s does not declare status", name)
	}
	got := strings.Trim(fmt.Sprint(raw), "<>")
	if got != want {
		t.Errorf("%s status set = %q, want %q", name, got, want)
	}
}

func analystSkillSection(t *testing.T, name, body, start, end string) string {
	t.Helper()
	startIndex := strings.Index(body, start)
	if startIndex < 0 {
		t.Fatalf("%s skill does not declare section %q", name, start)
	}
	rest := body[startIndex+len(start):]
	endIndex := strings.Index(rest, end)
	if endIndex < 0 {
		t.Fatalf("%s skill section %q has no boundary %q", name, start, end)
	}
	return rest[:endIndex]
}

func assertAnalystSkillOrder(t *testing.T, name, body, before, after string) {
	t.Helper()
	beforeIndex := strings.Index(body, before)
	afterIndex := strings.Index(body, after)
	if beforeIndex < 0 || afterIndex < 0 {
		t.Fatalf("%s skill does not declare %q and %q", name, before, after)
	}
	if beforeIndex >= afterIndex {
		t.Errorf("%s skill declares %q after %q, want search before write", name, before, after)
	}
}

func TestAnalystHypothesisSkillNumbersAndScoresHypotheses(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "hypothesis")
	assertAnalystSkillOrchestrator(t, "hypothesis", metadata)
	assertAnalystSkillContains(t, "hypothesis", body, []string{
		"следующий свободный номер H-<NNNN>",
		"ведущими нулями минимум до 4 знаков",
		"номер не переиспользуй",
		"файлы не перезаписывай",
		"файл гипотезы в каталоге гипотез",
		"шаблону hypothesis.md",
		"начальный статус гипотезы",
		"impact × confidence × ease",
		"reach × impact × confidence",
		"/ effort",
		"ice_score",
		"rice_score",
		"числовые ice_score и rice_score",
	})

	template := loadAnalystTemplateMetadata(t, "hypothesis.md")
	for _, key := range []string{"id", "status", "ice_score", "rice_score", "target_sprint", "statement_ref"} {
		if _, ok := template[key]; !ok {
			t.Errorf("hypothesis.md does not declare %q", key)
		}
	}
	assertAnalystTemplateStatuses(t, "hypothesis.md", template, analystHypothesisStatuses)
}

func TestAnalystToTaskSkillDraftsAndEmitsCreateTaskCommand(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "to-task")
	assertAnalystSkillOrchestratorTools(t, "to-task", metadata, "Agent, AskUserQuestion, Read, Glob, Write, Edit, Skill")
	if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "mcp__") {
		t.Errorf("to-task declares direct MCP tools: %q", tools)
	}
	assertAnalystSkillContains(t, "to-task", body, []string{
		"каталоге черновиков по core-workflow:workspace-paths",
		"шаблону draft.md",
		"status handed_off",
		"target_sprint — целевой спринт",
		"statement_ref пуст",
		"status гипотезы в in_sprint",
		"Не создавай файл постановки",
		"файлы задач не пиши",
		"--no-create-task",
		"askuserquestion",
		"инструмент `Skill`",
		"fallback",
		"резолв",
		"автоинкремент",
		"summary.md",
		"главном контексте",
		"повторным запуском",
		"/core-workflow:create-task --sprint=<sprint-id> @<путь черновика>",
		"statement_ref заполняется повторным запуском",
	})
	for _, forbidden := range []string{"create-task не вызывай", "не запускай `create-task` сам"} {
		if strings.Contains(strings.ToLower(body), strings.ToLower(forbidden)) {
			t.Errorf("to-task skill still forbids calling create-task (%q), but the handoff must autostart it", forbidden)
		}
	}

	template := loadAnalystTemplateMetadata(t, "draft.md")
	for _, key := range []string{"status", "target_sprint", "statement_ref"} {
		if _, ok := template[key]; !ok {
			t.Errorf("draft.md does not declare %q", key)
		}
	}
	assertAnalystTemplateStatuses(t, "draft.md", template, analystSessionStatuses)
}

func TestAnalystArchiveSkillTransfersArtifactsOutOfAnalysis(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "archive")
	assertAnalystSkillOrchestratorTools(t, "archive", metadata, "Agent, Bash, Read, Glob, Edit")
	assertAnalystSkillContains(t, "archive", body, []string{
		"автономный архив аналитики по справочнику `core-workflow:workspace-paths`",
		"сессия и черновик — после сводки",
		"гипотеза — после отклонения",
		"Артефакт с непустым target_sprint пропускай",
		"с сохранением его имени и относительного расположения",
		"замени только status на archived",
		"смену статуса `summary.md` на `archived`",
		"выполняет главный контекст",
		"валидированному пути существующей сессии",
	})

	lower := strings.ToLower(body)
	sourceRemoved := false
	for _, token := range []string{"удали исходн", "перемести исходн", "удалить исходн", "перенести исходн"} {
		if strings.Contains(lower, token) {
			sourceRemoved = true
			break
		}
	}
	if !sourceRemoved {
		t.Errorf("archive skill copies artifacts instead of transferring them: no step removes the source from .ai-workspace/analysis/")
	}
	for _, token := range []string{
		"источник остаётся на месте",
		"нет инструментов удаления или перемещения",
	} {
		if strings.Contains(lower, token) {
			t.Errorf("archive skill keeps the source artifact in analysis (%q), so the archive is a duplicate, not a transfer", token)
		}
	}
}

func TestAnalystMemorySyncSkillSearchesBeforeWriting(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "memory-sync")
	assertAnalystSkillOrchestrator(t, "memory-sync", metadata)
	assertAnalystSkillContains(t, "memory-sync", body, []string{
		"search_nodes",
		"open_nodes",
		"create_entities",
		"add_observations",
		"create_relations",
		"1–3 атомарных",
		"относительную ссылку на источник",
		"Запрещено копировать в граф полный текст ADR",
	})
	assertAnalystSkillOrder(t, "memory-sync", body, "search_nodes", "create_entities")
	assertAnalystSkillOrder(t, "memory-sync", body, "open_nodes", "add_observations")

	targeted := analystSkillSection(t, "memory-sync", body, "Режим targeted:", "Режим full:")
	if strings.Count(strings.ToLower(targeted), "read_graph") != 1 {
		t.Errorf("memory-sync targeted mode must only forbid read_graph, got %q", targeted)
	}
	if !strings.Contains(targeted, "Не вызывай read_graph") {
		t.Errorf("memory-sync targeted mode does not forbid read_graph: %q", targeted)
	}
	full := analystSkillSection(t, "memory-sync", body, "Режим full:", "Режим без MCP:")
	if !strings.Contains(full, "Допустимо один раз вызвать read_graph") {
		t.Errorf("memory-sync full mode does not allow a single read_graph: %q", full)
	}
}

func TestAnalystMemorySyncWithoutMCPReportsInsteadOfWriting(t *testing.T) {
	t.Parallel()
	metadata, body := readAnalystSkill(t, "memory-sync")
	if tools := fmt.Sprint(metadata["allowed-tools"]); strings.Contains(tools, "mcp__") {
		t.Errorf("memory-sync declares direct MCP tools: %q", tools)
	}
	assertAnalystSkillContains(t, "memory-sync", body, []string{
		"Не вызывай ни один MCP-инструмент",
		"не создавай, не изменяй и не удаляй файл графа знаний",
		"подключить плагин memory",
		"MEMORY_FILE_PATH",
		"markdown-предложение изменений",
		"не считай отсутствие MCP ошибкой",
		"Graceful degradation",
	})
}
