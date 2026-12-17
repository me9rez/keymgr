package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"keymgr/internal/autostart"
	"keymgr/internal/broker"
	"keymgr/internal/config"
	"keymgr/internal/vault"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	modeSetup    = "setup"
	modeLocked   = "locked"
	modeUnlocked = "unlocked"

	sidebarWidth    = 280
	logDefaultWidth = 300
	logMinWidth     = 240
	logResizerWidth = 6
	editorMinWidth  = 200
)

//go:embed resources/tray.png
var trayIcon []byte

// app is the window's state. Secrets live in app.vault, never in a signal:
// the editor's fields hold only the entry being edited.
type app struct {
	paths    config.Paths
	win      *mygo.Window
	vault    *vault.Vault
	srv      *broker.Server
	tray     *mygo.Tray
	quitting bool

	mode     *ui.Signal[string]
	password *ui.Signal[string]
	confirm  *ui.Signal[string]
	errMsg   *ui.Signal[string]

	entries  *ui.Signal[[]vault.Meta]
	groups   *ui.Signal[[]vault.Group]
	selected *ui.Signal[string]
	search   *ui.Signal[string]

	creating  *ui.Signal[bool]
	formOpen  *ui.Signal[bool]
	name      *ui.Signal[string]
	value     *ui.Signal[string]
	group     *ui.Signal[string]
	note      *ui.Signal[string]
	reveal    *ui.Signal[bool]
	collapsed *ui.Signal[[]string]

	autostart     *ui.Signal[bool]
	autostartErr  *ui.Signal[string]
	dragOverGroup *ui.Signal[string]
	newGroupOpen  *ui.Signal[bool]
	newGroupName  *ui.Signal[string]
	groupErr      *ui.Signal[string]
	renameTarget  *ui.Signal[string]
	renameName    *ui.Signal[string]
	renameErr     *ui.Signal[string]

	cliOn      *ui.Signal[bool]
	cliStatus  *ui.Signal[string]
	lastAccess *ui.Signal[string]
	cliLog     *ui.Signal[[]cliRequest]
	showLog    *ui.Signal[bool]
	logWidth   *ui.Signal[float32]

	confirmDelete *ui.Signal[bool]
}

// cliRequest is one logged CLI call: a name read or a listing.
type cliRequest struct {
	Time time.Time
	Op   string
	Name string
}

// keyDrag is a key row dragged onto a group chip to change its group.
type keyDrag struct {
	Name string
}

func newApp(paths config.Paths) *app {
	mode := modeLocked
	if !vault.Exists(paths.Vault) {
		mode = modeSetup
	}
	autoOn := false
	if on, err := autostart.Enabled(); err == nil {
		autoOn = on
	} else {
		log.Println("autostart:", err)
	}
	return &app{
		paths:         paths,
		mode:          ui.NewSignal(mode),
		password:      ui.NewSignal(""),
		confirm:       ui.NewSignal(""),
		errMsg:        ui.NewSignal(""),
		entries:       ui.NewSignalFunc[[]vault.Meta](nil, slices.Equal),
		groups:        ui.NewSignalFunc[[]vault.Group](nil, slices.Equal),
		selected:      ui.NewSignal(""),
		search:        ui.NewSignal(""),
		creating:      ui.NewSignal(false),
		formOpen:      ui.NewSignal(false),
		name:          ui.NewSignal(""),
		value:         ui.NewSignal(""),
		group:         ui.NewSignal(""),
		note:          ui.NewSignal(""),
		reveal:        ui.NewSignal(false),
		collapsed:     ui.NewSignalFunc[[]string](nil, slices.Equal),
		autostart:     ui.NewSignal(autoOn),
		autostartErr:  ui.NewSignal(""),
		dragOverGroup: ui.NewSignal(""),
		newGroupOpen:  ui.NewSignal(false),
		newGroupName:  ui.NewSignal(""),
		groupErr:      ui.NewSignal(""),
		renameTarget:  ui.NewSignal(""),
		renameName:    ui.NewSignal(""),
		renameErr:     ui.NewSignal(""),
		cliOn:         ui.NewSignal(false),
		cliStatus:     ui.NewSignal("CLI 已关闭"),
		lastAccess:    ui.NewSignal("尚无 CLI 请求"),
		cliLog:        ui.NewSignalFunc[[]cliRequest](nil, slices.Equal),
		showLog:       ui.NewSignal(false),
		logWidth:      ui.NewSignal[float32](logDefaultWidth),
		confirmDelete: ui.NewSignal(false),
	}
}

// ---------------------------------------------------------------- looks

type groupColorOption struct {
	Color string
	Label string
}

var groupPalette = []groupColorOption{
	{"#2563EB", "蓝色"},
	{"#16A34A", "绿色"},
	{"#DC2626", "红色"},
	{"#D97706", "橙色"},
	{"#7C3AED", "紫色"},
	{"#0891B2", "青色"},
	{"#DB2777", "粉色"},
	{"#64748B", "灰色"},
}

const defaultGroupColor = "#64748B"

func groupColorValue(hex string) s.Color {
	if hex == "" {
		hex = defaultGroupColor
	}
	c, err := s.ParseHex(hex)
	if err != nil {
		return s.Hex(defaultGroupColor)
	}
	return c
}

