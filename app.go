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
	selected *ui.Signal[string]
	search   *ui.Signal[string]

	creating *ui.Signal[bool]
	formOpen *ui.Signal[bool]
	name     *ui.Signal[string]
	value    *ui.Signal[string]
	note     *ui.Signal[string]
	reveal   *ui.Signal[bool]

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

func newApp(paths config.Paths) *app {
	mode := modeLocked
	if !vault.Exists(paths.Vault) {
		mode = modeSetup
	}
	return &app{
		paths:         paths,
		mode:          ui.NewSignal(mode),
		password:      ui.NewSignal(""),
		confirm:       ui.NewSignal(""),
		errMsg:        ui.NewSignal(""),
		entries:       ui.NewSignalFunc[[]vault.Meta](nil, slices.Equal),
		selected:      ui.NewSignal(""),
		search:        ui.NewSignal(""),
		creating:      ui.NewSignal(false),
		formOpen:      ui.NewSignal(false),
		name:          ui.NewSignal(""),
		value:         ui.NewSignal(""),
		note:          ui.NewSignal(""),
		reveal:        ui.NewSignal(false),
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
}

func (a *app) header() {
	ui.Row().Style(headerLook).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text("Keymgr").Style(s.FontSize(19), s.FontWeight(s.Bold))
			ui.Text(a.cliStatus).Style(small)
			ui.Text(a.lastAccess).Style(small)
		})
		ui.Switch(a.cliOn, "CLI 访问")
		ui.Button("日志").Tooltip("查看本次运行的 CLI 请求记录").OnClick(func() { a.showLog.Set(!a.showLog.Peek()) })
		ui.Button("锁定").OnClick(a.lock)
	})
	ui.Watch(a.cliOn.Get, func(on, _ bool) { a.applyCLI(on) })
}

func (a *app) sidebar() {
	filtered := ui.NewMemoFunc(func() []vault.Meta {
		q := strings.ToLower(strings.TrimSpace(a.search.Get()))
		all := a.entries.Get()
		if q == "" {
			return all
		}
		out := make([]vault.Meta, 0, len(all))
		for _, m := range all {
			if strings.Contains(strings.ToLower(m.Name+" "+m.Note), q) {
				out = append(out, m)
			}
		}
		return out
	}, slices.Equal)
	count := ui.NewMemo(func() int { return len(a.entries.Get()) })

	ui.Column().Style(sidebarLook).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("密钥").Style(s.FontWeight(s.Bold))
			ui.Badge(func() string { return fmt.Sprintf("%d", count.Get()) })
			ui.Spacer()
		})
		ui.TextInput(a.search).Placeholder("搜索名称或备注").Label("搜索").Style(s.Width(s.Fill))
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(2)).Children(func() {
			ui.For(filtered, func(m vault.Meta) string { return m.Name }, func(m vault.Meta) {
				a.keyRow(m)
			})
			ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
				ui.Text("还没有密钥").Style(s.Padding(8), small)
			})
		})
		ui.PrimaryButton("＋ 新建密钥").Style(s.Width(s.Fill)).OnClick(a.newEntry)
	})
}

func (a *app) keyRow(m vault.Meta) {
	sub := m.Note
	if sub == "" {
		sub = m.Updated.Local().Format("2006-01-02 15:04")
	}
	ui.Row().
		Style(keyRowLook, s.When(func() bool { return a.selected.Get() == m.Name }, keyRowSelected)).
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
	a.selected.Set("")
	a.search.Set("")
	a.name.Set("")
	a.value.Set("")
	a.note.Set("")
	a.reveal.Set(false)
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
		return
	}
	a.entries.Set(a.vault.List())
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
		if err := a.vault.Put(name, a.value.Peek(), strings.TrimSpace(a.note.Peek())); err != nil {
			a.errMsg.Set(userError(err))
			return
		}
	} else {
		old := a.selected.Peek()
		if old == "" {
			a.errMsg.Set("没有选中的密钥。")
			return
		}
		if err := a.vault.Update(old, name, a.value.Peek(), strings.TrimSpace(a.note.Peek())); err != nil {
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
