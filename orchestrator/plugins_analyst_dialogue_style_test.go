package orchestrator_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

func TestAnalystDialogueStyleRuleFileIsUTF8WithFivePractices(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "rules", "dialogue-style.md")
	content := readDocFile(t, path)

	if !utf8.ValidString(content) {
		t.Fatalf("%s is not valid UTF-8", path)
	}
	if strings.Contains(content, "\r") {
		t.Errorf("%s must use LF line endings", path)
	}
	if !strings.Contains(content, "(Recommended)") {
		t.Errorf("%s does not mark the recommended option with (Recommended)", path)
	}
	for _, practice := range []string{
		"Progressive Disclosure",
		"Assume & Verify",
		"Сократический диалог",
		"Разделение формального отчёта и живого ответа",
		"Смысловые ветки продолжения",
	} {
		if !strings.Contains(content, practice) {
			t.Errorf("%s does not declare practice %q", path, practice)
		}
	}
}

func TestAnalystAgentIntegratesDialogueStyleRule(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "agents", "analyst.md")
	header, body := splitAnalystFrontmatter(t, path)
	const rulePath = "${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}/rules/dialogue-style.md"

	initSection := extractDocumentSection(t, body, "## Шаг 0: Инициализация контекста", "## Барьер записи (строго)")
	if !strings.Contains(initSection, rulePath) || !strings.Contains(initSection, "Прочитай") {
		t.Errorf("%s does not read %s during context initialization", path, rulePath)
	}

	if !strings.Contains(body, "3. **Сократический диалог.**") || !strings.Contains(body, "не более 1–2") {
		t.Errorf("%s does not replace batch questions with a 1-2 fork socratic dialogue rule", path)
	}
	if !strings.Contains(body, rulePath) {
		t.Errorf("%s dialogue rule does not reference %s", path, rulePath)
	}
	if strings.Contains(body, "Вопросы пачками") {
		t.Errorf("%s still contains the batch questions rule", path)
	}

	readOnlySection := extractDocumentSection(t, body, "## Инструменты", "## Экономия контекста")
	for _, token := range []string{"Read-only DB MCP", "только `SELECT`"} {
		if !strings.Contains(readOnlySection, token) {
			t.Errorf("%s does not preserve read-only tool rules (%q)", path, token)
		}
	}

	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}
	disallowed := fmt.Sprint(metadata["disallowedTools"])
	for _, tool := range []string{"Bash", "Agent"} {
		if !strings.Contains(disallowed, tool) {
			t.Errorf("%s does not keep %q in disallowedTools", path, tool)
		}
	}
	rawTools, ok := metadata["tools"].([]any)
	if !ok {
		t.Fatalf("%s declares tools that are not a list: %v", path, metadata["tools"])
	}
	for _, tool := range rawTools {
		if value := fmt.Sprint(tool); value == "Bash" || value == "Agent" {
			t.Errorf("%s allows forbidden tool %q", path, value)
		}
	}
}

func TestAnalystSessionNotesTemplateDeclaresDefaultAssumptions(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "templates", "session-notes.md")
	content := readDocFile(t, path)

	const assumptions = "## Принятые допущения по умолчанию"
	theses := strings.Index(content, "## Тезисы и развилки")
	assumptionsIndex := strings.Index(content, assumptions)
	conclusions := strings.Index(content, "## Промежуточные выводы")
	if theses < 0 || assumptionsIndex < 0 || conclusions < 0 {
		t.Fatalf("%s is missing the topics, assumptions or conclusions section", path)
	}
	if !(theses < assumptionsIndex && assumptionsIndex < conclusions) {
		t.Errorf("%s must place %q between the topics and conclusions sections", path, assumptions)
	}

	header, _ := splitAnalystFrontmatter(t, path)
	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}
	expected := map[string]string{
		"status":         analystSessionStatuses,
		"target_sprint":  "<sprint-id | пусто>",
		"statement_ref":  "<путь к исходной постановке | пусто>",
		"open_questions": "<вопрос>",
	}
	for field, want := range expected {
		value, ok := metadata[field]
		if !ok {
			t.Errorf("%s front matter is missing %q", path, field)
			continue
		}
		if field == "status" {
			value = strings.Trim(fmt.Sprint(value), "<>")
		}
		if field == "open_questions" {
			questions, ok := value.([]any)
			if !ok || len(questions) != 1 {
				t.Errorf("%s open_questions must stay a single placeholder, got %v", path, value)
				continue
			}
			value = questions[0]
		}
		if got := fmt.Sprint(value); got != want {
			t.Errorf("%s front matter %q changed: got %q, want %q", path, field, got, want)
		}
	}
}

