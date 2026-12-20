# Architectural Decisions Record (DECISIONS.md)

This document records autonomous architectural and engineering decisions made during the v0.1 build of **PortKnife** for owner review.

## ADR-001: Implementation Language & Binary Distribution — Go 1.24+ Single Binary
- **Decision**: Build PortKnife in Go (`CGO_ENABLED=0` compatible) with `embed.FS` for static Web UI assets.
- **Rationale**:
  - Zero-friction cross-compilation across `darwin/{arm64,amd64}`, `linux/{amd64,arm64}`, and `windows/{amd64,arm64}` without external C cross-toolchains.
  - Native `embed.FS` embeds the local Web UI directly into a single self-contained binary with zero runtime dependencies (no Node.js, no Python, no AI runtime).
  - Fast startup (<20ms for CLI queries) and clean OS-specific build-tag separation (`_darwin.go`, `_linux.go`, `_windows.go`).
- **Alternatives Considered**: Rust (strong systems ergonomics, but Windows/Linux cross-compilation from macOS requires additional linkers/SDKs and slower iteration for v0.1).

## ADR-002: Repository & CLI Naming
- **Decision**: CLI command `portknife`, Go module `github.com/FrozenAil/PortKnife`, local repo `/Users/frozen/Agent/PortKnife`.
- **Owner Review Note**: Before publishing to GitHub, owner may update the module path (`github.com/<owner>/portknife`) and create the remote repo. No external push is performed until owner approves.

## ADR-003: Cross-Platform OS Collector Strategy & Privilege Degradation
- **Decision**: Implement a unified `Collector` interface with OS-specific implementations via Go build tags:
  - **macOS (`darwin`)**: `lsof` + `ps` + `sysctl`/`proc` enrichment for sockets, file locks, CWD, parent chain, and git repo detection. Degrades gracefully when inspecting root-owned processes without `sudo` (marks `restricted: true` instead of failing).
  - **Linux (`linux`)**: Pure Go `/proc` filesystem reader (`/proc/net/tcp`, `/proc/net/tcp6`, `/proc/net/udp`, `/proc/<pid>/fd`, `/proc/<pid>/stat`, `/proc/<pid>/cmdline`, `/proc/<pid>/cwd`) with `ss`/`lsof` fallback where helpful.
  - **Windows (`windows`)**: Native Win32/PowerShell/Restart Manager (`rstrtmgr.dll` `RmStartSession`/`RmRegisterResources`/`RmGetList`) + `GetExtendedTcpTable` via `syscall.NewLazyDLL` so `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build` compiles cleanly from macOS with zero CGo.
- **Rationale**: Guarantees 100% real execution on macOS today and clean, warning-free cross-compilation for Linux and Windows.

## ADR-004: Embedded Web UI Architecture (Zero-Build Frontend)
- **Decision**: Serve a zero-build, self-contained HTML5 + CSS + Vanilla ES6+ + SVG/Canvas interactive topology dashboard from `web/static/` embedded via `go:embed`.
- **Rationale**: Eliminates Node/npm build coupling from `go build`, keeps the single binary tiny, and allows instant loading at `http://127.0.0.1:<port>` via `portknife ui`.
- **Model Attribution**: Designed and crafted by `pi` + Claude Opus (`magpie/agy-tui/claude-opus-5-5`).

## ADR-005: Safe Termination & Surgical Action Policy
- **Decision**:
  - Default termination uses a graceful escalation chain: `SIGTERM` -> wait grace period (default 3s) -> process group/tree check -> `SIGKILL` (only if `--force` or escalation enabled).
  - Protected system PIDs (`PID 0`, `PID 1`, `launchd`, `systemd`, `csrss.exe`, `wininit.exe`) are blocked from accidental termination unless explicitly overridden.
  - "Free & Restart" captures original `cmdline`, `cwd`, and environment hints before terminating, then re-spawns cleanly.
