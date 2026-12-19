//go:build windows

package collector

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/portknife/portknife/internal/model"
)

var (
	modIphlpapi             = syscall.NewLazyDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIphlpapi.NewProc("GetExtendedTcpTable")
	procGetExtendedUdpTable = modIphlpapi.NewProc("GetExtendedUdpTable")

	modRstrtmgr             = syscall.NewLazyDLL("rstrtmgr.dll")
	procRmStartSession      = modRstrtmgr.NewProc("RmStartSession")
	procRmEndSession        = modRstrtmgr.NewProc("RmEndSession")
	procRmRegisterResources = modRstrtmgr.NewProc("RmRegisterResources")
	procRmGetList           = modRstrtmgr.NewProc("RmGetList")
)

const (
	afInet                    = 2
	tcpTableOwnerPIDAll       = 5
	udpTableOwnerPID          = 1
	mibTCPStateListen         = 2
	mibTCPStateEstab          = 5
	errorInsufficientBuffer   = 122
	errorMoreData             = 234
	cchRmMaxAppName           = 255
	cchRmMaxSvcName           = 63
	cchRmSessionKey           = 32
	rmMaxSessionKeyBufferSize = cchRmSessionKey + 1
)

type mibTCPRowOwnerPID struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPID  uint32
}

type mibUDPRowOwnerPID struct {
	LocalAddr uint32
	LocalPort uint32
	OwningPID uint32
}

type rmUniqueProcess struct {
	DwProcessId      uint32
	ProcessStartTime syscall.Filetime
}

type rmProcessInfo struct {
	Process          rmUniqueProcess
	StrAppName       [cchRmMaxAppName + 1]uint16
	StrServiceShort  [cchRmMaxSvcName + 1]uint16
	ApplicationType  uint32
	AppStatus        uint32
	TSSessionId      uint32
	BRestartable     int32
}

type windowsCollector struct{}

func newPlatformCollector() Collector {
	return &windowsCollector{}
}

func (w *windowsCollector) Snapshot(ctx context.Context) (*model.Snapshot, error) {
	return buildSnapshot(ctx, w)
}

func (w *windowsCollector) ListSockets(ctx context.Context) ([]RawSocket, error) {
	procs, _ := w.ListProcesses(ctx)
	var sockets []RawSocket

	for _, row := range getTCPTable() {
		if row.State != mibTCPStateListen {
			continue
		}
		port := ntohs(row.LocalPort)
		ip := ipv4FromUint32(row.LocalAddr)
		pid := int(row.OwningPID)
		p := procs[pid]
		sockets = append(sockets, RawSocket{
			Protocol: "tcp",
			Address:  ip,
			Port:     port,
			State:    "LISTEN",
			PID:      pid,
			Name:     p.Name,
			User:     p.User,
		})
	}

	for _, row := range getUDPTable() {
		port := ntohs(row.LocalPort)
		ip := ipv4FromUint32(row.LocalAddr)
		pid := int(row.OwningPID)
		p := procs[pid]
		sockets = append(sockets, RawSocket{
			Protocol: "udp",
			Address:  ip,
			Port:     port,
			State:    "OPEN",
			PID:      pid,
			Name:     p.Name,
			User:     p.User,
		})
	}

	return sockets, nil
}

func (w *windowsCollector) ListConnections(ctx context.Context) ([]RawConnection, error) {
	var conns []RawConnection
	for _, row := range getTCPTable() {
		if row.State != mibTCPStateEstab {
			continue
		}
		rport := ntohs(row.RemotePort)
		if rport <= 0 || row.OwningPID == 0 {
			continue
		}
		conns = append(conns, RawConnection{
			PID:        int(row.OwningPID),
			RemoteIP:   ipv4FromUint32(row.RemoteAddr),
			RemotePort: rport,
		})
	}
	return conns, nil
}

func (w *windowsCollector) ListProcesses(ctx context.Context) (map[int]model.ProcessInfo, error) {
	procs := make(map[int]model.ProcessInfo)
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	// Use PowerShell CIM query for rich process metadata (command line, parent PID, working set).
	psScript := `Get-CimInstance Win32_Process | Select-Object ProcessId,ParentProcessId,Name,CommandLine,WorkingSetSize,CreationDate | ConvertTo-Json -Compress`
	cmd := exec.CommandContext(pctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", psScript)
	out, err := cmd.Output()
	if err != nil {
		return procs, nil
	}

	var rows []struct {
		ProcessId       int    `json:"ProcessId"`
		ParentProcessId int    `json:"ParentProcessId"`
		Name            string `json:"Name"`
		CommandLine     string `json:"CommandLine"`
		WorkingSetSize  int64  `json:"WorkingSetSize"`
	}
	trimmed := strings.TrimSpace(string(out))
	if strings.HasPrefix(trimmed, "{") {
		trimmed = "[" + trimmed + "]"
	}
	if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
		return procs, nil
	}
	for _, r := range rows {
		cmdLine := r.CommandLine
		if cmdLine == "" {
			cmdLine = r.Name
		}
		procs[r.ProcessId] = model.ProcessInfo{
			PID:      r.ProcessId,
			PPID:     r.ParentProcessId,
			Name:     r.Name,
			Command:  cmdLine,
			MemoryMB: float64(r.WorkingSetSize) / (1024 * 1024),
		}
	}
	return procs, nil
}

