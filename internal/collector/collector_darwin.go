//go:build darwin

package collector

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/portknife/portknife/internal/model"
)

type darwinCollector struct{}

func newPlatformCollector() Collector {
	return &darwinCollector{}
}

func (d *darwinCollector) Snapshot(ctx context.Context) (*model.Snapshot, error) {
	return buildSnapshot(ctx, d)
}

func (d *darwinCollector) ListSockets(ctx context.Context) ([]RawSocket, error) {
	sockets, _, err := d.runLsofNetwork(ctx)
	return sockets, err
}

func (d *darwinCollector) ListConnections(ctx context.Context) ([]RawConnection, error) {
	_, conns, err := d.runLsofNetwork(ctx)
	return conns, err
}

func (d *darwinCollector) runLsofNetwork(ctx context.Context) ([]RawSocket, []RawConnection, error) {
	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(lctx, "lsof", "-n", "-P", "-i", "-F", "pcLPnT")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	// lsof returns exit status 1 when no matches or restricted entries; parse whatever stdout exists.
	if stdout.Len() == 0 {
		if err != nil {
			return []RawSocket{}, []RawConnection{}, nil
		}
		return []RawSocket{}, []RawConnection{}, nil
	}

	var sockets []RawSocket
	var conns []RawConnection

	var curPID int
	var curName, curUser, curProto, curAddr, curState string
	flush := func() {
		if curAddr == "" || curProto == "" {
			return
		}
		proto := strings.ToLower(curProto)
		if proto == "tcp" {
			if strings.EqualFold(curState, "LISTEN") {
				ip, port := splitHostPort(curAddr)
				if port > 0 {
					sockets = append(sockets, RawSocket{
						Protocol: "tcp",
						Address:  normalizeAddr(ip),
						Port:     port,
						State:    "LISTEN",
						PID:      curPID,
						Name:     curName,
						User:     curUser,
					})
				}
			} else if strings.EqualFold(curState, "ESTABLISHED") {
				if idx := strings.Index(curAddr, "->"); idx >= 0 {
					remote := curAddr[idx+2:]
					rip, rport := splitHostPort(remote)
					if rport > 0 && curPID > 0 {
						conns = append(conns, RawConnection{
							PID:        curPID,
							RemoteIP:   rip,
							RemotePort: rport,
						})
					}
				}
			}
		} else if proto == "udp" {
			// Skip connected UDP peers for listening list; keep bound sockets.
			if strings.Contains(curAddr, "->") {
				return
			}
			ip, port := splitHostPort(curAddr)
			if port > 0 {
				sockets = append(sockets, RawSocket{
					Protocol: "udp",
					Address:  normalizeAddr(ip),
					Port:     port,
					State:    "OPEN",
					PID:      curPID,
					Name:     curName,
					User:     curUser,
				})
			}
		}
	}

	for _, line := range strings.Split(stdout.String(), "\n") {
		if len(line) < 2 {
			continue
		}
		tag := line[0]
		val := line[1:]
		switch tag {
		case 'p':
			flush()
			curAddr, curProto, curState = "", "", ""
			curPID, _ = strconv.Atoi(val)
			curName, curUser = "", ""
		case 'c':
			curName = val
		case 'L':
			curUser = val
		case 'P':
			curProto = val
		case 'n':
			// New socket descriptor within same process.
			flush()
			curAddr = val
			curState = ""
		case 'T':
			if strings.HasPrefix(val, "ST=") {
				curState = strings.TrimPrefix(val, "ST=")
			}
		}
	}
	flush()
	return sockets, conns, nil
}

func (d *darwinCollector) ListProcesses(ctx context.Context) (map[int]model.ProcessInfo, error) {
	pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	procs := make(map[int]model.ProcessInfo)
	now := time.Now()

	// Call 1: numeric/fixed fields + full args
	cmd := exec.CommandContext(pctx, "ps", "-axo", "pid=,ppid=,pcpu=,rss=,etime=,user=,args=")
	out, err := cmd.Output()
	if err != nil {
		return procs, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 7 {
			continue
		}
		pid, e1 := strconv.Atoi(fields[0])
		ppid, e2 := strconv.Atoi(fields[1])
		if e1 != nil || e2 != nil || pid <= 0 {
			continue
		}
		cpu, _ := strconv.ParseFloat(fields[2], 64)
		rssKB, _ := strconv.ParseFloat(fields[3], 64)
		uptimeSec := parseEtime(fields[4])
		user := fields[5]
		command := strings.Join(fields[6:], " ")
		name := filepath.Base(fields[6])
		startedAt := ""
		if uptimeSec > 0 {
			startedAt = now.Add(-time.Duration(uptimeSec) * time.Second).UTC().Format(time.RFC3339)
		}
		procs[pid] = model.ProcessInfo{
			PID:        pid,
			PPID:       ppid,
			Name:       name,
			Command:    command,
			User:       user,
			CPUPercent: cpu,
			MemoryMB:   rssKB / 1024.0,
			StartedAt:  startedAt,
			UptimeSec:  uptimeSec,
		}
	}

	// Call 2: exact executable comm name where available (handles macOS app bundles nicely).
	commCmd := exec.CommandContext(pctx, "ps", "-axo", "pid=,comm=")
	if commOut, err := commCmd.Output(); err == nil {
		for _, line := range strings.Split(string(commOut), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			sp := strings.IndexAny(line, " \t")
			if sp <= 0 {
				continue
			}
			pid, err := strconv.Atoi(strings.TrimSpace(line[:sp]))
			if err != nil {
				continue
			}
			comm := strings.TrimSpace(line[sp+1:])
			if p, ok := procs[pid]; ok && comm != "" {
				p.Name = filepath.Base(comm)
				procs[pid] = p
			}
		}
	}
	return procs, nil
}

