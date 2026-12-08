// Command keymgr is the CLI agents use to run commands with secrets from the
// Keymgr vault. It never prints a value unless asked with get --reveal.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/term"

	"keymgr/internal/broker"
	"keymgr/internal/config"
	"keymgr/internal/skill"
	"keymgr/internal/vault"
)

const version = "0.3.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stdout)
		return 2
	}
	paths, err := config.Resolve()
	if err != nil {
		return fail(stderr, err)
	}
	switch args[0] {
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, "keymgr "+version)
		return 0
	case "status":
		return statusCmd(paths, stdout, stderr)
	case "list", "ls":
		return listCmd(paths, args[1:], stdin, stdout, stderr)
	case "run", "exec":
		return runCmd(paths, args[1:], stdin, stdout, stderr)
	case "get":
		return getCmd(paths, args[1:], stdin, stdout, stderr)
	case "skill":
		return skillCmd(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "keymgr: 未知命令 %q\n\n", args[0])
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `keymgr — 本地加密密钥库的 CLI

用法:
  keymgr list [--json]              列出密钥名称（不显示值）
  keymgr run NAME [--env VAR] -- 命令...
                                    把密钥注入环境变量后运行命令
  keymgr run --with NAME[=VAR] ... -- 命令...
                                    一次注入多个密钥
  keymgr status                     查看保险库与 app 的状态
  keymgr get NAME --reveal          打印明文（仅供人工使用，agent 不要用）
  keymgr skill [install]            输出或安装 agent skill

示例:
  keymgr run OPENAI_API_KEY -- node app.js
  keymgr run DATABASE_URL --env DB_URL -- ./migrate
  keymgr run --with API_TOKEN --with ORG_ID -- node sync.js

需要 Keymgr 桌面应用已解锁并开启“CLI 访问”，或在终端输入主密码。
`)
}

func fail(w io.Writer, err error) int {
	fmt.Fprintln(w, "keymgr:", err)
	return 1
}

// ---------------------------------------------------------------- commands

func statusCmd(paths config.Paths, stdout, stderr io.Writer) int {
	fmt.Fprintln(stdout, "保险库:", paths.Vault)
	if vault.Exists(paths.Vault) {
		fmt.Fprintln(stdout, "状态: 已存在（内容已加密）")
	} else {
		fmt.Fprintln(stdout, "状态: 不存在，请先打开 Keymgr 创建")
	}
	if info, ok := broker.Status(paths.Broker); ok {
		fmt.Fprintf(stdout, "CLI: 运行中 · %s · pid %d\n", info.Addr, info.PID)
	} else {
		fmt.Fprintln(stdout, "CLI: 未运行（打开 Keymgr 并解锁，开启“CLI 访问”）")
	}
	return 0
}

func listCmd(paths config.Paths, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	asJSON := false
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "-h", "--help":
			usage(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "keymgr list: 未知参数 %q\n", a)
			return 2
		}
	}
	src, closeFn, err := openSource(paths, stdin, stderr)
	if err != nil {
		return fail(stderr, err)
	}
	defer closeFn()
	metas, err := src.metas()
	if err != nil {
		return fail(stderr, err)
	}
	if asJSON {
		if metas == nil {
			metas = []vault.Meta{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(metas); err != nil {
			return fail(stderr, err)
		}
		return 0
	}
	if len(metas) == 0 {
		fmt.Fprintln(stdout, "（没有密钥）")
		return 0
	}
	for _, m := range metas {
		line := m.Name
		if m.Note != "" {
			line += "\t" + m.Note
		}
		line += "\t" + m.Updated.Local().Format("2006-01-02 15:04")
		fmt.Fprintln(stdout, line)
	}
	return 0
}

func getCmd(paths config.Paths, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	reveal := false
	var name string
	for _, a := range args {
		switch a {
		case "--reveal":
			reveal = true
		case "-h", "--help":
			usage(stdout)
			return 0
		default:
			if name != "" {
				fmt.Fprintln(stderr, "keymgr get: 只能指定一个名称")
				return 2
			}
			name = a
		}
	}
	if name == "" {
		fmt.Fprintln(stderr, "用法: keymgr get NAME --reveal")
		return 2
	}
	if !reveal {
		fmt.Fprintln(stderr, "keymgr: 拒绝输出明文；请用 `keymgr run NAME -- 命令` 把密钥注入子进程。")
		fmt.Fprintln(stderr, "        人工查看可加 --reveal，但那会把密钥暴露在终端和对话里。")
		return 2
	}
	src, closeFn, err := openSource(paths, stdin, stderr)
	if err != nil {
		return fail(stderr, err)
	}
	defer closeFn()
	value, ok, err := src.secret(name)
	if err != nil {
		return fail(stderr, err)
	}
	if !ok {
		return fail(stderr, fmt.Errorf("找不到密钥 %q", name))
	}
	fmt.Fprintln(stderr, "keymgr: 警告：明文即将输出到终端。")
	fmt.Fprintln(stdout, value)
	return 0
}

func skillCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, skill.Markdown())
		return 0
	}
	if args[0] != "install" {
		fmt.Fprintln(stderr, "用法: keymgr skill [install]")
		return 2
	}
	paths, err := skill.Install()
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintln(stdout, "已安装 keymgr skill:")
	for _, p := range paths {
		fmt.Fprintln(stdout, "  "+p)
	}
	return 0
}

// ---------------------------------------------------------------- run

