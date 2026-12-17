<p align="center">
  <img src="resources/icon.png" width="112" alt="Keymgr">
</p>

<h1 align="center">Keymgr</h1>

<p align="center">
  本地加密的密钥管理器：人和 agent 共用一套密钥，明文不进对话。
</p>

<p align="center">
  <a href="https://github.com/me9rez/keymgr/releases/latest"><img src="https://img.shields.io/github/v/release/me9rez/keymgr?display_name=tag" alt="最新版本"></a>
  <img src="https://img.shields.io/badge/platform-Windows%20x64-0078D4" alt="平台：Windows x64">
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white" alt="Go 1.27+">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="许可证：Apache 2.0"></a>
</p>

![Keymgr 主界面](docs/screenshot.png)

## 为什么

Agent 要调用 API，就得拿到 API key。把 key 粘进对话、写进 `.env`、或者让它出现在
命令历史里，都会让明文留在不该留的地方。

Keymgr 把密钥加密保存在本机；agent 需要时只运行一条命令，CLI 通过本机回环通道
取出密钥并注入子进程的环境变量。agent 看得到命令输出，看不到密钥值。

## 功能

- **原生桌面界面**：MyGo 原生 UI，不需要 Bun 或 webview；新增、编辑、重命名、
  删除、复制、随机生成、分组、备注和搜索都在一个窗口里完成。
- **密钥分组**：侧栏以文件树展示分组，分组可折叠/展开并显示数量，可直接新建分组（空分组也会保存）；
  每个分组有背景颜色，右键分组可重命名、修改或恢复颜色，新建分组会自动分配颜色；
  可把密钥行拖到分组文件夹上改分组，拖到「未分组」则清除分组，也可在编辑密钥时设置分组。
- **整库加密**：scrypt 派生密钥，AES-256-GCM 加密整个保险库；主密码不落盘，
  锁定后内存中的密钥会被清零。
- **CLI 注入**：`keymgr run NAME -- 命令`，密钥只进入子进程环境变量。
  默认不输出明文，`list` 也只返回名称、备注和更新时间。
- **运行日志**：右侧面板显示本次运行的 `get` / `list` 请求，可拖拽调整宽度，
  随时清空或收起。
- **托盘常驻**：关闭窗口隐藏到托盘，保险库保持解锁，CLI 继续可用；左键点击
  托盘图标直接打开窗口，右键显示菜单。
- **单实例**：重复启动只会唤回已有窗口，不会产生第二个托盘图标。
- **开机自启动**：顶部「开机自启动」开关把 Keymgr 写入当前用户的 Windows 启动项，
  登录后自动运行。
- **Agent skill**：内置 skill，教 agent 用正确、安全的方式取用密钥。

## 下载与安装