// nextGroupColor picks the first palette color no group uses yet, or
// cycles through the palette when every color is taken.
func nextGroupColor(groups []vault.Group) string {
	used := make(map[string]bool, len(groups))
	for _, g := range groups {
		if g.Color != "" {
			used[strings.ToUpper(g.Color)] = true
		}
	}
	for _, c := range groupPalette {
		if !used[c.Color] {
			return c.Color
		}
	}
	return groupPalette[len(groups)%len(groupPalette)].Color
}

var (
	appPage = s.Of(s.Width(s.Fill), s.Height(s.Fill))

	headerLook = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12),
		s.Padding(14, 20),
	)

	bodyLook = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Grow(1), s.MinHeight(0))

	sidebarLook = s.Of(
		s.Width(sidebarWidth), s.NoShrink(true), s.MinHeight(0),
		s.Padding(12), s.Gap(10),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border),
	)

	logColumn = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.NoShrink(true), s.MinHeight(0))

	logResizerLook = s.Of(
		s.Width(logResizerWidth), s.NoShrink(true),
		s.Cursor(s.CursorResizeEW),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)

	editorLook = s.Of(
		s.Grow(1), s.MinWidth(0),
		s.Padding(24), s.Gap(14),
	)

	keyRowLook = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Padding(8, 10), s.Radius(6),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	keyRowSelected = s.Of(
		s.Background(s.Palette.Selection),
		s.Hover(s.Background(s.Palette.Selection)),
	)

	groupHeaderLook = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
		s.Padding(6, 6), s.Radius(8),
	)
	groupToggleLook = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6),
		s.Grow(1), s.MinWidth(0), s.Cursor(s.CursorPointer),
	)
	groupChildrenLook = s.Of(s.Gap(2), s.Padding(0, 0, 0, 14))
	groupFormLook     = s.Of(
		s.Gap(8), s.Padding(10), s.Radius(8),
		s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	)

	cardLook = s.Of(
		s.Width(s.Fill), s.MaxWidth(400),
		s.Padding(24), s.Gap(14), s.Radius(12),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 30, Color: s.RGBA(0, 0, 0, 0.08)}),
	)

	centerPage = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Align(s.Center), s.Justify(s.Center), s.Padding(24),
	)

	fieldLabel = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
	muted      = s.TextColor(s.Palette.TextMuted)
	small      = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	mono       = s.Font("monospace")
	h1         = s.Of(s.FontSize(24), s.FontWeight(s.Bold))
	h2         = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
)

func field(label string, control func()) {
	ui.Column().Style(s.Gap(5)).Children(func() {
		ui.Text(label).Style(fieldLabel)
		control()
	})
}

// ---------------------------------------------------------------- views

func (a *app) view() {
	ui.DynamicOn(a.mode.Get, func(mode string) {
		switch mode {
		case modeSetup:
			a.setupView()
		case modeLocked:
			a.lockedView()
		default:
			a.unlockedView()
		}
	})
}

func (a *app) setupView() {
	ui.Column().Style(centerPage).Children(func() {
		ui.Column().Style(cardLook).Children(func() {
			ui.Text("Keymgr").Style(h1)
			ui.Text("第一次使用：设置一个主密码。密钥只会以密文保存在这台电脑上。").Style(muted)
			field("主密码（至少 8 位）", func() {
				ui.TextInput(a.password).Password(true).Placeholder("输入主密码").OnSubmit(a.submitPassword).Label("主密码").
					Style(s.Width(s.Fill))
			})
			field("再输入一次", func() {
				ui.TextInput(a.confirm).Password(true).Placeholder("再次输入").OnSubmit(a.submitPassword).Label("确认主密码").
					Style(s.Width(s.Fill))
			})
			ui.Show(func() bool { return a.errMsg.Get() != "" }, func() {
				ui.Text(a.errMsg).Style(s.TextColor(s.Palette.Danger))
			})
			ui.PrimaryButton("创建保险库").Style(s.Width(s.Fill)).OnClick(a.submitPassword)
			ui.Text("主密码不会被保存。忘记它，保险库就无法恢复。").Style(small)
		})
	})
}

func (a *app) lockedView() {
	ui.Column().Style(centerPage).Children(func() {
		ui.Column().Style(cardLook).Children(func() {
			ui.Text("Keymgr").Style(h1)
			ui.Text("保险库已锁定。输入主密码解锁后，agent 才能通过 CLI 取用密钥。").Style(muted)
			field("主密码", func() {
				ui.TextInput(a.password).Password(true).Placeholder("输入主密码").OnSubmit(a.submitPassword).Label("主密码").
					Style(s.Width(s.Fill))
			})
			ui.Show(func() bool { return a.errMsg.Get() != "" }, func() {
				ui.Text(a.errMsg).Style(s.TextColor(s.Palette.Danger))
			})
			ui.PrimaryButton("解锁").Style(s.Width(s.Fill)).OnClick(a.submitPassword)
			ui.Text("密钥不会显示在对话里：CLI 只把它们注入子进程的环境变量。").Style(small)
		})
	})
}

