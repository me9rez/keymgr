package main

import (
	"path/filepath"
	"slices"
	"testing"

	"keymgr/internal/config"

	"github.com/egoist/mygo/ui"
)

func TestLogPanelResizesByDrag(t *testing.T) {
	dir := t.TempDir()
	a := newApp(config.Paths{
		Dir:    dir,
		Vault:  filepath.Join(dir, "vault.json"),
		Broker: filepath.Join(dir, "broker.json"),
	})
	a.mode.Set(modeUnlocked)
	a.showLog.Set(true)
	tt := ui.NewTester(a.view, 920, 620)

	// The handle sits just left of the log panel, at the window's right.
	x := float32(920 - logDefaultWidth - logResizerWidth + logResizerWidth/2)
	tt.Drag(ui.Point{X: x, Y: 300}, ui.Point{X: x - 100, Y: 300})
	if got := a.logWidth.Peek(); got != logDefaultWidth+100 {
		t.Fatalf("dragged left, the log is %v wide", got)
	}

	// Dragging past the editor's floor stops at the limit, not off-screen.
	tt.Drag(ui.Point{X: x - 100, Y: 300}, ui.Point{X: 0, Y: 300})
	if got, want := a.logWidth.Peek(), logWidthLimit(920); got != want {
		t.Fatalf("dragged far left, the log is %v wide, want %v", got, want)
	}

	// Dragging right narrows it, but not below its minimum.
	hx := float32(920 - logWidthLimit(920) - logResizerWidth + logResizerWidth/2)
	tt.Drag(ui.Point{X: hx, Y: 300}, ui.Point{X: 900, Y: 300})
	if got := a.logWidth.Peek(); got != logMinWidth {
		t.Fatalf("dragged right, the log is %v wide", got)
	}
}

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
	if err := tt.Click("分组"); err != nil {
		t.Fatal(err)
	}
	tt.Type("工作")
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
	if e, ok := a.vault.Entry("TEST_KEY"); !ok || e.Group != "工作" {
		t.Fatalf("saved entry group = %q, %v", e.Group, ok)
	}
	if !tt.HasText("开机自启动") {
		t.Fatalf("the header does not offer autostart: %q", tt.Texts())
	}
	// Create an empty group directly from the sidebar.
	if err := tt.Click("＋ 新建分组"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("新分组名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("空分组")
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	groupColor := func(name string) (string, bool) {
		for _, g := range a.vault.Groups() {
			if g.Name == name {
				return g.Color, true
			}
		}
		return "", false
	}
	if col, ok := groupColor("空分组"); !ok || col == "" {
		t.Fatalf("new group color = %q, %v (groups %+v)", col, ok, a.vault.Groups())
	}
	if !tt.HasText("空分组") {
		t.Fatalf("the sidebar does not show the new group: %q", tt.Texts())
	}
	// Pick a background color for the group from its right-click menu.
	if err := tt.RightClick("空分组"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("分组颜色", "紫色"); err != nil {
		t.Fatal(err)
	}
	if col, ok := groupColor("空分组"); !ok || col != "#7C3AED" {
		t.Fatalf("group color after picking purple = %q, %v", col, ok)
	}
	// Rename the group from its right-click menu; its color stays.
	if err := tt.RightClick("空分组"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("重命名分组…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("重命名分组") {
		t.Fatalf("the rename dialog did not open: %q", tt.Texts())
	}
	if err := tt.Click("分组新名称"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("新空组")
	if err := tt.Click("保存名称"); err != nil {
		t.Fatal(err)
	}
	if _, ok := groupColor("空分组"); ok {
		t.Fatal("the old group name still exists after renaming")
	}
	if col, ok := groupColor("新空组"); !ok || col != "#7C3AED" {
		t.Fatalf("renamed group color = %q, %v", col, ok)
	}
	if !tt.HasText("新空组") {
		t.Fatalf("the sidebar does not show the renamed group: %q", tt.Texts())
	}
	// Groups are folders in a tree: clicking a group collapses or
	// expands its keys, and dragging a key onto a folder changes its
	// group.
	if err := a.vault.Put("OTHER_KEY", "second", "工作", ""); err != nil {
		t.Fatal(err)
	}
	a.refreshList()
	tt.Frame()
	if !tt.HasText("工作") || !tt.HasText("未分组") {
		t.Fatalf("the sidebar does not offer the groups: %q", tt.Texts())
	}
	if err := tt.Click("工作"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(a.collapsed.Peek(), "工作") {
		t.Fatalf("clicking the group did not collapse it: %v", a.collapsed.Peek())
	}
	if err := tt.Click("工作"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(a.collapsed.Peek(), "工作") {
		t.Fatalf("clicking the group again did not expand it: %v", a.collapsed.Peek())
	}
	if !tt.HasText("OTHER_KEY") {
		t.Fatalf("the expanded group does not show its key: %q", tt.Texts())
	}
	keyAt := func() ui.Point {
		r, ok := tt.Find("TEST_KEY")
		if !ok {
			t.Fatal("no TEST_KEY row to drag")
		}
		return r.Center()
	}
	chipAt := func(label string) ui.Point {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %s drop target", label)
		}
		return r.Center()
	}
	// Drag TEST_KEY out of its group onto 未分组.
	tt.Drag(keyAt(), chipAt("未分组"))
	if e, ok := a.vault.Entry("TEST_KEY"); !ok || e.Group != "" {
		t.Fatalf("after dragging to 未分组, group = %q, %v", e.Group, ok)
	}
	// Drag it back onto 工作.
	tt.Drag(keyAt(), chipAt("工作"))
	if e, ok := a.vault.Entry("TEST_KEY"); !ok || e.Group != "工作" {
		t.Fatalf("after dragging to 工作, group = %q, %v", e.Group, ok)
	}
	if e, ok := a.vault.Entry("OTHER_KEY"); !ok || e.Group != "工作" {
		t.Fatalf("dragging changed another key's group: %q, %v", e.Group, ok)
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
	if e, ok := a.vault.Entry("RENAMED_KEY"); !ok || e.Group != "工作" {
		t.Fatalf("rename lost the group: %q, %v", e.Group, ok)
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
