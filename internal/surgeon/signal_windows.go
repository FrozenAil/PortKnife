//go:build windows

package surgeon

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	processQueryLimitedInfo = 0x1000
	stillActive             = 259
)

var (
	modKernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetExitCodeProcess    = modKernel32.NewProc("GetExitCodeProcess")
)

func sendGracefulKill(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

func sendForceKill(pid int) error {
	return sendGracefulKill(pid)
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	r1, _, _ := procGetExitCodeProcess.Call(uintptr(h), uintptr(unsafe.Pointer(&code)))
	if r1 == 0 {
		return false
	}
	return code == stillActive
}