func (a *app) unlockedView() {
	ui.Column().Style(appPage).Children(func() {
		a.header()
		ui.Divider()
		ui.Row().Style(bodyLook).Children(func() {
			a.sidebar()
			a.editor()
			ui.Show(a.showLog, func() {
				ui.Row().Style(logColumn).Children(func() {
					a.logResizer()
					a.logView()
				})
			})
		})
	})
	ui.Dialog(a.confirmDelete, func(ui.Element) {
		ui.Text("删除密钥？").Style(h2)
		ui.Textf("“%s” 删除后无法恢复。", a.selected)
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { a.confirmDelete.Set(false) })
			ui.PrimaryButton("删除").OnClick(a.deleteEntry)
		})
	})
	ui.DialogFor(a.renameTarget, func(old string, _ ui.Element) {
		a.renameGroupDialog(old)
	})
}

func (a *app) header() {
	ui.Row().Style(headerLook).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text("Keymgr").Style(s.FontSize(19), s.FontWeight(s.Bold))
			ui.Text(a.cliStatus).Style(small)
			ui.Text(a.lastAccess).Style(small)
		})
		ui.Switch(a.cliOn, "CLI 访问")
		ui.Switch(a.autostart, "开机自启动")
		ui.Button("日志").Tooltip("查看本次运行的 CLI 请求记录").OnClick(func() { a.showLog.Set(!a.showLog.Peek()) })
		ui.Button("锁定").OnClick(a.lock)
	})
	ui.Show(func() bool { return a.autostartErr.Get() != "" }, func() {
		ui.Text(a.autostartErr).Style(s.Padding(0, 20), s.TextColor(s.Palette.Danger))
	})
	ui.Watch(a.cliOn.Get, func(on, _ bool) { a.applyCLI(on) })
	first := true
	reverting := false
	ui.Watch(a.autostart.Get, func(on, prev bool) {
		if first {
			first = false
			return
		}
		if reverting {
			reverting = false
			return
		}
		if err := autostart.Set(on); err != nil {
			reverting = true
			a.autostart.Set(prev)
			a.autostartErr.Set("开机自启动设置失败：" + err.Error())
			return
		}
		a.autostartErr.Set("")
	})
}

func (a *app) sidebar() {
	treeGroups := ui.NewMemoFunc(func() []vault.Group {
		groups := slices.Clone(a.groups.Get())
		slices.SortFunc(groups, func(x, y vault.Group) int { return strings.Compare(x.Name, y.Name) })
		hasUngrouped := false
		for _, m := range a.entries.Get() {
			if m.Group == "" {
				hasUngrouped = true
				break
			}
		}
		if len(groups) > 0 || hasUngrouped {
			groups = append(groups, vault.Group{Name: "未分组"})
		}
		return groups
	}, slices.Equal)
	matchCount := ui.NewMemo(func() int {
		q := strings.ToLower(strings.TrimSpace(a.search.Get()))
		all := a.entries.Get()
		if q == "" {
			return len(all)
		}
		n := 0
		for _, m := range all {
			if strings.Contains(strings.ToLower(m.Name+" "+m.Note+" "+m.Group), q) {
				n++
			}
		}
		return n
	})
	count := ui.NewMemo(func() int { return len(a.entries.Get()) })

	ui.Column().Style(sidebarLook).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("密钥").Style(s.FontWeight(s.Bold))
			ui.Badge(func() string { return fmt.Sprintf("%d", count.Get()) })
			ui.Spacer()
		})
		ui.TextInput(a.search).Placeholder("搜索名称、备注或分组").Label("搜索").Style(s.Width(s.Fill))
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Padding(0, 2)).Children(func() {
			ui.Text("分组").Style(small, s.FontWeight(s.Medium), s.Grow(1))
			ui.Button("＋ 新建分组").OnClick(a.toggleNewGroup).
				Style(s.Padding(2, 8), s.Height(24), s.FontSize(12), s.MinWidth(0),
					s.Background(s.Transparent), s.BorderWidth(0),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)))
		})
		ui.Show(a.newGroupOpen, func() {
			ui.Column().Style(groupFormLook).Children(func() {
				ui.Text("新建分组").Style(small, s.FontWeight(s.Medium))
				ui.TextInput(a.newGroupName).Placeholder("输入分组名称").OnSubmit(a.addGroup).
					Label("新分组名称").Style(s.Width(s.Fill))
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.PrimaryButton("创建").Style(s.Grow(1)).OnClick(a.addGroup)
					ui.Button("取消").OnClick(a.cancelNewGroup)
				})
				ui.Show(func() bool { return a.groupErr.Get() != "" }, func() {
					ui.Text(a.groupErr).Style(s.TextColor(s.Palette.Danger))
				})
			})
		})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(2)).Children(func() {
			ui.For(treeGroups, func(g vault.Group) string { return g.Name }, func(g vault.Group) {
				a.groupNode(g)
			})
			ui.Show(func() bool { return matchCount.Get() == 0 }, func() {
				if len(a.entries.Peek()) == 0 {
					ui.Text("还没有密钥").Style(s.Padding(8), small)
					return
				}
				ui.Text("没有匹配的密钥").Style(s.Padding(8), small)
			})
		})
		ui.PrimaryButton("＋ 新建密钥").Style(s.Width(s.Fill)).OnClick(a.newEntry)
	})
}

