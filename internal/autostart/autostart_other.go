//go:build !windows

package autostart

// Enabled reports whether Keymgr starts automatically; unsupported here.
func Enabled() (bool, error) { return false, nil }

// Set enables or disables autostart; unsupported here.
func Set(bool) error { return ErrUnsupported }
