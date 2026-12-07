// Package skill ships the agent instructions next to the CLI.
package skill

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed SKILL.md
var markdown string

// Markdown returns the skill file.
func Markdown() string { return markdown }

// Install writes the skill where the common agent tools look for one and
// returns the paths written. Existing files are replaced.
func Install() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dirs := []string{
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, ".claude", "skills"),
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(cfg, "opencode", "skills"))
	}

	var written []string
	for _, dir := range dirs {
		path := filepath.Join(dir, "keymgr", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return written, err
		}
		if err := os.WriteFile(path, []byte(markdown), 0o644); err != nil {
			return written, fmt.Errorf("write %s: %w", path, err)
		}
		written = append(written, path)
	}
	return written, nil
}