// groupNode is one folder in the sidebar tree: its header toggles the
// children and accepts keys dragged onto it; expanded children are the
// keys in that group.
func (a *app) groupNode(g vault.Group) {
	name := g.Name
	group := name
	if name == "未分组" {
		group = ""
	}
	colorHex := func() string {
		if name == "未分组" {
			return defaultGroupColor
		}
		for _, gr := range a.groups.Get() {
			if gr.Name == name {
				return gr.Color
			}
		}
		return ""
	}
	bgColor := func() s.Color {
		alpha := float32(0.14)
		if name == "未分组" {
			alpha = 0.08
		}
		if a.dragOverGroup.Get() == name {
			alpha += 0.12
		}
		return groupColorValue(colorHex()).Alpha(alpha)
	}
	entries := ui.NewMemoFunc(func() []vault.Meta {
		q := strings.ToLower(strings.TrimSpace(a.search.Get()))
		out := make([]vault.Meta, 0)
		for _, m := range a.entries.Get() {
			if m.Group != group {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(m.Name+" "+m.Note+" "+m.Group), q) {
				continue
			}
			out = append(out, m)
		}
		return out
	}, slices.Equal)
	visible := ui.NewMemo(func() bool {
		q := strings.ToLower(strings.TrimSpace(a.search.Get()))
		if q == "" || len(entries.Get()) > 0 {
			return true
		}
		return name != "未分组" && strings.Contains(strings.ToLower(name), q)
	})
	expanded := ui.NewMemo(func() bool {
		return a.search.Get() != "" || !slices.Contains(a.collapsed.Get(), name)
	})
	count := ui.NewMemo(func() int { return len(entries.Get()) })

	ui.Show(visible, func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			header := ui.Row().
				Style(groupHeaderLook, s.Background(bgColor)).
				OnDragOver(func(_ keyDrag, over bool) {
					if over {
						a.dragOverGroup.Set(name)
					} else if a.dragOverGroup.Peek() == name {
						a.dragOverGroup.Set("")
					}
				}).
				OnDrop(func(d keyDrag, _ ui.Point) {
					if a.dragOverGroup.Peek() == name {
						a.dragOverGroup.Set("")
					}
					a.moveKeyToGroup(d.Name, group)
				})
			if name != "未分组" {
				header = header.ContextMenu(func(m *ui.Menu) {
					current := a.groupColorHex(name)
					m.Item("重命名分组…").OnClick(func() { a.openRenameGroup(name) })
					m.Separator()
					m.Submenu("分组颜色", func(m *ui.Menu) {
						for _, opt := range groupPalette {
							opt := opt
							m.Item(opt.Label).Checked(current == opt.Color).
								OnClick(func() { a.setGroupColor(name, opt.Color) })
						}
						m.Separator()
						m.Item("恢复默认").Checked(current == "" || current == defaultGroupColor).
							OnClick(func() { a.setGroupColor(name, "") })
					})
				})
			}
			header.Children(func() {
				ui.Row().Style(groupToggleLook).
					OnClick(func() { a.toggleGroup(name) }).
					Children(func() {
						ui.Text(func() string {
							if expanded.Get() {
								return "▾"
							}
							return "▸"
						}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(10), s.NoShrink(true))
						ui.Text(name).Style(s.FontSize(13), s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true))
					})
				ui.Text(func() string { return fmt.Sprintf("%d", count.Get()) }).
					Style(small, s.Width(20), s.NoShrink(true))
			})
			ui.Show(expanded, func() {
				ui.Column().Style(groupChildrenLook).Children(func() {
					ui.For(entries, func(m vault.Meta) string { return m.Name }, func(m vault.Meta) {
						a.keyRow(m)
					})
					ui.Show(func() bool { return len(entries.Get()) == 0 }, func() {
						ui.Text("（空）").Style(s.Padding(4, 8), small)
					})
				})
			})
		})
	})
}

func (a *app) cancelNewGroup() {
	a.newGroupOpen.Set(false)
	a.newGroupName.Set("")
	a.groupErr.Set("")
}

func (a *app) openRenameGroup(name string) {
	a.renameErr.Set("")
	a.renameName.Set(name)
	a.renameTarget.Set(name)
}

func (a *app) renameGroupDialog(old string) {
	ui.Text("重命名分组").Style(s.FontSize(17), s.FontWeight(s.Bold))
	ui.Textf("“%s” 中的密钥会一起移到新分组。", old)
	ui.Column().Style(s.Width(320), s.Gap(6)).Children(func() {
		ui.Text("新名称").Style(fieldLabel)
		ui.TextInput(a.renameName).Placeholder("输入分组名称").OnSubmit(a.confirmRenameGroup).
			Label("分组新名称").Style(s.Width(s.Fill))
	})
	ui.Show(func() bool { return a.renameErr.Get() != "" }, func() {
		ui.Text(a.renameErr).Style(s.TextColor(s.Palette.Danger))
	})
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Button("取消").OnClick(func() { a.renameTarget.Set("") })
		ui.Spacer()
		ui.PrimaryButton("保存名称").OnClick(a.confirmRenameGroup)
	})
}