func (d *darwinCollector) GetProcessCWD(ctx context.Context, pid int) string {
	if pid <= 0 {
		return ""
	}
	lctx, cancel := context.WithTimeout(ctx, 1*time.Second)
	defer cancel()
	cmd := exec.CommandContext(lctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "n") && len(line) > 1 {
			return line[1:]
		}
	}
	return ""
}

func (d *darwinCollector) FindLocks(ctx context.Context, targetPath string) (*model.LockResponse, error) {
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
	if !resp.Exists {
		return resp, nil
	}

	lctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	var args []string
	if resp.IsDir {
		args = []string{"-n", "-P", "+D", absPath, "-F", "pcLafn"}
	} else {
		args = []string{"-n", "-P", "-F", "pcLafn", absPath}
	}
	cmd := exec.CommandContext(lctx, "lsof", args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	_ = cmd.Run()

	if stdout.Len() == 0 {
		return resp, nil
	}

	procs, _ := d.ListProcesses(ctx)

	var curPID int
	var curName, curUser, curFD, curAccess, curFile string
	type lockKey struct {
		pid  int
		fd   string
		path string
	}
	seen := make(map[lockKey]bool)

	flush := func() {
		if curPID <= 0 || curFile == "" {
			return
		}
		k := lockKey{pid: curPID, fd: curFD, path: curFile}
		if seen[k] {
			return
		}
		seen[k] = true

		fdLabel := curFD
		mode := "read"
		switch curAccess {
		case "w":
			mode = "write"
			fdLabel = curFD + "w"
		case "u":
			mode = "read-write"
			fdLabel = curFD + "u"
		case "r":
			mode = "read"
			fdLabel = curFD + "r"
		}

		p := procs[curPID]
		name := curName
		if name == "" {
			name = p.Name
		}
		user := curUser
		if user == "" {
			user = p.User
		}
		resp.Holders = append(resp.Holders, model.LockHolder{
			PID:      curPID,
			Name:     name,
			Command:  p.Command,
			User:     user,
			FD:       fdLabel,
			Mode:     mode,
			FilePath: curFile,
			Ancestry: BuildAncestry(curPID, procs),
		})
	}

	for _, line := range strings.Split(stdout.String(), "\n") {
		if len(line) < 2 {
			continue
		}
		tag := line[0]
		val := line[1:]
		switch tag {
		case 'p':
			flush()
			curPID, _ = strconv.Atoi(val)
			curName, curUser, curFD, curAccess, curFile = "", "", "", "", ""
		case 'c':
			curName = val
		case 'L':
			curUser = val
		case 'f':
			flush()
			curFD = val
			curAccess, curFile = "", ""
		case 'a':
			curAccess = val
		case 'n':
			curFile = val
		}
	}
	flush()
	return resp, nil
}

func splitHostPort(addr string) (string, int) {
	idx := strings.LastIndex(addr, ":")
	if idx < 0 {
		return "", 0
	}
	host := strings.Trim(addr[:idx], "[]")
	portStr := addr[idx+1:]
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return "", 0
	}
	return host, port
}

func normalizeAddr(host string) string {
	switch host {
	case "", "*":
		return "0.0.0.0"
	default:
		return host
	}
}

// parseEtime parses ps etime format: [[dd-]hh:]mm:ss
func parseEtime(s string) int64 {
	var days int64
	if idx := strings.Index(s, "-"); idx >= 0 {
		days, _ = strconv.ParseInt(s[:idx], 10, 64)
		s = s[idx+1:]
	}
	parts := strings.Split(s, ":")
	var h, m, sec int64
	switch len(parts) {
	case 3:
		h, _ = strconv.ParseInt(parts[0], 10, 64)
		m, _ = strconv.ParseInt(parts[1], 10, 64)
		sec, _ = strconv.ParseInt(parts[2], 10, 64)
	case 2:
		m, _ = strconv.ParseInt(parts[0], 10, 64)
		sec, _ = strconv.ParseInt(parts[1], 10, 64)
	case 1:
		sec, _ = strconv.ParseInt(parts[0], 10, 64)
	}
	return days*86400 + h*3600 + m*60 + sec
}
