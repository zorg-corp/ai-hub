package orchestrator_test

import (
	"strings"
	"testing"
)

func analystConsultStep5(t *testing.T) string {
	t.Helper()
	_, body := readAnalystSkill(t, "consult")
	return extractDocumentSection(t, body, "## Шаг 5: Меню следующего шага", "## Graceful degradation")
}

func TestAnalystConsultSkillFallbackRemenuShowsShortSetWithoutEscalation(t *testing.T) {
	t.Parallel()
	step5 := analystConsultStep5(t)
	fallback := documentLineContaining(t, step5, "При ошибке `Skill`")

	for _, token := range []string{
		"напечатай копируемую fallback-команду",
		"сокращённый набор из трёх вариантов без слота эскалации",
		"показать полный разбор из `notes.md`",
		"обсудить детальнее в живом диалоге",
		"завершить без постановки",
		"Повторный вызов `Skill` в этом цикле не выполняется",
	} {
		if !strings.Contains(fallback, token) {
			t.Errorf("consult fallback re-menu does not declare %q: %s", token, strings.TrimSpace(fallback))
		}
	}

	if strings.Contains(fallback, "полное меню из четырёх вариантов") {
		t.Errorf("consult fallback re-menu must not show the full four-item menu: %s", strings.TrimSpace(fallback))
	}
}

func TestAnalystConsultSkillFullRemenuRequiresEscalationSlot(t *testing.T) {
	t.Parallel()
	step5 := analystConsultStep5(t)

	items := []struct {
		number string
		marker string
	}{
		{"5", "Для варианта 2"},
		{"6", "Для варианта 3"},
	}
	for _, item := range items {
		line := documentLineContaining(t, step5, item.marker)
		if !strings.HasPrefix(strings.TrimSpace(line), item.number+". ") {
			t.Errorf("consult Step 5 item %s is not the expected line: %s", item.number, strings.TrimSpace(line))
		}
		for _, token := range []string{
			"полное меню из четырёх вариантов (пункт 2)",
			"если слот эскалации не был отключён ранее в этом же ходе",
			"сокращённый набор из трёх вариантов без слота эскалации",
		} {
			if !strings.Contains(line, token) {
				t.Errorf("consult Step 5 item %s does not declare %q: %s", item.number, token, strings.TrimSpace(line))
			}
		}
	}
}