func (a *app) confirmRenameGroup() {
	old := a.renameTarget.Peek()
	if old == "" {
		return
	}
	name := strings.TrimSpace(a.renameName.Peek())
	if name == "" {
		a.renameErr.Set("请输入分组名称。")
		return
	}
	if name == "全部" || name == "未分组" {
		a.renameErr.Set("“全部”和“未分组”是保留名称。")
		return
	}
	if a.vault == nil || a.vault.Locked() {
		a.renameErr.Set("保险库已锁定。")
		return
	}
	if err := a.vault.RenameGroup(old, name); err != nil {
		a.renameErr.Set(userError(err))
		return
	}
	if a.selected.Peek() != "" {
		if e, ok := a.vault.Entry(a.selected.Peek()); ok {
			a.group.Set(e.Group)
		}
	}
	a.collapsed.Update(func(list []string) []string {
		next := slices.Clone(list)
		if i := slices.Index(next, old); i >= 0 {
			next[i] = name
		}
		return next
	})
	a.refreshList()
	a.renameTarget.Set("")
	a.renameName.Set("")
	a.renameErr.Set("")
	ui.Current().Toast("已重命名为 " + name)
}

func (a *app) groupColorHex(name string) string {
	for _, g := range a.groups.Peek() {
		if g.Name == name {
			return g.Color
		}
	}
	return ""
}

func (a *app) setGroupColor(name, color string) {
	if a.vault == nil || a.vault.Locked() {
		return
	}
	if err := a.vault.SetGroupColor(name, color); err != nil {
		log.Println("group color:", err)
		return
	}
	a.refreshList()
}

func (a *app) toggleGroup(name string) {
	a.collapsed.Update(func(list []string) []string {
		next := slices.Clone(list)
		if i := slices.Index(next, name); i >= 0 {
			return slices.Delete(next, i, i+1)
		}
		return append(next, name)
	})
}

func (a *app) keyRow(m vault.Meta) {
	sub := m.Note
	if sub == "" {
		sub = m.Updated.Local().Format("2006-01-02 15:04")
	}
	if m.Group != "" {
		sub = m.Group + " · " + sub
	}
	ui.Row().
		Style(keyRowLook, s.When(func() bool { return a.selected.Get() == m.Name }, keyRowSelected)).
		Drag(keyDrag{Name: m.Name}).
		OnDragging(func(on bool) {
			if !on && a.dragOverGroup.Peek() != "" {
				a.dragOverGroup.Set("")
			}
		}).
		OnClick(func() { a.openEntry(m.Name) }).
		Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(m.Name).Style(mono, s.SingleLine(true))
				ui.Text(sub).Style(small, s.SingleLine(true))
			})
		})
}

func (a *app) editor() {
	ui.ScrollView().Style(editorLook).Children(func() {
		ui.Show(a.formOpen, func() {
			a.form()
		}, func() {
			ui.Column().Style(s.Gap(8), s.MaxWidth(520)).Children(func() {
				ui.Text("选择一个密钥，或新建一个").Style(h2)
				ui.Text("保存后，agent 可以运行 `keymgr run NAME -- 命令`，" +
					"密钥只会出现在子进程的环境变量中，不会进入对话。").Style(muted)
			})
		})
	})
}

// logWidthLimit is the widest the log panel may be in a window this wide,
// keeping the editor usable.
func logWidthLimit(windowWidth float32) float32 {
	return max(windowWidth-sidebarWidth-logResizerWidth-editorMinWidth, logMinWidth)
}

// logResizer is the handle that drags the log panel wider or narrower.
func (a *app) logResizer() {
	var startX, startWidth float32
	dragging := false
	ui.Box().Style(logResizerLook).OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			dragging = true
			startX = ev.Window.X
			startWidth = min(a.logWidth.Peek(), logWidthLimit(ui.Current().Size().Peek().Width))
		case ui.PointerMove:
			if !dragging {
				return
			}
			w := startWidth - (ev.Window.X - startX)
			a.logWidth.Set(min(max(w, logMinWidth), logWidthLimit(ui.Current().Size().Peek().Width)))
		case ui.PointerRelease, ui.PointerCancel:
			dragging = false
		}
	})
}

func (a *app) logView() {
	size := ui.Current().Size()
	var (
		logPanel = s.Of(
			s.Width(func() float32 {
				return min(a.logWidth.Get(), logWidthLimit(size.Get().Width))
			}),
			s.NoShrink(true), s.MinHeight(0),
			s.Padding(12), s.Gap(8),
			s.Background(s.Palette.Surface),
		)
		logRow = s.Of(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12),
			s.Padding(4, 8), s.Radius(6),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
		)
	)

	ui.Column().Style(logPanel).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("CLI 请求日志").Style(s.FontSize(14), s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Button("收起").OnClick(func() { a.showLog.Set(false) })
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("仅保存在本次运行").Style(small)
			ui.Spacer()
			ui.Button("清空").Disabled(func() bool { return len(a.cliLog.Peek()) == 0 }).
				OnClick(func() { a.cliLog.Set(nil) })
		})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(2)).Children(func() {
			ui.For(a.cliLog, func(e cliRequest) string {
				return fmt.Sprintf("%d|%s|%s", e.Time.UnixNano(), e.Op, e.Name)
			}, func(e cliRequest) {
				ui.Row().Style(logRow).Children(func() {
					ui.Text(e.Time.Format("15:04:05")).Style(small, s.Width(64))
					ui.Text(opLabel(e.Op)).Style(small, s.Width(48))
					ui.Text(e.Name).Style(mono, s.Grow(1), s.SingleLine(true))
				})
			})
			ui.Show(func() bool { return len(a.cliLog.Get()) == 0 }, func() {
				ui.Text("尚无请求").Style(s.Padding(4, 8), small)
			})
		})
	})
}

