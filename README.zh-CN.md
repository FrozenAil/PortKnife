<div align="center">

# PortKnife

**跨 macOS / Linux / Windows 的本地端口、进程因果溯源、文件占用锁与孤儿进程外科手术台。**

单二进制 CLI + 内嵌实时本地 Web 拓扑控制面板 —— 零外部运行时依赖，100% 本地离线运行。

[English](README.md) · [简体中文](README.zh-CN.md)

</div>

---

## 为什么做 PortKnife？

市面上的端口清理工具大多只是 `lsof + kill -9` 的薄壳：它们只能告诉你 `:3000` 被哪个 PID 占着，却回答不了**「到底是谁拉起了它？」**、**「它属于哪个 Git 仓库和分支？」**、**「它连着哪个本地数据库？」**，更解决不了**删不掉 `node_modules` / `.git/index.lock` 被锁死 / 残留测试进程偷偷吃内存**的日常痛点。

**PortKnife** 是一个纯系统级、零 AI 运行时依赖的单二进制工具，提供四大核心能力：

1. **「谁拉起了它？」因果溯源树（Causal Provenance Graph）** — 自动向上追溯完整祖先链（`launchd / systemd` → `Cursor / VS Code / tmux / Docker Compose` → `zsh` → `pnpm` → `node`），自动绑定**所属 Git 仓库根目录、当前分支、脏状态、工作目录、运行时长以及已连接的本地数据库/Redis**。
2. **跨平台「文件/目录占用锁」外科解除（File Lock Surgeon）** — 输入任意文件或目录路径（如 `.git/index.lock`、`node_modules`、被锁死的 SQLite 文件或繁忙挂载点），秒级揪出持有句柄的进程链并支持安全解绑。
3. **孤儿进程 & 僵尸测试进程一键体检（Orphan Sweep）** — 自动识别脱离父终端仍在后台吃内存的残留进程（`vitest` / `jest` / `pytest` / `gradle` / Headless Chrome 等），支持「优雅终止链（`SIGTERM` → 进程树回收 → `SIGKILL`）」与「释放端口并一键重拉原启动命令」。
4. **内嵌本地实时 Web 拓扑工作台（`portknife ui`）** — 通过 Go `embed.FS` 将零构建纯原生前端直接打进单二进制，基于 SSE 实时推送，提供交互式 SVG 因果拓扑图、高密度端口手术台、文件锁解除面板与孤儿进程体检清理。

---

## 竞品能力对比

| 能力维度 | `portr` / `port-killer` | `portman` / `portpilot` | **PortKnife** |
| :--- | :---: | :---: | :---: |
| 原生跨三端（macOS + Linux + Windows） | 部分支持 | 部分支持 | **三端原生一等公民** |
| 完整因果祖先链（IDE / Shell / Docker） | 不支持 | 部分支持 | **支持（含 Git 仓库与分支）** |
| 文件/目录占用锁外科解除 | 不支持 | 不支持 | **支持（macOS/Linux + Win Restart Manager）** |
| 孤儿测试进程 / 僵尸进程体检与清理 | 不支持 | 不支持 | **支持（含内存回收统计）** |
| 释放端口并一键重拉原启动命令 | 不支持 | 不支持 | **支持（`portknife restart`）** |
| 内嵌实时因果拓扑 Web 控制面板 | 不支持 | 不支持 | **支持（`portknife ui`，零构建离线秒开）** |
| 单二进制 / 零运行时依赖 | 视语言而定 | 视语言而定 | **支持（Go `CGO_ENABLED=0` + `embed.FS`）** |

---

## 快速上手

### 从源码构建（需要 Go 1.24+）

```bash
git clone https://github.com/FrozenAil/PortKnife.git
cd portknife
go build -o portknife ./cmd/portknife
```

### 常用 CLI 命令

```bash
# 列出所有监听端口、因果来源、Git 仓库/分支、内存占用与运行时长
portknife ls
portknife ls --port 3000
portknife ls --q node --json

# 溯源「谁拉起了它？」—— 完整祖先链、Git 上下文与本地 DB/Redis 连接
portknife why 3000

# 排查并可选解除占用指定文件或目录的进程锁
portknife lock ./.git/index.lock
portknife lock ./node_modules --unlock

# 体检并清理脱离父终端的孤儿/僵尸测试进程
portknife sweep --dry-run
portknife sweep --all

# 优雅终止进程或整棵进程树（自动保护系统关键 PID 防误杀）
portknife kill 3000 --tree

# 释放端口并在原工作目录一键重拉原启动命令
portknife restart 3000

# 启动内嵌实时 Web 拓扑工作台（默认 http://127.0.0.1:7777）
portknife ui
portknife ui --port 8080 --no-open
```

---

## 三端平台支持矩阵

| 操作系统 | 网络与进程采集引擎 | 文件锁检测机制 | 交叉编译验证 |
| :--- | :--- | :--- | :--- |
| **macOS** (`arm64` / `amd64`) | 原生 `lsof` + `ps` + 祖先链与 Git/Docker 增强 | `lsof` 路径/目录句柄扫描 | macOS `arm64` 真机实测通过 |
| **Linux** (`amd64` / `arm64`) | 纯 Go `/proc/net/{tcp,tcp6,udp}` + `/proc/<pid>/*` | `/proc/<pid>/fd` 符号链接扫描 | `CGO_ENABLED=0` 零错误通过 |
| **Windows** (`amd64` / `arm64`) | `iphlpapi.dll` (`GetExtendedTcpTable`) + 进程元数据 | `rstrtmgr.dll` (Restart Manager API) | `CGO_ENABLED=0` 零错误通过 |

---

## 架构概览

```
portknife（单二进制）
├── cmd/portknife/           CLI 主入口
├── internal/
│   ├── collector/           三端系统采集层（_darwin.go, _linux.go, _windows.go）+ Git/Docker/拓扑图构建
│   ├── surgeon/             优雅终止链、系统 PID 保护、原命令重拉与孤儿清理
│   ├── server/              本地 HTTP + SSE 服务（/api/snapshot, /api/events, /api/locks 等 7 个端点）
│   ├── cli/                 零依赖彩色终端表格与因果溯源树渲染
│   └── model/               共享数据模型
└── web/
    ├── embed.go             go:embed static/*
    └── static/              零构建纯原生 HTML/CSS/ES6 + SVG 交互式因果拓扑控制面板
```

本地 HTTP/SSE 接口契约见 [docs/API_CONTRACT.md](docs/API_CONTRACT.md)，架构决策记录见 [DECISIONS.md](DECISIONS.md)。

## 开源协议

[MIT](LICENSE)