func TestAnalystDiscussSkillBindsLiveResponseContract(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "discuss")
	prompt := extractDocumentSection(t, body, "## Шаг 2: Вызов субагента", "## Шаг 3: Интерактивные вопросы через AskUserQuestion")
	assertAnalystSkillContains(t, "discuss", prompt, []string{
		"суть и картина мира простыми словами",
		"2–3 ключевых и пограничных случая",
		"что проверено и принято по умолчанию",
		"1–2 ключевые развилки с вариантами, последствиями каждого варианта и пометкой (recommended)",
	})

	format := extractDocumentSection(t, body, "Формат ответа (обязательные маркеры в начале строк):", "Не пересказывай содержимое файлов целиком")
	assertAnalystSkillContains(t, "discuss", format, []string{
		"questions: <нумерованный список 1–2 развилок",
		"response_begin",
		"response_end",
		"полный живой разбор из четырёх блоков",
		"только режимы start и continue",
	})

	for _, legacy := range []string{"3–5", "3-5", "сгруппирован"} {
		if strings.Contains(body, legacy) {
			t.Errorf("discuss still requires grouped 3-5 open_questions (%q)", legacy)
		}
	}
}

func TestAnalystConsultSkillBindsFourPartAnswerAndFourItemMenu(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "consult")
	report := extractDocumentSection(t, body, "Формирование краткого отчёта:", "Формат ответа")
	assertAnalystSkillContains(t, "consult", report, []string{
		"четырьмя обязательными блоками внутри answer_begin и answer_end",
		"в чём суть проблемы или вопроса",
		"почему так происходит и какие есть пограничные случаи",
		"варианты решения и компромиссы",
		"рекомендуемый следующий шаг",
	})
	if strings.Contains(report, "Вывод —") {
		t.Errorf("consult still declares the legacy one-line conclusion format")
	}

	menu := extractDocumentSection(t, body, "## Шаг 5: Меню следующего шага", "## Graceful degradation")
	assertAnalystSkillContains(t, "consult", menu, []string{
		"меню из четырёх вариантов",
		"`Запустить create-task с этими результатами`",
		"`Показать полный разбор из notes.md`",
		"`Обсудить детальнее в живом диалоге (/analyst:discuss)`",
		"`Завершить без постановки`",
		"`/analyst:discuss --session=<идентификатор>`",
		"готовую копируемую команду",
		"`Skill` для `analyst:discuss` не вызывай",
	})

	recommended := documentLineContaining(t, menu, "`Запустить create-task с этими результатами`")
	for _, token := range []string{"(Recommended)", "только при непустом `ACTION`", "без `ACTION` вариант показывается без пометки"} {
		if !strings.Contains(recommended, token) {
			t.Errorf("consult menu recommendation line does not declare %q: %s", token, strings.TrimSpace(recommended))
		}
	}

	if strings.Contains(menu, "меню из трёх вариантов") || strings.Contains(body, "меню из трёх вариантов") {
		t.Errorf("consult still describes the legacy three-item menu")
	}
}

func TestAnalystAdjacentSkillsKeepSingleForkDialogueLimit(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"resume", "finish", "impact-analysis", "to-task", "handoff"} {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, body := readAnalystSkill(t, name)
			assertAnalystSkillContains(t, name, body, []string{
				"1–2 развилк",
				"(Recommended)",
				"служебные и навигационные вопросы",
				"2–4 конкретных варианта",
			})
			for _, legacy := range []string{"1–4", "1-4", "сгруппирован"} {
				if strings.Contains(body, legacy) {
					t.Errorf("%s still requires grouped 1-4 questions (%q)", name, legacy)
				}
			}
		})
	}
}