func opLabel(op string) string {
	switch op {
	case "get":
		return "取用"
	case "list":
		return "列表"
	}
	return op
}

func (a *app) form() {
	title := ui.NewMemo(func() string {
		if a.creating.Get() {
			return "新建密钥"
		}
		return a.selected.Get()
	})

	ui.Column().Style(s.MaxWidth(680), s.Gap(14)).Children(func() {
		ui.Text(title).Style(h2)

		field("名称（CLI 用它引用密钥，可改名）", func() {
			ui.TextInput(a.name).
				Placeholder("例如 OPENAI_API_KEY").Label("名称").
				Style(s.Width(s.Fill), mono)
		})

		field("分组（可选）", func() {
			ui.TextInput(a.group).Placeholder("例如 工作、个人、测试").Label("分组").
				Style(s.Width(s.Fill))
		})

		field("密钥值", func() {
			ui.TextInput(a.value).Password(func() bool { return !a.reveal.Get() }).
				Placeholder("粘贴或生成一个值").Label("密钥值").
				Style(s.Width(s.Fill), mono)
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Toggle(a.reveal, "显示")
			ui.Button("复制").OnClick(a.copyValue)
			ui.Button("随机生成").OnClick(a.generateValue)
		})

		field("备注", func() {
			ui.TextInput(a.note).Placeholder("用途、账号、到期时间…").Label("备注").
				Style(s.Width(s.Fill))
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.PrimaryButton("保存").OnClick(a.save)
			ui.Button("删除").Disabled(func() bool { return a.creating.Get() }).
				OnClick(func() { a.confirmDelete.Set(true) })
			ui.Spacer()
			ui.Text("AES-256-GCM · scrypt").Style(small)
		})

		ui.Show(func() bool { return a.errMsg.Get() != "" }, func() {
			ui.Text(a.errMsg).Style(s.TextColor(s.Palette.Danger))
		})
	})
}

// ---------------------------------------------------------------- actions

func (a *app) submitPassword() {
	a.errMsg.Set("")
	pw := a.password.Peek()
	if a.mode.Peek() == modeSetup {
		if len(pw) < vault.MinPasswordLength {
			a.errMsg.Set(fmt.Sprintf("主密码至少需要 %d 位。", vault.MinPasswordLength))
			return
		}
		if pw != a.confirm.Peek() {
			a.errMsg.Set("两次输入的主密码不一致。")
			return
		}
		v, err := vault.Create(a.paths.Vault, pw)
		if err != nil {
			a.errMsg.Set(userError(err))
			return
		}
		a.vault = v
	} else {
		v, err := vault.Open(a.paths.Vault, pw)
		if err != nil {
			a.errMsg.Set(userError(err))
			return
		}
		a.vault = v
	}
	a.password.Set("")
	a.confirm.Set("")
	a.refreshList()
	a.selected.Set("")
	a.formOpen.Set(false)
	a.creating.Set(false)
	a.collapsed.Set(nil)
	a.mode.Set(modeUnlocked)
	a.cliOn.Set(true)
	a.applyCLI(true)
	ui.Current().Toast("保险库已解锁")
}

func (a *app) lock() {
	a.stopCLI()
	if a.vault != nil {
		a.vault.Lock()
	}
	a.password.Set("")
	a.confirm.Set("")
	a.errMsg.Set("")
	a.entries.Set(nil)
	a.groups.Set(nil)
	a.selected.Set("")
	a.search.Set("")
	a.name.Set("")
	a.value.Set("")
	a.group.Set("")
	a.note.Set("")
	a.reveal.Set(false)
	a.collapsed.Set(nil)
	a.newGroupOpen.Set(false)
	a.newGroupName.Set("")
	a.groupErr.Set("")
	a.renameTarget.Set("")
	a.renameName.Set("")
	a.renameErr.Set("")
	a.creating.Set(false)
	a.formOpen.Set(false)
	a.lastAccess.Set("尚无 CLI 请求")
	a.cliOn.Set(false)
	a.mode.Set(modeLocked)
	a.updateTrayTip()
}

func (a *app) applyCLI(on bool) {
	defer a.updateTrayTip()
	if on {
		if a.vault == nil || a.vault.Locked() {
			a.cliStatus.Set("保险库已锁定")
			return
		}
		if a.srv != nil {
			a.cliStatus.Set("CLI 已开启 · " + a.srv.Addr())
			return
		}
		srv, err := broker.Start(a.paths.Broker, vaultProvider{a}, a.noteAccess)
		if err != nil {
			if errors.Is(err, broker.ErrAlreadyRunning) {
				a.cliStatus.Set("已有另一个 Keymgr 实例在提供 CLI")
			} else {
				a.cliStatus.Set("CLI 启动失败：" + err.Error())
			}
			a.cliOn.Set(false)
			return
		}
		a.srv = srv
		a.cliStatus.Set("CLI 已开启 · " + srv.Addr())
		return
	}
	a.stopCLI()
	a.cliStatus.Set("CLI 已关闭")
}

