//go:build windows

package autostart

import "testing"

func TestQuotePath(t *testing.T) {
	if got, want := quotePath(`C:\Program Files\Keymgr\keymgr-desktop.exe`), `"C:\Program Files\Keymgr\keymgr-desktop.exe"`; got != want {
		t.Fatalf("quotePath = %q, want %q", got, want)
	}
}
