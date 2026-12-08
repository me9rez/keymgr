package main

import (
	"path/filepath"
	"testing"

	"keymgr/internal/config"

	"github.com/egoist/mygo/ui"
)

func TestSetupAddKeyAndLock(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{
		Dir:    dir,
		Vault:  filepath.Join(dir, "vault.json"),
		Broker: filepath.Join(dir, "broker.json"),
	}
	a := newApp(paths)
	t.Cleanup(func() {
		a.stopCLI()
		if a.vault != nil {
			a.vault.Lock()
		}
	})

	tt := ui.NewTester(a.view, 920, 620)
	if !tt.HasText("创建保险库") {
		t.Fatalf("first run does not offer to create a vault: %q", tt.Texts())
	}

	for _, label := range []string{"主密码", "确认主密码"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Type("correct horse battery")
	}
	if err := tt.Click("创建保险库"); err != nil {
		t.Fatal(err)
	}
	if a.mode.Peek() != modeUnlocked {
		t.Fatalf("mode after create = %q", a.mode.Peek())
	}
	if !tt.HasText("选择一个密钥") {
		t.Fatalf("unlocked screen: %q", tt.Texts())
	}

	if err := tt.Click("＋ 新建密钥"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("TEST_KEY")
	if err := tt.Click("密钥值"); err != nil {
		t.Fatal(err)
	}
	tt.Type("s3cret")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}

	if got, ok := a.vault.Get("TEST_KEY"); !ok || got != "s3cret" {
		t.Fatalf("saved secret = %q, %v", got, ok)
	}
	if !tt.HasText("TEST_KEY") {
		t.Fatalf("the list does not show the new key: %q", tt.Texts())
	}

	// Rename the entry through the editor.
	if err := tt.Click("名称"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("RENAMED_KEY")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.vault.Get("TEST_KEY"); ok {
		t.Fatal("the old name still resolves after a rename")
	}
	if got, ok := a.vault.Get("RENAMED_KEY"); !ok || got != "s3cret" {
		t.Fatalf("renamed secret = %q, %v", got, ok)
	}
	if !tt.HasText("RENAMED_KEY") {
		t.Fatalf("the list does not show the renamed key: %q", tt.Texts())
	}

	// The log panel opens and reports no requests yet.
	if err := tt.Click("日志"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("CLI 请求日志") || !tt.HasText("尚无请求") {
		t.Fatalf("log panel: %q", tt.Texts())
	}
	if err := tt.Click("收起"); err != nil {
		t.Fatal(err)
	}

	if err := tt.Click("锁定"); err != nil {
		t.Fatal(err)
	}
	if a.mode.Peek() != modeLocked || !a.vault.Locked() {
		t.Fatalf("mode %q, locked %v", a.mode.Peek(), a.vault.Locked())
	}
	if !tt.HasText("保险库已锁定") {
		t.Fatalf("locked screen: %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}