func (a *app) stopCLI() {
	if a.srv != nil {
		a.srv.Stop()
		a.srv = nil
	}
}

func (a *app) noteAccess(op, name string) {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		a.cliLog.Update(func(l []cliRequest) []cliRequest {
			next := make([]cliRequest, 0, len(l)+1)
			next = append(next, cliRequest{Time: time.Now(), Op: op, Name: name})
			next = append(next, l...)
			if len(next) > 200 {
				next = next[:200]
			}
			return next
		})
		shown := name
		if shown == "" {
			shown = opLabel(op)
		}
		a.lastAccess.Set(fmt.Sprintf("最近请求：%s · %s", shown, time.Now().Format("15:04:05")))
	})
}

// setupTray puts Keymgr in the notification area. Closing the window
// hides it there; the vault stays unlocked and the CLI keeps working
// until the user locks or quits from this menu.
func (a *app) setupTray() {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "打开 Keymgr",
			Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow() },
		},
		{
			Label: "锁定并隐藏",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.lock()
				a.hideToTray()
			},
		},
		mygo.Separator(),
		{
			Label: "退出",
			Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() },
		},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           trayIcon,
		IconIsTemplate: true,
		ToolTip:        "Keymgr",
		Menu:           menu,
	})
	if err != nil {
		log.Println("tray:", err)
		return
	}
	a.tray = tray
	// A left click brings the window back; the menu stays on right click.
	// macOS shows a status item's menu on a left click, so there the menu
	// keeps opening as before.
	tray.OnClick(a.showWindow)
	a.updateTrayTip()
}

func (a *app) showWindow() {
	if a.win == nil || a.win.IsDestroyed() {
		return
	}
	a.win.Show()
	a.win.Restore()
	a.win.Focus()
}

func (a *app) hideToTray() {
	if a.win == nil || a.win.IsDestroyed() {
		return
	}
	a.win.Hide()
	a.updateTrayTip()
}

func (a *app) updateTrayTip() {
	if a.tray == nil {
		return
	}
	tip := "Keymgr · 已锁定"
	switch a.mode.Peek() {
	case modeSetup:
		tip = "Keymgr · 尚未创建保险库"
	case modeUnlocked:
		if a.cliOn.Peek() {
			tip = "Keymgr · 已解锁 · CLI 开启"
		} else {
			tip = "Keymgr · 已解锁 · CLI 关闭"
		}
	}
	a.tray.SetToolTip(tip)
}

func (a *app) refreshList() {
	if a.vault == nil || a.vault.Locked() {
		a.entries.Set(nil)
		a.groups.Set(nil)
		return
	}
	a.entries.Set(a.vault.List())
	a.groups.Set(a.vault.Groups())
}

func (a *app) toggleNewGroup() {
	open := a.newGroupOpen.Peek()
	a.groupErr.Set("")
	if open {
		a.newGroupOpen.Set(false)
		return
	}
	a.newGroupName.Set("")
	a.newGroupOpen.Set(true)
}

func (a *app) addGroup() {
	if a.vault == nil || a.vault.Locked() {
		a.groupErr.Set("保险库已锁定。")
		return
	}
	name := strings.TrimSpace(a.newGroupName.Peek())
	if name == "" {
		a.groupErr.Set("请输入分组名称。")
		return
	}
	if name == "全部" || name == "未分组" {
		a.groupErr.Set("“全部”和“未分组”是保留名称。")
		return
	}
	if err := a.vault.AddGroup(name, nextGroupColor(a.vault.Groups())); err != nil {
		a.groupErr.Set(userError(err))
		return
	}
	a.refreshList()
	a.newGroupName.Set("")
	a.newGroupOpen.Set(false)
	a.groupErr.Set("")
	ui.Current().Toast("已创建分组 " + name)
}

func (a *app) openEntry(name string) {
	if a.vault == nil || a.vault.Locked() {
		return
	}
	e, ok := a.vault.Entry(name)
	if !ok {
		return
	}
	a.selected.Set(e.Name)
	a.name.Set(e.Name)
	a.value.Set(e.Value)
	a.group.Set(e.Group)
	a.note.Set(e.Note)
	a.reveal.Set(false)
	a.creating.Set(false)
	a.formOpen.Set(true)
	a.errMsg.Set("")
}

func (a *app) newEntry() {
	a.selected.Set("")
	a.name.Set("")
	a.value.Set("")
	a.group.Set("")
	a.note.Set("")
	a.reveal.Set(false)
	a.creating.Set(true)
	a.formOpen.Set(true)
	a.errMsg.Set("")
}

