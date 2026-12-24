package orchestrator_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const relativeLinksRuleMarker = "**Относительные ссылки:**"

var relativeLinksStandardsFiles = []string{
	filepath.Join("shared-rules", "agent-standards.md"),
	filepath.Join("plugins", "analyst", "rules", "shared-standards.md"),
	filepath.Join("plugins", "core-workflow", "rules", "shared-standards.md"),
	filepath.Join("plugins", "frontend-ts", "rules", "shared-standards.md"),
	filepath.Join("plugins", "go-stack", "rules", "shared-standards.md"),
	filepath.Join("plugins", "ml-engineering", "rules", "shared-standards.md"),
	filepath.Join("plugins", "symfony-ddd", "rules", "shared-standards.md"),
	filepath.Join("plugins", "time-tracking", "rules", "shared-standards.md"),
}

var relativeLinksDocumentFiles = append(append([]string{}, relativeLinksStandardsFiles...),
	"AGENTS.md",
	filepath.Join("project-skeleton", "AGENTS.md"),
)

func relativeLinksRuleLine(document string) (string, bool) {
	for _, line := range strings.Split(document, "\n") {
		if strings.Contains(line, relativeLinksRuleMarker) {
			return line, true
		}
	}
	return "", false
}

func TestSharedStandardsRelativeLinksBlockIsByteIdentical(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	referenceContent, err := os.ReadFile(filepath.Join(root, relativeLinksStandardsFiles[0]))
	if err != nil {
		t.Fatalf("read %s: %v", relativeLinksStandardsFiles[0], err)
	}
	referenceBlock, ok := relativeLinksRuleLine(string(referenceContent))
	if !ok {
		t.Fatalf("%s does not contain the relative links rule block", relativeLinksStandardsFiles[0])
	}
	referenceDigest := sha256.Sum256(referenceContent)
	referenceHex := hex.EncodeToString(referenceDigest[:])

	for _, rel := range relativeLinksStandardsFiles[1:] {
		content, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		block, ok := relativeLinksRuleLine(string(content))
		if !ok {
			t.Errorf("%s does not contain the relative links rule block", rel)
			continue
		}
		if block != referenceBlock {
			t.Errorf("%s relative links block differs from %s:\n got: %s\nwant: %s", rel, relativeLinksStandardsFiles[0], block, referenceBlock)
		}
		digest := sha256.Sum256(content)
		if digestHex := hex.EncodeToString(digest[:]); digestHex != referenceHex {
			t.Errorf("%s content sha256 %s differs from %s sha256 %s", rel, digestHex, relativeLinksStandardsFiles[0], referenceHex)
		}
	}
}

func TestSharedStandardsRelativeLinksBlockCoversArtifactsAndSummaryPath(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	required := []string{
		"задачах, отчётах, вердиктах, заметках, ADR, ответах агентов и наблюдениях Memory",
		"от корня проекта (`cwd`)",
		"без ведущего слэша и без URL-схем",
		"`git worktree`",
		"`.ai-workspace/**`",
		"`WORKSPACE_ROOT`",
		"`AI_WORKSPACE_ROOT`",
		"техническом маркере `SUMMARY_PATH`",
		"не является читаемой ссылкой",
		"не переносится в задачи, отчёты и документы",
	}
	for _, rel := range relativeLinksStandardsFiles {
		block, ok := relativeLinksRuleLine(readDocFile(t, filepath.Join(root, rel)))
		if !ok {
			t.Errorf("%s does not contain the relative links rule block", rel)
			continue
		}
		for _, token := range required {
			if !strings.Contains(block, token) {
				t.Errorf("%s rule block does not declare %q", rel, token)
			}
		}
	}
}

func TestRootAndSkeletonAgentsDeclareRelativeLinksInvariant(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	cases := []struct {
		name    string
		path    string
		section string
	}{
		{name: "root", path: filepath.Join(root, "AGENTS.md"), section: "## Главные архитектурные правила"},
		{name: "project-skeleton", path: filepath.Join(root, "project-skeleton", "AGENTS.md"), section: "## Базовые инварианты проекта"},
	}
	required := []string{
		"Ссылки на файлы и директории в задачах, отчётах, вердиктах, заметках, ADR, ответах агентов и наблюдениях Memory",
		"от корня проекта (`cwd`)",
		"`.ai-workspace/**`",
		"`WORKSPACE_ROOT`",
		"техническом маркере `SUMMARY_PATH`",
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			document := readDocFile(t, tc.path)
			sectionIndex := strings.Index(document, tc.section)
			if sectionIndex < 0 {
				t.Fatalf("%s is missing section %q", tc.path, tc.section)
			}
			ruleLine, ok := relativeLinksRuleLine(document)
			if !ok {
				t.Fatalf("%s does not declare the relative links invariant", tc.path)
			}
			if ruleIndex := strings.Index(document, relativeLinksRuleMarker); ruleIndex < sectionIndex {
				t.Errorf("%s declares the relative links invariant outside %q", tc.path, tc.section)
			}
			for _, token := range required {
				if !strings.Contains(ruleLine, token) {
					t.Errorf("%s invariant does not declare %q", tc.path, token)
				}
			}
		})
	}
}

var absoluteFilesystemPathPattern = regexp.MustCompile(`(^|[^A-Za-z0-9_.-])/(home|Users|tmp|var|opt|mnt|root|etc|usr)/`)

func TestRelativeLinksChangesAvoidAbsolutePaths(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	for _, rel := range relativeLinksDocumentFiles {
		document := readDocFile(t, filepath.Join(root, rel))
		if strings.Contains(document, "file://") {
			t.Errorf("%s contains an absolute file URL", rel)
		}
		for number, line := range strings.Split(document, "\n") {
			if absoluteFilesystemPathPattern.MatchString(line) {
				t.Errorf("%s line %d contains an absolute path: %s", rel, number+1, strings.TrimSpace(line))
			}
		}
		for _, match := range markdownLinkPattern.FindAllStringSubmatch(document, -1) {
			target := match[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			if strings.HasPrefix(target, "/") {
				t.Errorf("%s contains an absolute link target %q", rel, match[1])
			}
		}
		if !strings.Contains(document, "`SUMMARY_PATH`") {
			t.Errorf("%s does not mention the SUMMARY_PATH marker", rel)
		}
	}
}
