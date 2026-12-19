//go:build linux

package collector

import (
	"bufio"
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/portknife/portknife/internal/model"
)

type linuxCollector struct{}

func newPlatformCollector() Collector {
	return &linuxCollector{}
}

func (l *linuxCollector) Snapshot(ctx context.Context) (*model.Snapshot, error) {
	return buildSnapshot(ctx, l)
}

type procSockEntry struct {
	proto      string
	localIP    string
	localPort  int
	remoteIP   string
	remotePort int
	state      string
	inode      string
}

func (l *linuxCollector) ListSockets(ctx context.Context) ([]RawSocket, error) {
	entries := readAllProcNet()
	inodeToPID := mapSocketInodes()
	procs, _ := l.ListProcesses(ctx)

	var sockets []RawSocket
	for _, e := range entries {
		isListen := (e.proto == "tcp" && e.state == "0A") || (e.proto == "udp" && e.state == "07" && e.remotePort == 0)
		if !isListen || e.localPort <= 0 {
			continue
		}
		pid := inodeToPID[e.inode]
		p := procs[pid]
		state := "LISTEN"
		if e.proto == "udp" {
			state = "OPEN"
		}
		sockets = append(sockets, RawSocket{
			Protocol: e.proto,
			Address:  e.localIP,
			Port:     e.localPort,
			State:    state,
			PID:      pid,
			Name:     p.Name,
			User:     p.User,
		})
	}
	return sockets, nil
}

func (l *linuxCollector) ListConnections(ctx context.Context) ([]RawConnection, error) {
	entries := readAllProcNet()
	inodeToPID := mapSocketInodes()
	var conns []RawConnection
	for _, e := range entries {
		if e.proto != "tcp" || e.state != "01" || e.remotePort <= 0 {
			continue
		}
		pid := inodeToPID[e.inode]
		if pid <= 0 {
			continue
		}
		conns = append(conns, RawConnection{
			PID:        pid,
			RemoteIP:   e.remoteIP,
			RemotePort: e.remotePort,
		})
	}
	return conns, nil
}

func (l *linuxCollector) ListProcesses(ctx context.Context) (map[int]model.ProcessInfo, error) {
	procs := make(map[int]model.ProcessInfo)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return procs, err
	}
	bootTime := readProcBootTime()
	const clkTck = 100.0
	now := time.Now()
	pageSize := float64(os.Getpagesize())

	for _, de := range entries {
		if !de.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(de.Name())
		if err != nil || pid <= 0 {
			continue
		}
		pDir := filepath.Join("/proc", de.Name())
		statBytes, err := os.ReadFile(filepath.Join(pDir, "stat"))
		if err != nil {
			continue
		}
		statStr := string(statBytes)
		lp := strings.Index(statStr, "(")
		rp := strings.LastIndex(statStr, ")")
		if lp < 0 || rp <= lp {
			continue
		}
		comm := statStr[lp+1 : rp]
		rest := strings.Fields(statStr[rp+2:])
		if len(rest) < 22 {
			continue
		}
		ppid, _ := strconv.Atoi(rest[1])
		utime, _ := strconv.ParseFloat(rest[11], 64)
		stime, _ := strconv.ParseFloat(rest[12], 64)
		starttimeTicks, _ := strconv.ParseFloat(rest[19], 64)
		rssPages, _ := strconv.ParseFloat(rest[21], 64)

		memMB := (rssPages * pageSize) / (1024 * 1024)
		var uptimeSec int64
		var startedAt string
		var cpuPct float64
		if bootTime > 0 {
			startUnix := bootTime + starttimeTicks/clkTck
			startT := time.Unix(int64(startUnix), 0)
			elapsed := now.Sub(startT).Seconds()
			if elapsed > 0 {
				uptimeSec = int64(elapsed)
				cpuPct = ((utime + stime) / clkTck) / elapsed * 100.0
			}
			startedAt = startT.UTC().Format(time.RFC3339)
		}

		cmdlineBytes, _ := os.ReadFile(filepath.Join(pDir, "cmdline"))
		cmdline := strings.TrimSpace(strings.ReplaceAll(string(cmdlineBytes), "\x00", " "))
		if cmdline == "" {
			cmdline = comm
		}
		cwd, _ := os.Readlink(filepath.Join(pDir, "cwd"))
		username := readProcUser(filepath.Join(pDir, "status"))

		procs[pid] = model.ProcessInfo{
			PID:        pid,
			PPID:       ppid,
			Name:       comm,
			Command:    cmdline,
			User:       username,
			CWD:        cwd,
			CPUPercent: cpuPct,
			MemoryMB:   memMB,
			StartedAt:  startedAt,
			UptimeSec:  uptimeSec,
		}
	}
	return procs, nil
}

func (l *linuxCollector) GetProcessCWD(ctx context.Context, pid int) string {
	cwd, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	if err != nil {
		return ""
	}
	return cwd
}

