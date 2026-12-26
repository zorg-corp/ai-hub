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

func assertDocumentContains(t *testing.T, label string, document string, tokens []string) {
	t.Helper()
	for _, token := range tokens {
		if !strings.Contains(document, token) {
			t.Errorf("%s does not declare %q", label, token)
		}
	}
}

func assertDocumentOrder(t *testing.T, label string, document string, tokens []string) {
	t.Helper()
	previous := -1
	for _, token := range tokens {
		index := strings.Index(document, token)
		if index < 0 {
			t.Errorf("%s does not contain %q", label, token)
			continue
		}
		if index <= previous {
			t.Errorf("%s places %q before the previous token", label, token)
		}
		previous = index
	}
}

func assertDocumentAbsent(t *testing.T, label string, document string, tokens []string) {
	t.Helper()
	for _, token := range tokens {
		if strings.Contains(document, token) {
			t.Errorf("%s still declares forbidden %q", label, token)
		}
	}
}
