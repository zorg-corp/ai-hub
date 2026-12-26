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
		"Worker",
		"Synthesizer",
		"Progressive Disclosure",
		"Assume & Verify",
		"Сократический диалог",
		"Sequential Thinking",
		"Разделение формального отчёта и живого ответа",
	} {
		if !strings.Contains(content, practice) {
			t.Errorf("%s does not declare practice %q", path, practice)
		}
	}
	for _, detail := range []string{
		"номера строк",
		"пути к конкретным файлам",
		"имена Go-тестов",
	} {
		if !strings.Contains(content, detail) {
			t.Errorf("%s does not forbid implementation detail %q in the live answer", path, detail)
		}
	}
	for _, removed := range []string{
		"Смысловые ветки продолжения",
		"1. Суть и картина мира",
		"2. Пограничные случаи",
		"3. Решено по умолчанию",
		"4. Развилки",
	} {
		if strings.Contains(content, removed) {
			t.Errorf("%s still declares forbidden dialogue block %q", path, removed)
		}
	}
}

func TestAnalystDialogueStyleDeclaresSynthesizerRestrictions(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "rules", "dialogue-style.md")
	content := readDocFile(t, path)

	rhythm := extractDocumentSection(t, content, "## 2. Естественный ритм живого ответа", "## 3. Скрытие деталей реализации")
	for _, token := range []string{
		"Короткий первый абзац",
		"1–2 коротких предложения",
		"до 20 слов",
		"Запрет мета-фраз",
		"Моя рекомендация от первого лица",
		"Переходя к рискам",
		"Вот два варианта",
		"сразу переходи к мысли",
		"Разговорный русский",
		"делится по прозе",
		"широкий свип",
		"вердикт + хуки",
		"обычными глаголами и понятными словами",
	} {
		if !strings.Contains(rhythm, token) {
			t.Errorf("%s does not declare synthesizer rhythm restriction %q", path, token)
		}
	}

	forks := extractDocumentSection(t, content, "## 4. Сократический диалог: 1–2 развилки за раунд", "## 5. Слои мышления поверх нового паттерна")
	for _, token := range []string{
		"**Вариант** — что получаем и чем рискуем",
		"отдельным коротким буллетом",
		"сплошным абзацем со склеенными вариантами",
		"Избегай ложных дихотомий",
		"третий гибридный вариант",
		"(Recommended)",
		"не более 1–2",
	} {
		if !strings.Contains(forks, token) {
			t.Errorf("%s does not declare fork bullet layout %q", path, token)
		}
	}

	steelman := extractDocumentSection(t, content, "## 8. Steelmanning: сначала усиль аргумент, потом отвечай", "## 9. Contrastive Few-Shot: канцелярский отчёт и живой ответ")
	for _, token := range []string{
		"синхронно",
		"до того, как Synthesizer",
		"Не пиши промежуточные статус-отчёты о делегировании",
	} {
		if !strings.Contains(steelman, token) {
			t.Errorf("%s does not declare steelmanning rule %q", path, token)
		}
	}
}

func TestAnalystDialogueStyleIntroDescribesSynthesizerAndWorkerMarkers(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "rules", "dialogue-style.md")
	content := readDocFile(t, path)

	intro := extractDocumentSection(t, content, "# Стиль диалога аналитика", "## 1. Роли Worker и Synthesizer")
	for _, token := range []string{
		"стиль живого ответа Synthesizer",
		"контракт маркеров ответа Worker",
		"RESPONSE_BEGIN",
		"RESPONSE_END",
		"ANSWER_BEGIN",
		"ANSWER_END",
	} {
		if !strings.Contains(intro, token) {
			t.Errorf("%s intro does not describe %q", path, token)
		}
	}

	for _, removed := range []string{
		"Смысловые ветки продолжения",
		"1. Суть и картина мира",
		"2. Пограничные случаи",
		"3. Решено по умолчанию",
		"4. Развилки",
	} {
		if strings.Contains(content, removed) {
			t.Errorf("%s still declares forbidden dialogue block %q", path, removed)
		}
	}
}

