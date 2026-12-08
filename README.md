# Keymgr

本地加密的密钥管理器：原生 MyGo 界面，加上一个给 agent 用的 CLI 和 skill。
密钥只以密文落盘；agent 运行命令时由 CLI 把密钥注入子进程的环境变量，
**不需要、也不应该把明文读进对话**。

![Keymgr 主界面](docs/screenshot.png)

## 它解决什么

- 用户在一个本机窗口里管理密钥（新增、编辑、重命名、删除、复制、随机生成），
  并在日志面板里查看本次运行的 CLI 请求记录。
- agent 需要 API key 时，运行：

  ```bash
  keymgr run OPENAI_API_KEY -- node script.js
  ```

  子进程拿到 `OPENAI_API_KEY`，agent 只看到命令输出，看不到值。
- `keymgr list --json` 只返回名称、备注和更新时间。
- `keymgr get NAME` 默认拒绝输出明文；只有人工查看时加 `--reveal`。

## 组成

| 部分 | 路径 | 作用 |
| --- | --- | --- |
| 桌面应用 | `main.go`, `app.go` | MyGo 原生 UI；解锁后成为 CLI 的本地 broker |
| CLI | `cmd/keymgr` | `list` / `run` / `status` / `get` / `skill` |
| 加密保险库 | `internal/vault` | scrypt 派生密钥，AES-256-GCM 加密整个保险库 |
| 本地 broker | `internal/broker` | 仅监听 127.0.0.1，随机 token，仅提供按名取密钥 |
| Agent skill | `internal/skill/SKILL.md` | 教 agent 正确、安全地使用 CLI |

数据位置：`%APPDATA%\keymgr\vault.json`（Windows）、
`~/Library/Application Support/keymgr/`（macOS）、
`~/.config/keymgr/`（Linux）。设置 `KEYMGR_HOME` 可覆盖。

应用解锁并开启“CLI 访问”时，会在同目录写一个 `broker.json`
（地址 + 随机 token，0600），退出、锁定或关闭开关时删除。

## 构建与安装

需要 Go 1.27+；原生 UI 不需要 Bun 或 webview。

```powershell
# 桌面应用（含 Windows 安装包）
go tool mygo build

# CLI
go build -trimpath -o build\keymgr-cli.exe .\cmd\keymgr
```

把 CLI 放到 PATH 并安装 skill：

```powershell
.\scripts\install.ps1
# 若 PowerShell 执行策略阻止：
# powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
```

脚本会把 `keymgr-cli.exe` 复制为 `%USERPROFILE%\.local\bin\keymgr.exe`，
并运行 `keymgr skill install`（写入 `~/.agents/skills/keymgr`、
`~/.claude/skills/keymgr` 和 OpenCode 的 skills 目录）。

开发时：

```powershell
go tool mygo dev     # 应用热重载
go test ./...        # 加密、broker、CLI、原生 UI 测试
go tool mygo vet .   # 原生 UI 的静态检查
```

## 使用

1. 打开 Keymgr，第一次运行时设置主密码（至少 8 位）。
2. 新建密钥，名称就是 CLI 里的名字，例如 `OPENAI_API_KEY`。
3. 保持应用解锁，“CLI 访问”默认开启；需要时用右上角开关关闭。
4. 回到终端：

   ```bash
   keymgr list --json
   keymgr run OPENAI_API_KEY -- node script.js
   keymgr run DATABASE_URL --env DB_URL -- ./migrate
   keymgr run --with OPENAI_API_KEY --with OPENAI_ORG_ID -- node sync.js
   ```

默认环境变量名是名称大写、非字母数字换成 `_`；`--env VAR` 或
`--with NAME=VAR` 可以指定。CLI 不经过 shell，`|`、`>`、`&&` 要写进
`bash -lc '...'` / `pwsh -Command '...'` 里。

锁定时 CLI 会提示先解锁。若直接在没有应用的情况下运行，CLI 会在终端
询问主密码（管道输入也可），但 agent 不应走这条路。

### 托盘

关闭窗口不会退出应用：Keymgr 会隐藏到系统托盘，保险库保持解锁，
CLI 继续可用。托盘菜单：

- **打开 Keymgr**：恢复窗口
- **锁定并隐藏**：锁定保险库并停止 CLI broker
- **退出**：锁定并完全退出

再次启动 Keymgr 会唤回已有窗口（单实例），不会产生第二个托盘图标。

## 给 agent 的 skill

`keymgr skill` 打印内置的 skill；`keymgr skill install` 安装到常见目录。
核心规则：

- 先 `keymgr list --json` 找名称，不要猜。
- 用 `keymgr run NAME -- 命令` 注入，不打印、不写文件、不拼进 URL。
- 不用 `keymgr get`；不向用户索要密钥或主密码。
- 提示未解锁时，请用户打开 Keymgr 解锁并开启 CLI 访问。

## 安全模型

**保护**

- 保险库文件整体加密（AES-256-GCM）；主密码不落盘。
- GUI 与 CLI 之间的通道是 loopback TCP + 随机 token，token 文件仅当前
  用户可读，锁定即删除。
- CLI 默认不输出明文；错误信息只包含名称。
- 密钥只在解锁进程的内存和子进程的环境变量中出现。

**不防**

- 同用户的恶意进程可以读 `broker.json`、调用 broker，或直接读子进程
  环境。这个模型防的是“密钥意外出现在 agent 对话 / 日志 / 提交里”，
  不是防本机上同用户的恶意软件。
- agent 若主动运行 `printenv` 或 `keymgr get --reveal`，仍可泄露；skill
  明确禁止，但无法从技术上阻止一个故意作恶的 agent。
- 没有自动锁定或系统钥匙串集成；关闭窗口只会隐藏到托盘，需要从托盘
  “锁定并隐藏”或“退出”才停止 broker。

## 测试

```bash
go test ./...
go tool mygo vet .
```

`TestUnlockedViewRenders` 会在无窗口的情况下把主界面画成图片；设置
`KEYMGR_VISUAL=路径` 可保存一份用于人工检查。
