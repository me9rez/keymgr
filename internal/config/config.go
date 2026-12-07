// Package config locates the files keymgr keeps for the current user.
package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// Paths are the files the app and the CLI share.
type Paths struct {
	// Dir holds the vault and the runtime broker file.
	Dir string
	// Vault is the encrypted vault file.
	Vault string
	// Broker exists only while the app is unlocked and CLI access is on.
	Broker string
}

// Resolve returns the paths for this user. KEYMGR_HOME overrides the
// platform's config directory, which tests and portable installs use.
func Resolve() (Paths, error) {
	dir := os.Getenv("KEYMGR_HOME")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return Paths{}, fmt.Errorf("find the config directory: %w", err)
		}
		dir = filepath.Join(base, "keymgr")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Paths{}, err
	}
	return Paths{
		Dir:    dir,
		Vault:  filepath.Join(dir, "vault.json"),
		Broker: filepath.Join(dir, "broker.json"),
	}, nil
}

// Ensure makes the directory private to the user where the platform
// supports it.
func (p Paths) Ensure() error {
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", p.Dir, err)
	}
	// Windows ignores the mode; the profile's ACL still keeps it private.
	_ = os.Chmod(p.Dir, 0o700)
	return nil
}
