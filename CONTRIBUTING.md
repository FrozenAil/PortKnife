# Contributing to PortKnife

Thank you for your interest in contributing to **PortKnife**!

## Development Setup

1. Install **Go 1.24+**.
2. Clone the repository:
   ```bash
   git clone https://github.com/portknife/portknife.git
   cd portknife
   ```
3. Run tests:
   ```bash
   go test -v ./...
   ```
4. Build and run locally:
   ```bash
   go build -o portknife ./cmd/portknife
   ./portknife ls
   ./portknife ui
   ```

## Cross-Platform Guidelines

PortKnife treats **macOS, Linux, and Windows** as first-class citizens:

- Keep OS-specific system calls isolated behind Go build tags (`_darwin.go`, `_linux.go`, `_windows.go`) inside `internal/collector/` and `internal/surgeon/`.
- Always verify cross-compilation before opening a PR:
  ```bash
  CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build ./...
  CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build ./...
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...
  ```
- Keep the embedded Web UI (`web/static/`) zero-build and free of external CDN dependencies so the single binary works 100% offline.

## Pull Request Checklist

- [ ] `go vet ./...` passes with zero warnings
- [ ] `go test -v ./...` passes
- [ ] Cross-compilation for darwin/linux/windows passes
- [ ] Documentation updated (`README.md` / `README.zh-CN.md`) if user-facing behavior changed
