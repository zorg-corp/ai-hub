package orchestrator_test

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalystRepositoryHasNoLegacyVersionPins(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	const legacyVersion = "1.8.2"
	self := filepath.Join(moduleRoot(t), "plugins_analyst_version_pins_test.go")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".ai-workspace", "node_modules":
				return fs.SkipDir
			}
			return nil
		}
		if path == self {
			return nil
		}
		switch filepath.Ext(entry.Name()) {
		case ".go", ".json", ".md", ".sh", ".yaml", ".yml":
		default:
			return nil
		}
		if strings.Contains(readDocFile(t, path), legacyVersion) {
			t.Errorf("%s still contains legacy analyst version pin %q", path, legacyVersion)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repository: %v", err)
	}
}