type binding struct {
	name string
	env  string
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func runCmd(paths config.Paths, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	bindings, command, err := parseRun(args)
	if err != nil {
		fmt.Fprintln(stderr, "keymgr run:", err)
		fmt.Fprintln(stderr, "用法: keymgr run NAME [--env VAR] -- 命令")
		return 2
	}
	src, closeFn, err := openSource(paths, stdin, stderr)
	if err != nil {
		return fail(stderr, err)
	}
	defer closeFn()

	env := os.Environ()
	for _, b := range bindings {
		value, ok, err := src.secret(b.name)
		if err != nil {
			return fail(stderr, err)
		}
		if !ok {
			return fail(stderr, fmt.Errorf("找不到密钥 %q（用 keymgr list 查看名称）", b.name))
		}
		env = setEnv(env, b.env, value)
	}

	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env = env
	cmd.Stdin = os.Stdin
	if f, ok := stdin.(*os.File); ok {
		cmd.Stdin = f
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return fail(stderr, err)
	}
	return 0
}

func parseRun(args []string) ([]binding, []string, error) {
	var out []binding
	var positional string
	envOverride := ""
	hasOverride := false
	commandAt := -1

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			commandAt = i + 1
			i = len(args)
		case a == "--with" || strings.HasPrefix(a, "--with="):
			v, err := flagValue(args, &i, "--with")
			if err != nil {
				return nil, nil, err
			}
			name, ev := splitBinding(v)
			if !envName.MatchString(ev) {
				return nil, nil, fmt.Errorf("无效的环境变量名 %q", ev)
			}
			out = append(out, binding{name: name, env: ev})
		case a == "--env" || strings.HasPrefix(a, "--env="):
			v, err := flagValue(args, &i, "--env")
			if err != nil {
				return nil, nil, err
			}
			envOverride = v
			hasOverride = true
		case strings.HasPrefix(a, "-"):
			return nil, nil, fmt.Errorf("未知参数 %q", a)
		default:
			if positional != "" {
				return nil, nil, fmt.Errorf("多余的参数 %q；命令要放在 -- 之后", a)
			}
			positional = a
		}
	}
	if commandAt < 0 || commandAt >= len(args) {
		return nil, nil, errors.New("缺少 -- 和要运行的命令")
	}
	command := args[commandAt:]
	if positional != "" {
		name, ev := splitBinding(positional)
		if hasOverride {
			if strings.Contains(positional, "=") {
				return nil, nil, errors.New("NAME 与 --env 只能用一个")
			}
			ev = envOverride
		}
		if !envName.MatchString(ev) {
			return nil, nil, fmt.Errorf("无效的环境变量名 %q", ev)
		}
		out = append([]binding{{name: name, env: ev}}, out...)
	} else if hasOverride {
		return nil, nil, errors.New("--env 需要配合 NAME 使用")
	}
	if len(out) == 0 {
		return nil, nil, errors.New("没有指定密钥")
	}
	return out, command, nil
}

func flagValue(args []string, i *int, name string) (string, error) {
	a := args[*i]
	if strings.HasPrefix(a, name+"=") {
		return strings.TrimPrefix(a, name+"="), nil
	}
	if *i+1 >= len(args) {
		return "", fmt.Errorf("%s 需要一个值", name)
	}
	*i = *i + 1
	return args[*i], nil
}

func splitBinding(v string) (name, env string) {
	if before, after, ok := strings.Cut(v, "="); ok {
		return before, after
	}
	return v, deriveEnv(v)
}

func deriveEnv(name string) string {
	var b strings.Builder
	alnum := false
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r - 32)
			alnum = true
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
			alnum = true
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if !alnum {
		return "SECRET"
	}
	if out[0] >= '0' && out[0] <= '9' {
		out = "K_" + out
	}
	return out
}

func setEnv(env []string, key, value string) []string {
	out := env[:0]
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		if k == key || (runtime.GOOS == "windows" && strings.EqualFold(k, key)) {
			continue
		}
		out = append(out, e)
	}
	return append(out, key+"="+value)
}

// ---------------------------------------------------------------- source

type source interface {
	secret(name string) (string, bool, error)
	metas() ([]vault.Meta, error)
}

type brokerSource struct{ path string }

func (s brokerSource) secret(name string) (string, bool, error) {
	v, err := broker.Get(s.path, name)
	if errors.Is(err, vault.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (s brokerSource) metas() ([]vault.Meta, error) { return broker.List(s.path) }

type vaultSource struct{ v *vault.Vault }

func (s vaultSource) secret(name string) (string, bool, error) {
	v, ok := s.v.Get(name)
	return v, ok, nil
}

func (s vaultSource) metas() ([]vault.Meta, error) { return s.v.List(), nil }

// openSource prefers the running app, and falls back to asking for the
// master password on the terminal.
func openSource(paths config.Paths, stdin io.Reader, stderr io.Writer) (source, func(), error) {
	if _, ok := broker.Status(paths.Broker); ok {
		return brokerSource{path: paths.Broker}, func() {}, nil
	}
	if !vault.Exists(paths.Vault) {
		return nil, nil, errors.New("没有保险库：请先打开 Keymgr 创建")
	}
	pw, err := readPassword("主密码: ", stdin, stderr)
	if err != nil {
		return nil, nil, err
	}
	v, err := vault.Open(paths.Vault, pw)
	if err != nil {
		return nil, nil, err
	}
	return vaultSource{v: v}, v.Lock, nil
}

func readPassword(prompt string, stdin io.Reader, stderr io.Writer) (string, error) {
	fmt.Fprint(stderr, prompt)
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	// A pipe or file: read one line. This keeps tests and scripted
	// automation possible without a terminal.
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return "", fmt.Errorf("读取主密码: %w", err)
	}
	fmt.Fprintln(stderr)
	return strings.TrimRight(line, "\r\n"), nil
}
