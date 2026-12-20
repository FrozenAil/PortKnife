<div align="center">

# PortKnife

**Cross-platform surgical workbench for local ports, causal process provenance, file locks, and orphan processes.**

Single-binary CLI + embedded real-time local Web topology console — **macOS · Linux · Windows**, zero runtime dependencies, 100% offline.

[English](README.md) · [简体中文](README.zh-CN.md)

</div>

---

## Why PortKnife?

Most port killers are thin wrappers around `lsof + kill -9`. They tell you *which PID* owns `:3000`, but not **who spawned it**, **which Git branch it belongs to**, **what database it is talking to**, or **which zombie process is locking your `.git/index.lock` or `node_modules`**.

**PortKnife** is a deterministic, zero-AI-dependency single binary that turns local machine debugging into precision surgery:

1. **Causal Provenance Graph ("Who spawned this?")** — Traces every listening port up its full ancestry chain (`launchd / systemd` → `Cursor / VS Code / tmux / Docker Compose` → `zsh` → `pnpm` → `node`), automatically binding the **Git repository root, active branch, dirty state, CWD, uptime, and connected local services (PostgreSQL / Redis / MySQL / MongoDB)**.
2. **Cross-Platform File & Directory Lock Surgeon** — Pass any file or folder path (`.git/index.lock`, `node_modules`, locked SQLite DBs, busy mount points) to pinpoint every process holding a handle and release it cleanly.
3. **Orphan & Ghost Process Sweep** — Detects detached test runners and background zombies (`vitest`, `jest`, `pytest`, `gradle`, headless Chrome, orphaned sub-processes) leaking RAM after their parent terminal exited, with graceful escalation (`SIGTERM` → tree cleanup → `SIGKILL`) and **Free & Restart**.
4. **Embedded Real-Time Topology Web UI (`portknife ui`)** — A zero-build, precision DevTools dashboard embedded directly inside the single binary (`embed.FS` + SSE), featuring an interactive SVG causal topology graph, sortable port surgery table, file lock surgeon, and orphan sweeper.

---

## Comparison

| Capability | `portr` / `port-killer` | `portman` / `portpilot` | **PortKnife** |
| :--- | :---: | :---: | :---: |
| Cross-platform (macOS + Linux + Windows) | Partial | Partial | **First-class native collectors** |
| Full Causal Ancestry Chain (IDE / Shell / Docker) | No | Partial | **Yes (with Git repo & branch)** |
| File & Directory Lock Surgeon | No | No | **Yes (macOS/Linux + Win Restart Manager)** |
| Orphan Test Runner / Zombie Sweep | No | No | **Yes (with RAM reclaim report)** |
| Free Port & Re-launch Original Command | No | No | **Yes (`portknife restart`)** |
| Embedded Real-Time Causal Topology Web UI | No | No | **Yes (`portknife ui`, zero-build, offline)** |
| Single Binary / Zero Runtime Dependencies | Varies | Varies | **Yes (Go `CGO_ENABLED=0` + `embed.FS`)** |

---

## Quick Start

### Build from Source (Go 1.24+)

```bash
git clone https://github.com/FrozenAil/PortKnife.git
cd portknife
go build -o portknife ./cmd/portknife
```

### CLI Usage

```bash
# List all listening ports with causal origin, Git repo/branch, memory & uptime
portknife ls
portknife ls --port 3000
portknife ls --q node --json

# Trace "Who spawned this?" — full ancestry chain, Git context & DB connections
portknife why 3000

# Find and optionally unlock processes holding a file or directory
portknife lock ./.git/index.lock
portknife lock ./node_modules --unlock

# Detect & sweep detached orphan test runners / zombie processes
portknife sweep --dry-run
portknife sweep --all

# Gracefully terminate a process or its full tree (protected system PIDs are guarded)
portknife kill 3000 --tree

# Free a port and re-launch the original command in its original CWD
portknife restart 3000

# Launch the embedded real-time Web topology workbench (default http://127.0.0.1:7777)
portknife ui
portknife ui --port 8080 --no-open
```

---

## Platform Support Matrix

| OS | Network & Process Collector | File Lock Detection | Cross-Compile Status |
| :--- | :--- | :--- | :--- |
| **macOS** (`arm64` / `amd64`) | Native `lsof` + `ps` + ancestry & Git enrichment | `lsof` path/dir handle scan | Verified on real macOS `arm64` |
| **Linux** (`amd64` / `arm64`) | Pure Go `/proc/net/{tcp,tcp6,udp}` + `/proc/<pid>/*` | `/proc/<pid>/fd` symlink scan | `CGO_ENABLED=0` clean build |
| **Windows** (`amd64` / `arm64`) | `iphlpapi.dll` (`GetExtendedTcpTable`) + CIM/process metadata | `rstrtmgr.dll` (Restart Manager API) | `CGO_ENABLED=0` clean build |

---

## Architecture

```
portknife (single binary)
├── cmd/portknife/           CLI entrypoint
├── internal/
│   ├── collector/           OS-specific collectors (_darwin.go, _linux.go, _windows.go) + Git/Docker/Graph enrichment
│   ├── surgeon/             Graceful SIGTERM->tree->SIGKILL, protected PID guard, Restart & Orphan Sweep
│   ├── server/              Local HTTP + SSE (/api/snapshot, /api/events, /api/locks, /api/kill, /api/restart, /api/sweep)
│   ├── cli/                 Zero-dependency colored terminal tables & causal tree renderer
│   └── model/               Shared API & graph types
└── web/
    ├── embed.go             go:embed static/*
    └── static/              Zero-build native HTML/CSS/ES6 + SVG Causal Topology Console
```

See [docs/API_CONTRACT.md](docs/API_CONTRACT.md) for the local HTTP/SSE schema and [DECISIONS.md](DECISIONS.md) for architectural decision records.

## License

[MIT](LICENSE)
