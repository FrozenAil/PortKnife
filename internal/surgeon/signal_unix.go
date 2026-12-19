//go:build !windows

package surgeon

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func sendGracefulKill(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}

func sendForceKill(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		// On Unix, a zombie process (already terminated, awaiting parent Wait())
		// still succeeds kill(pid, 0). Treat zombies as exited.
		out, psErr := exec.Command("ps", "-o", "state=", "-p", strconv.Itoa(pid)).Output()
		if psErr == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "Z") {
			return false
		}
		return true
	}
	// EPERM means the process exists but we don't have permission to signal it.
	return errors.Is(err, syscall.EPERM)
}
