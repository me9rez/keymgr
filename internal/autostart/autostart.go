// Package autostart manages launching Keymgr when the user signs in.
package autostart

import "errors"

// ErrUnsupported means the platform has no autostart support implemented.
var ErrUnsupported = errors.New("autostart is not supported on this platform")