func (l *linuxCollector) FindLocks(ctx context.Context, targetPath string) (*model.LockResponse, error) {
	absPath, err := filepath.Abs(targetPath)
	if err != nil {
		absPath = targetPath
	}
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = resolved
	}
	info, statErr := os.Stat(absPath)
	resp := &model.LockResponse{
		Path:    absPath,
		Exists:  statErr == nil,
		IsDir:   statErr == nil && info.IsDir(),
		Holders: []model.LockHolder{},
	}
	if !resp.Exists {
		return resp, nil
	}

	procs, _ := l.ListProcesses(ctx)
	procEntries, err := os.ReadDir("/proc")
	if err != nil {
		return resp, nil
	}
	prefix := absPath
	if resp.IsDir && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	for _, de := range procEntries {
		if !de.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(de.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join("/proc", de.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			cleanTarget := strings.TrimSuffix(target, " (deleted)")
			match := cleanTarget == absPath || (resp.IsDir && strings.HasPrefix(cleanTarget, prefix))
			if !match {
				continue
			}
			p := procs[pid]
			mode := readProcFDMode(filepath.Join("/proc", de.Name(), "fdinfo", fd.Name()))
			resp.Holders = append(resp.Holders, model.LockHolder{
				PID:      pid,
				Name:     p.Name,
				Command:  p.Command,
				User:     p.User,
				FD:       fd.Name(),
				Mode:     mode,
				FilePath: cleanTarget,
				Ancestry: BuildAncestry(pid, procs),
			})
		}
	}
	return resp, nil
}

func readAllProcNet() []procSockEntry {
	var all []procSockEntry
	files := []struct {
		path  string
		proto string
		ipv6  bool
	}{
		{"/proc/net/tcp", "tcp", false},
		{"/proc/net/tcp6", "tcp", true},
		{"/proc/net/udp", "udp", false},
		{"/proc/net/udp6", "udp", true},
	}
	for _, f := range files {
		all = append(all, parseProcNetFile(f.path, f.proto, f.ipv6)...)
	}
	return all
}

func parseProcNetFile(path, proto string, ipv6 bool) []procSockEntry {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var res []procSockEntry
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}
		lip, lport := parseHexAddr(fields[1], ipv6)
		rip, rport := parseHexAddr(fields[2], ipv6)
		res = append(res, procSockEntry{
			proto:      proto,
			localIP:    lip,
			localPort:  lport,
			remoteIP:   rip,
			remotePort: rport,
			state:      fields[3],
			inode:      fields[9],
		})
	}
	return res
}

func parseHexAddr(s string, ipv6 bool) (string, int) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return "", 0
	}
	port64, err := strconv.ParseInt(parts[1], 16, 32)
	if err != nil {
		return "", 0
	}
	b, err := hex.DecodeString(parts[0])
	if err != nil {
		return "", int(port64)
	}
	if !ipv6 && len(b) == 4 {
		return net.IPv4(b[3], b[2], b[1], b[0]).String(), int(port64)
	}
	if ipv6 && len(b) == 16 {
		// Linux encodes IPv6 in 4 little-endian 32-bit words.
		out := make(net.IP, 16)
		for i := 0; i < 4; i++ {
			out[i*4+0] = b[i*4+3]
			out[i*4+1] = b[i*4+2]
			out[i*4+2] = b[i*4+1]
			out[i*4+3] = b[i*4+0]
		}
		return out.String(), int(port64)
	}
	return "0.0.0.0", int(port64)
}

func mapSocketInodes() map[string]int {
	res := make(map[string]int)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return res
	}
	for _, de := range entries {
		if !de.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(de.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join("/proc", de.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if strings.HasPrefix(link, "socket:[") && strings.HasSuffix(link, "]") {
				inode := strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]")
				res[inode] = pid
			}
		}
	}
	return res
}

func readProcBootTime() float64 {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "btime ") {
			v, _ := strconv.ParseFloat(strings.TrimPrefix(line, "btime "), 64)
			return v
		}
	}
	return 0
}

func readProcUser(statusPath string) string {
	b, err := os.ReadFile(statusPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "Uid:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if u, err := user.LookupId(fields[1]); err == nil {
					return u.Username
				}
				return fields[1]
			}
		}
	}
	return ""
}

func readProcFDMode(fdinfoPath string) string {
	b, err := os.ReadFile(fdinfoPath)
	if err != nil {
		return "read"
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "flags:") {
			flagsStr := strings.TrimSpace(strings.TrimPrefix(line, "flags:"))
			flags, err := strconv.ParseInt(flagsStr, 8, 64)
			if err == nil {
				switch flags & 3 {
				case 1:
					return "write"
				case 2:
					return "read-write"
				default:
					return "read"
				}
			}
		}
	}
	return "read"
}
