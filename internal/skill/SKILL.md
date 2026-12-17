---
name: keymgr
description: 从本机 Keymgr 加密密钥库取用 API key、token、密码等凭据，并把它们注入子进程，避免明文进入对话。当任务需要密钥、用户说“用 keymgr 里的密钥”或“带上 key 跑一下”时使用。
---

# Keymgr

Keymgr 是一个桌面应用：用户的密钥保存在本机加密保险库中（AES-256-GCM，用主密码解锁）。
`keymgr` CLI 可以把某把密钥放进子进程的环境变量，程序自己读取即可。

**密钥明文绝不能出现在你的回复、工具参数、文件、URL、提交或测试数据里。**
请用 `keymgr run`，让程序从环境变量里读。

## 1. 先查名称

```bash
keymgr status           # 应用是否已解锁、CLI 是否可用
keymgr list --json      # [{"name":"OPENAI_API_KEY","group":"...","note":"...","updated":"..."}]
```

`name` 就是用户给密钥起的名字。列表里没有、或名称有歧义时，先问用户用哪一把；不要猜，也不要向用户索要密钥值。

## 2. 注入后运行命令

```bash
keymgr run OPENAI_API_KEY -- node script.js
keymgr run OPENAI_API_KEY -- python -m pytest
keymgr run DATABASE_URL --env DB_URL -- ./migrate
```

- 默认环境变量名是密钥名大写、所有非字母数字字符换成 `_`
  （`openai-prod` → `OPENAI_PROD`）。
- `--env VAR` 可显式指定变量名。
- `--` 之后是命令和参数。Keymgr 不经过 shell，所以 `|`、`>`、`&&`、`$VAR`
  这类语法要交给显式启动的 shell，例如 `-- bash -lc '...'` 或
  `-- pwsh -NoProfile -Command '...'`。
- 子进程继承 stdin/stdout/stderr；`keymgr run` 的退出码就是命令的退出码。

## 3. 一次注入多把密钥

```bash
keymgr run --with OPENAI_API_KEY --with OPENAI_ORG_ID -- node app.js
keymgr run --with GITHUB_TOKEN=GH_TOKEN --with AWS_REGION=AWS_DEFAULT_REGION -- ./deploy
```

`--with NAME` 自动推导变量名，`--with NAME=VAR` 指定变量名。

## 4. 绝不泄露密钥值

不要执行以下操作：

- `keymgr get NAME`（它会打印明文；加 `--reveal` 也仅限用户本人手动查看）
- `echo "$VAR"`、`printenv`、`env`、`set`、`Get-ChildItem Env:`
- 把值写进文件、URL、查询参数、提交、日志或对话
- 把值直接写进命令行（会出现在进程列表和 shell 历史里）

如果某个工具只接受命令行参数，用 shell 间接传递，不要回显：

```bash
keymgr run STRIPE_KEY -- sh -c 'tool --api-key "$STRIPE_KEY"'
```

优先选择能直接读环境变量的配置方式。

## 5. 保险库未解锁时

`keymgr run` 会报：`keymgr app is not running or is locked`。
此时请用户从系统托盘打开 Keymgr（关闭窗口只会隐藏到托盘），解锁，
并确认右上角 **CLI 访问** 已开启。

绝不要要求用户把密钥或主密码粘贴到对话里。CLI 没安装时，请用户先构建/安装，不要自己去翻保险库文件。

## 6. 新增或修改密钥

只能由用户在 Keymgr 窗口里操作。不要直接编辑 `vault.json`：它是加密的，
应用是唯一受支持的写入方。