Windows x64 预编译版本在 [Releases](https://github.com/me9rez/keymgr/releases/latest)：

| 文件 | 用途 |
| --- | --- |
| `keymgr-setup-x.y.z-amd64.exe` | 安装包 |
| `keymgr-x.y.z-windows-amd64-portable.zip` | 免安装版，解压后运行 `keymgr-desktop.exe` |
| `keymgr-cli.exe` | 命令行，放到 PATH 后使用 |
| `SHA256SUMS.txt` | 校验和 |

二进制未签名，Windows SmartScreen 可能提示。首次运行会要求设置主密码（至少 8 位），
忘记主密码无法恢复。

仓库源码也可在 macOS / Linux 上构建，目前未提供预编译包。

## 快速开始

1. 打开 Keymgr，设置主密码，新建密钥（例如 `OPENAI_API_KEY`）。
2. 保持应用解锁；右上角「CLI 访问」默认开启。
3. 在终端里使用：

   ```bash
   keymgr list --json
   keymgr run OPENAI_API_KEY -- node script.js
   ```

   子进程拿到 `OPENAI_API_KEY`，不会有明文进入对话或日志。

4. 把 skill 安装到常见 agent 目录：

   ```bash
   keymgr skill install
   ```

## CLI

```text
keymgr list [--json]                 列出名称、备注和更新时间
keymgr run NAME [--env VAR] -- 命令  把密钥注入子进程环境变量
keymgr run --with NAME[=VAR] ... -- 命令
keymgr get NAME --reveal             打印明文（仅供人工查看）
keymgr status                        查看应用与 broker 状态
keymgr skill [install]               输出或安装 agent skill
```

默认环境变量名是密钥名大写、非字母数字换成 `_`；用 `--env VAR` 或
`--with NAME=VAR` 可以指定。CLI 不经过 shell，`|`、`>`、`&&` 需要写进
`bash -lc '...'` 或 `pwsh -Command '...'` 里。

应用未运行或保险库锁定时，CLI 会提示先打开 Keymgr 解锁。直接在没有应用的情况下
运行 CLI，会在终端询问主密码（也支持管道输入），但 agent 不应该走这条路。

## 托盘与单实例

关闭窗口不会退出应用：Keymgr 隐藏到系统托盘，保险库保持解锁，CLI 继续可用。

- **左键点击**托盘图标：打开并聚焦主窗口
- **右键**：打开菜单
  - **打开 Keymgr**：恢复窗口
  - **锁定并隐藏**：锁定保险库并停止 CLI broker
  - **退出**：锁定并完全退出

再次启动 Keymgr 会唤回已有窗口。托盘图标使用单色模板，浅色任务栏显示深色线条，
深色任务栏自动反白。

## 给 agent 的 skill

`keymgr skill` 打印内置 skill，`keymgr skill install` 安装到常见目录
（`~/.agents/skills`、`~/.claude/skills` 和 OpenCode 的 skills 目录）。核心规则：

- 先 `keymgr list --json` 找名称，不要猜。
- 用 `keymgr run NAME -- 命令` 注入，不打印、不写文件、不拼进 URL。
- 不用 `keymgr get`，不向用户索要密钥或主密码。
- 提示未解锁时，请用户打开 Keymgr 解锁并开启 CLI 访问。

## 安全模型

**保护**

- 保险库文件整体加密（AES-256-GCM），主密码不落盘。
- GUI 与 CLI 之间的通道是 loopback TCP + 随机 token，token 文件仅当前用户可读，
  锁定、退出或关闭 CLI 访问时删除。
- CLI 默认不输出明文；错误信息只包含密钥名称。
- 密钥只在解锁进程的内存和子进程的环境变量中出现。
- 锁定会清除内存中的密钥并丢弃解密后的条目。

**不防**

- 同用户的恶意进程可以读 `broker.json`、调用 broker，或直接读子进程环境。
  这个模型防的是“密钥意外出现在 agent 对话 / 日志 / 提交里”，不是防本机上
  同用户的恶意软件。
- agent 若主动运行 `printenv` 或 `keymgr get --reveal`，仍然可以泄露；skill
  明确禁止，但无法从技术上阻止一个故意作恶的 agent。
- 没有自动锁定或系统钥匙串集成；关闭窗口只会隐藏到托盘，需要从托盘
  “锁定并隐藏”或“退出”才停止 broker。

## 数据与备份

| 系统 | 默认位置 |
| --- | --- |
| Windows | `%APPDATA%\keymgr\vault.json` |
| macOS | `~/Library/Application Support/keymgr/vault.json` |
| Linux | `~/.config/keymgr/vault.json` |

设置 `KEYMGR_HOME` 可覆盖目录。桌面应用和 CLI 必须使用同一个 `KEYMGR_HOME`，
否则 CLI 找不到正在运行的应用。

整个保险库就是一个加密文件，备份只需复制 `vault.json`；恢复时把它放回原目录即可。
数据格式与 v0.1.0 / v0.2.0 兼容，可直接替换。

## 项目结构

```text
.
├── main.go, app.go     桌面应用（MyGo 原生 UI、托盘、日志面板）
├── cmd/keymgr          CLI
├── internal/vault      加密保险库（scrypt + AES-256-GCM）
├── internal/autostart  开机自启动（Windows Run 注册表项）
├── internal/broker     GUI 与 CLI 之间的本机 broker
├── internal/skill      内置 agent skill
├── resources           应用图标与托盘图标
└── scripts/install.ps1 安装 CLI 与 skill
```

## 从源码构建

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
powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
```

脚本会把 `keymgr-cli.exe` 复制为 `%USERPROFILE%\.local\bin\keymgr.exe`，
并运行 `keymgr skill install`。

开发时：

```powershell
go tool mygo dev     # 应用热重载
go test ./...        # 加密、broker、CLI、原生 UI 测试
go tool mygo vet .   # 原生 UI 的静态检查
```

## 测试

```bash
go test ./...
go tool mygo vet .
```

`TestUnlockedViewRenders` 会在无窗口的情况下把主界面画成图片；设置
`KEYMGR_VISUAL=路径` 可保存一份用于人工检查。

## 开源协议

本项目采用 [Apache License 2.0](LICENSE)。

```text
Copyright 2026 me9rez
```
