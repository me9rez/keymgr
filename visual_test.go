package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"keymgr/internal/config"
	"keymgr/internal/vault"

	"github.com/egoist/mygo/ui"
)

// TestUnlockedViewRenders draws the main screen without a window and
// checks it is not blank. Set KEYMGR_VISUAL to a file path to keep the
// image for a look.
func TestUnlockedViewRenders(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{Dir: dir, Vault: filepath.Join(dir, "vault.json"), Broker: filepath.Join(dir, "broker.json")}
	a := newApp(paths)
	v, err := vault.Create(paths.Vault, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("OPENAI_API_KEY", "sk-demo-1234567890", "工作", "演示账号"); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("GITHUB_TOKEN", "ghp_demo", "工作", "CI"); err != nil {
		t.Fatal(err)
	}
	a.vault = v
	a.refreshList()
	a.mode.Set(modeUnlocked)
	a.openEntry("OPENAI_API_KEY")
	a.cliOn.Set(false)
	a.cliLog.Set([]cliRequest{
		{Time: time.Now(), Op: "get", Name: "OPENAI_API_KEY"},
		{Time: time.Now().Add(-time.Minute), Op: "list", Name: ""},
	})
	a.showLog.Set(true)
	t.Cleanup(func() { a.stopCLI(); v.Lock() })

	tt := ui.NewTester(a.view, 920, 620)
	img := tt.Image()
	if img.Bounds().Dx() != 920 || img.Bounds().Dy() != 620 {
		t.Fatalf("image is %v", img.Bounds())
	}
	seen := false
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != img.Pix[0] {
			seen = true
			break
		}
	}
	if !seen {
		t.Fatal("the unlocked view drew a blank image")
	}
	if out := os.Getenv("KEYMGR_VISUAL"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
