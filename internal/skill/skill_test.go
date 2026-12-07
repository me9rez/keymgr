package skill

import (
	"os"
	"path/filepath"
	"testing"
)

// The skill in the repo (for agents working on keymgr) must match the one
// the CLI installs.
func TestRepoSkillMatchesEmbedded(t *testing.T) {
	path := filepath.Join("..", "..", ".agents", "skills", "keymgr", "SKILL.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != Markdown() {
		t.Fatalf("%s differs from internal/skill/SKILL.md; copy one over the other", path)
	}
}