func (a *app) save() {
	if a.vault == nil || a.vault.Locked() {
		a.errMsg.Set("保险库已锁定。")
		return
	}
	name := strings.TrimSpace(a.name.Peek())
	if err := vault.ValidateName(name); err != nil {
		a.errMsg.Set("名称不能为空，也不能包含空格或控制字符。")
		return
	}
	if a.value.Peek() == "" {
		a.errMsg.Set("密钥值不能为空。")
		return
	}
	if a.creating.Peek() {
		for _, m := range a.entries.Peek() {
			if m.Name == name {
				a.errMsg.Set("同名密钥已存在；请选择它再编辑。")
				return
			}
		}
		if err := a.vault.Put(name, a.value.Peek(), strings.TrimSpace(a.group.Peek()), strings.TrimSpace(a.note.Peek())); err != nil {
			a.errMsg.Set(userError(err))
			return
		}
	} else {
		old := a.selected.Peek()
		if old == "" {
			a.errMsg.Set("没有选中的密钥。")
			return
		}
		if err := a.vault.Update(old, name, a.value.Peek(), strings.TrimSpace(a.group.Peek()), strings.TrimSpace(a.note.Peek())); err != nil {
			a.errMsg.Set(userError(err))
			return
		}
	}
	a.errMsg.Set("")
	a.refreshList()
	a.selected.Set(name)
	a.creating.Set(false)
	ui.Current().Toast("已保存 " + name)
}

func (a *app) copyValue() {
	v := a.value.Peek()
	if v == "" {
		return
	}
	ui.Current().WriteClipboard(v)
	ui.Current().Toast("已复制到剪贴板")
}

func (a *app) generateValue() {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		a.errMsg.Set("无法生成随机值：" + err.Error())
		return
	}
	a.value.Set(base64.RawURLEncoding.EncodeToString(b))
	a.reveal.Set(true)
}

// moveKeyToGroup changes a key's group after a drop on a group chip.
func (a *app) moveKeyToGroup(name, group string) {
	if a.vault == nil || a.vault.Locked() {
		return
	}
	e, ok := a.vault.Entry(name)
	if !ok || e.Group == group {
		return
	}
	if err := a.vault.Update(e.Name, e.Name, e.Value, group, e.Note); err != nil {
		a.errMsg.Set(userError(err))
		return
	}
	a.refreshList()
	if a.selected.Peek() == name {
		a.group.Set(group)
	}
	if group == "" {
		ui.Current().Toast("已将 " + name + " 移到未分组")
	} else {
		ui.Current().Toast("已将 " + name + " 移到 " + group)
	}
}

func (a *app) deleteEntry() {
	a.confirmDelete.Set(false)
	name := a.selected.Peek()
	if name == "" || a.vault == nil {
		return
	}
	if err := a.vault.Delete(name); err != nil {
		a.errMsg.Set(userError(err))
		return
	}
	a.refreshList()
	a.selected.Set("")
	a.name.Set("")
	a.value.Set("")
	a.group.Set("")
	a.note.Set("")
	a.creating.Set(false)
	a.formOpen.Set(false)
	ui.Current().Toast("已删除 " + name)
}

func userError(err error) string {
	switch {
	case errors.Is(err, vault.ErrWrongPassword):
		return "主密码错误。"
	case errors.Is(err, vault.ErrExists):
		return "保险库已存在。"
	case errors.Is(err, vault.ErrNotFound):
		return "找不到这个密钥。"
	case errors.Is(err, vault.ErrNameExists):
		return "同名密钥已存在。"
	case errors.Is(err, vault.ErrLocked):
		return "保险库已锁定。"
	case errors.Is(err, vault.ErrBadName):
		return "密钥名称无效。"
	case errors.Is(err, vault.ErrBadGroup):
		return "分组名称无效（不能包含控制字符，且不超过 64 字）。"
	case errors.Is(err, vault.ErrGroupNotFound):
		return "找不到这个分组。"
	case errors.Is(err, vault.ErrGroupExists):
		return "同名分组已存在。"
	case errors.Is(err, vault.ErrBadColor):
		return "分组颜色无效。"
	}
	return err.Error()
}

// vaultProvider lends the unlocked vault to the broker.
type vaultProvider struct{ a *app }

func (p vaultProvider) Secret(name string) (string, bool) {
	if p.a.vault == nil {
		return "", false
	}
	return p.a.vault.Get(name)
}

func (p vaultProvider) List() []vault.Meta {
	if p.a.vault == nil {
		return nil
	}
	return p.a.vault.List()
}

// runGUI starts the desktop app.
func runGUI() {
	paths, err := config.Resolve()
	if err != nil {
		log.Fatal(err)
	}
	if err := paths.Ensure(); err != nil {
		log.Fatal(err)
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	a := newApp(paths)
	mygo.App.OnSecondInstance(func([]string, string) { a.showWindow() })
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "Keymgr",
			Width:     920,
			Height:    620,
			MinWidth:  720,
			MinHeight: 480,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
		a.win.OnClose(func(e *mygo.CloseEvent) {
			// Without a tray icon there would be no way back, so keep the
			// ordinary close in that case.
			if a.quitting || a.tray == nil {
				return
			}
			e.PreventDefault()
			a.hideToTray()
		})
		a.setupTray()
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
			a.quitting = true
			a.stopCLI()
			if a.vault != nil {
				a.vault.Lock()
			}
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