func TestAnalystAgentIntegratesDialogueStyleRule(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "agents", "analyst.md")
	content := readDocFile(t, path)
	if !utf8.ValidString(content) {
		t.Fatalf("%s is not valid UTF-8", path)
	}
	if strings.Contains(content, "\r") {
		t.Errorf("%s must use LF line endings", path)
	}
	header, body := splitAnalystFrontmatter(t, path)
	const rulePath = "${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}/rules/dialogue-style.md"

	initSection := extractDocumentSection(t, body, "## Шаг 0: Инициализация контекста", "## Барьер записи (строго)")
	if !strings.Contains(initSection, rulePath) || !strings.Contains(initSection, "Прочитай") {
		t.Errorf("%s does not read %s during context initialization", path, rulePath)
	}

	if !strings.Contains(body, "3. **Сократический диалог.**") || !strings.Contains(body, "не более 1–2") {
		t.Errorf("%s does not replace batch questions with a 1-2 fork socratic dialogue rule", path)
	}

	workerSection := extractDocumentSection(t, body, "## Режим Worker: выжимка для главного контекста", "## Барьер записи (строго)")
	for _, token := range []string{
		"### Проверка встречных аргументов и разрешение противоречий",
		"(Recommended)",
		"1–2 развилки с последствиями",
		"RESPONSE_BEGIN",
		"RESPONSE_END",
		"ANSWER_BEGIN",
		"ANSWER_END",
	} {
		if !strings.Contains(workerSection, token) {
			t.Errorf("%s does not declare %q in the worker section", path, token)
		}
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

	assertAnalystSkillContains(t, "discuss", body, []string{
		"как Worker",
		"как Synthesizer",
		"сжатую фактологическую выжимку",
		"живой связный ответ",
	})

	prompt := extractDocumentSection(t, body, "## Шаг 2: Вызов субагента", "## Шаг 3: Интерактивные вопросы через AskUserQuestion")
	assertAnalystSkillContains(t, "discuss", prompt, []string{
		"сжатую фактологическую выжимку",
		"главный вывод",
		"2–3 риска",
		"принятые по умолчанию решения",
		"1–2 развилки с последствиями",
		"Финальный художественный текст не пиши",
		"живой ответ синтезирует главный контекст",
	})

	format := extractDocumentSection(t, body, "Формат ответа (обязательные маркеры в начале строк):", "Не пересказывай содержимое файлов целиком")
	assertAnalystSkillContains(t, "discuss", format, []string{
		"questions: <нумерованный список 1–2 развилок",
		"response_begin",
		"response_end",
		"сжатая фактологическая выжимка",
		"только режимы start и continue",
	})

	for _, removed := range []string{
		"1. Суть и картина мира",
		"2. Пограничные случаи",
		"3. Решено по умолчанию",
		"4. Развилки",
		"Смысловые ветки продолжения",
		"полный живой разбор из четырёх блоков",
		"не переформулируй",
		"запрещено переформулировать",
	} {
		if strings.Contains(body, removed) {
			t.Errorf("discuss still declares forbidden legacy contract %q", removed)
		}
	}

	for _, legacy := range []string{"3–5", "3-5", "сгруппирован"} {
		if strings.Contains(body, legacy) {
			t.Errorf("discuss still requires grouped 3-5 open_questions (%q)", legacy)
		}
	}
}