func (w *windowsCollector) GetProcessCWD(ctx context.Context, pid int) string {
	return ""
}

func (w *windowsCollector) FindLocks(ctx context.Context, targetPath string) (*model.LockResponse, error) {
	absPath, err := filepath.Abs(targetPath)
	if err != nil {
		absPath = targetPath
	}
	info, statErr := os.Stat(absPath)
	resp := &model.LockResponse{
		Path:    absPath,
		Exists:  statErr == nil,
		IsDir:   statErr == nil && info.IsDir(),
		Holders: []model.LockHolder{},
	}
	if !resp.Exists || resp.IsDir {
		return resp, nil
	}

	// Windows Restart Manager API (rstrtmgr.dll)
	var session uint32
	var sessionKey [rmMaxSessionKeyBufferSize]uint16
	r1, _, _ := procRmStartSession.Call(
		uintptr(unsafe.Pointer(&session)),
		0,
		uintptr(unsafe.Pointer(&sessionKey[0])),
	)
	if r1 != 0 {
		return resp, nil
	}
	defer procRmEndSession.Call(uintptr(session))

	pathPtr, err := syscall.UTF16PtrFromString(absPath)
	if err != nil {
		return resp, nil
	}
	files := []*uint16{pathPtr}
	r1, _, _ = procRmRegisterResources.Call(
		uintptr(session),
		1,
		uintptr(unsafe.Pointer(&files[0])),
		0, 0, 0, 0,
	)
	if r1 != 0 {
		return resp, nil
	}

	var needed uint32
	var count uint32
	var reason uint32
	r1, _, _ = procRmGetList.Call(
		uintptr(session),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&count)),
		0,
		uintptr(unsafe.Pointer(&reason)),
	)
	if r1 != errorMoreData || needed == 0 {
		return resp, nil
	}

	buf := make([]rmProcessInfo, needed)
	count = needed
	r1, _, _ = procRmGetList.Call(
		uintptr(session),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&reason)),
	)
	if r1 != 0 {
		return resp, nil
	}

	procs, _ := w.ListProcesses(ctx)
	for i := uint32(0); i < count; i++ {
		pid := int(buf[i].Process.DwProcessId)
		appName := syscall.UTF16ToString(buf[i].StrAppName[:])
		p := procs[pid]
		if appName == "" {
			appName = p.Name
		}
		resp.Holders = append(resp.Holders, model.LockHolder{
			PID:      pid,
			Name:     appName,
			Command:  p.Command,
			User:     p.User,
			FD:       "handle",
			Mode:     "locked",
			FilePath: absPath,
			Ancestry: BuildAncestry(pid, procs),
		})
	}
	return resp, nil
}

func getTCPTable() []mibTCPRowOwnerPID {
	var size uint32
	procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPIDAll, 0)
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)
	r1, _, _ := procGetExtendedTcpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		afInet,
		tcpTableOwnerPIDAll,
		0,
	)
	if r1 == errorInsufficientBuffer {
		buf = make([]byte, size)
		r1, _, _ = procGetExtendedTcpTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			0,
			afInet,
			tcpTableOwnerPIDAll,
			0,
		)
	}
	if r1 != 0 || len(buf) < 4 {
		return nil
	}
	count := binary.LittleEndian.Uint32(buf[:4])
	rowSize := int(unsafe.Sizeof(mibTCPRowOwnerPID{}))
	if len(buf) < 4+int(count)*rowSize {
		return nil
	}
	rows := make([]mibTCPRowOwnerPID, 0, count)
	for i := 0; i < int(count); i++ {
		off := 4 + i*rowSize
		row := *(*mibTCPRowOwnerPID)(unsafe.Pointer(&buf[off]))
		rows = append(rows, row)
	}
	return rows
}

func getUDPTable() []mibUDPRowOwnerPID {
	var size uint32
	procGetExtendedUdpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, afInet, udpTableOwnerPID, 0)
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)
	r1, _, _ := procGetExtendedUdpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		afInet,
		udpTableOwnerPID,
		0,
	)
	if r1 != 0 || len(buf) < 4 {
		return nil
	}
	count := binary.LittleEndian.Uint32(buf[:4])
	rowSize := int(unsafe.Sizeof(mibUDPRowOwnerPID{}))
	if len(buf) < 4+int(count)*rowSize {
		return nil
	}
	rows := make([]mibUDPRowOwnerPID, 0, count)
	for i := 0; i < int(count); i++ {
		off := 4 + i*rowSize
		row := *(*mibUDPRowOwnerPID)(unsafe.Pointer(&buf[off]))
		rows = append(rows, row)
	}
	return rows
}

func ntohs(v uint32) int {
	return int(((v & 0xFF) << 8) | ((v >> 8) & 0xFF))
}

func ipv4FromUint32(v uint32) string {
	return net.IPv4(byte(v), byte(v>>8), byte(v>>16), byte(v>>24)).String()
}