func TestAnalystConsultSkillBindsWorkerSynthesisAndFourItemMenu(t *testing.T) {
	t.Parallel()
	_, body := readAnalystSkill(t, "consult")

	assertAnalystSkillContains(t, "consult", body, []string{
		"Worker",
		"Synthesizer",
		"сжатую фактологическую выжимку",
		"живой разговорный ответ",
	})

	report := extractDocumentSection(t, body, "Формирование технического разбора и выжимки Worker:", "Формат ответа")
	assertAnalystSkillContains(t, "consult", report, []string{
		"полный технический разбор",
		"ссылками и номерами строк",
		"между маркерами ANSWER_BEGIN и ANSWER_END",
		"сжатую фактологическую выжимку",
		"главный вывод",
		"2–3 риска",
		"принятые по умолчанию решения",
		"1–2 развилки с последствиями",
		"четыре канцелярских заголовка",
		"номера строк и пути к файлам",
	})
	if strings.Contains(report, "Вывод —") {
		t.Errorf("consult still declares the legacy one-line conclusion format")
	}
	for _, removed := range []string{
		"1. Суть и картина мира",
		"2. Пограничные случаи",
		"3. Решено по умолчанию",
		"4. Развилки",
		"Смысловые ветки продолжения",
	} {
		if strings.Contains(report, removed) {
			t.Errorf("consult still declares forbidden legacy block %q", removed)
		}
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

func TestAnalystDialogueStyleDeclaresProgressiveCommitmentSteelmanningAndContrastiveExamples(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "rules", "dialogue-style.md")
	content := readDocFile(t, path)

	for _, token := range []string{
		"Progressive Commitment",
		"Фаза 1",
		"Фаза 2",
		"Фаза 3",
		"Steelmanning",
		"Contrastive Few-Shot",
		"Плохо -> Хорошо",
	} {
		if !strings.Contains(content, token) {
			t.Errorf("%s does not declare dialogue pattern %q", path, token)
		}
	}

	const marker = "## 9. Contrastive Few-Shot: канцелярский отчёт и живой ответ"
	index := strings.Index(content, marker)
	if index < 0 {
		t.Fatalf("%s is missing the contrastive examples section %q", path, marker)
	}
	examples := content[index:]

	if got := strings.Count(examples, "Плохо -> Хорошо"); got != 3 {
		t.Errorf("%s section 9 must contain exactly 3 contrastive examples, got %d", path, got)
	}
	for _, forbidden := range []string{
		"Смысловые ветки продолжения",
		"1. Суть и картина мира",
		"2. Пограничные случаи",
		"3. Решено по умолчанию",
		"4. Развилки",
		".go",
		"plugins/",
	} {
		if strings.Contains(examples, forbidden) {
			t.Errorf("%s contrastive examples contain forbidden detail %q", path, forbidden)
		}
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

func TestAnalystTargetContractFilesAreUTF8WithMarkersAndLineFeed(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	cases := []struct {
		path    string
		markers []string
	}{
		{
			path:    filepath.Join(root, "plugins", "analyst", "rules", "dialogue-style.md"),
			markers: []string{"RESPONSE_BEGIN", "RESPONSE_END", "ANSWER_BEGIN", "ANSWER_END"},
		},
		{
			path:    filepath.Join(root, "plugins", "analyst", "agents", "analyst.md"),
			markers: []string{"RESPONSE_BEGIN", "RESPONSE_END", "ANSWER_BEGIN", "ANSWER_END"},
		},
		{
			path:    filepath.Join(root, "plugins", "analyst", "skills", "discuss", "SKILL.md"),
			markers: []string{"RESPONSE_BEGIN", "RESPONSE_END"},
		},
		{
			path:    filepath.Join(root, "plugins", "analyst", "skills", "consult", "SKILL.md"),
			markers: []string{"ANSWER_BEGIN", "ANSWER_END"},
		},
	}
	for _, tc := range cases {
		content := readDocFile(t, tc.path)
		if !utf8.ValidString(content) {
			t.Errorf("%s is not valid UTF-8", tc.path)
		}
		if strings.Contains(content, "\r") {
			t.Errorf("%s must use LF line endings", tc.path)
		}
		for _, marker := range tc.markers {
			if !strings.Contains(content, marker) {
				t.Errorf("%s does not preserve marker %q", tc.path, marker)
			}
		}
	}
}
