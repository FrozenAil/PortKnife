package collector

import (
	"context"
	"math"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/portknife/portknife/internal/model"
)

// RawSocket is a platform-neutral listening socket record before enrichment.
type RawSocket struct {
	Protocol string // "tcp" or "udp"
	Address  string
	Port     int
	State    string
	PID      int
	Name     string
	User     string
}

// RawConnection is an established outbound socket connection owned by a PID.
type RawConnection struct {
	PID        int
	RemoteIP   string
	RemotePort int
}

// RawLock is a raw file descriptor / lock holder record.
type RawLock struct {
	PID      int
	Name     string
	User     string
	FD       string
	Mode     string
	FilePath string
}

// Collector defines the unified cross-platform data collection interface.
type Collector interface {
	// ListSockets returns all listening TCP/UDP sockets visible to the current user.
	ListSockets(ctx context.Context) ([]RawSocket, error)
	// ListConnections returns established outbound TCP connections visible to the current user.
	ListConnections(ctx context.Context) ([]RawConnection, error)
	// ListProcesses returns a map of PID -> ProcessInfo for all accessible processes.
	ListProcesses(ctx context.Context) (map[int]model.ProcessInfo, error)
	// GetProcessCWD returns the working directory of a process, or empty string if inaccessible.
	GetProcessCWD(ctx context.Context, pid int) string
	// FindLocks finds processes holding open handles/locks on path (file or directory).
	FindLocks(ctx context.Context, path string) (*model.LockResponse, error)
	// Snapshot gathers a full enriched Snapshot (ports, orphans, summary, topology graph).
	Snapshot(ctx context.Context) (*model.Snapshot, error)
}

// New returns the platform-native Collector for the current OS.
func New() Collector {
	return newPlatformCollector()
}

// buildSnapshot assembles a full enriched Snapshot using the provided Collector.
func buildSnapshot(ctx context.Context, c Collector) (*model.Snapshot, error) {
	sockets, err := c.ListSockets(ctx)
	if err != nil {
		return nil, err
	}
	procs, _ := c.ListProcesses(ctx)
	if procs == nil {
		procs = make(map[int]model.ProcessInfo)
	}
	conns, _ := c.ListConnections(ctx)

	// Group outbound local service connections per PID.
	connsByPID := make(map[int][]model.ConnectionInfo)
	seenConn := make(map[int]map[string]bool)
	for _, rc := range conns {
		svc := IdentifyService(rc.RemoteIP, rc.RemotePort)
		if svc == "" {
			continue
		}
		addr := formatHostPort(rc.RemoteIP, rc.RemotePort)
		if seenConn[rc.PID] == nil {
			seenConn[rc.PID] = make(map[string]bool)
		}
		if seenConn[rc.PID][addr] {
			continue
		}
		seenConn[rc.PID][addr] = true
		connsByPID[rc.PID] = append(connsByPID[rc.PID], model.ConnectionInfo{
			RemoteAddr: addr,
			Service:    svc,
		})
	}

	// Best-effort Docker port mapping discovery.
	dockerByPort := DetectDockerPorts(ctx)

	// Cache CWDs and Git info during this snapshot pass.
	cwdCache := make(map[int]string)
	gitCache := make(map[string]model.GitInfo)
	getCWD := func(pid int) string {
		if pid <= 0 {
			return ""
		}
		if p, ok := procs[pid]; ok && p.CWD != "" {
			return p.CWD
		}
		if v, ok := cwdCache[pid]; ok {
			return v
		}
		v := c.GetProcessCWD(ctx, pid)
		cwdCache[pid] = v
		if p, ok := procs[pid]; ok {
			p.CWD = v
			procs[pid] = p
		}
		return v
	}
	getGit := func(cwd string) model.GitInfo {
		if cwd == "" {
			return model.GitInfo{}
		}
		if g, ok := gitCache[cwd]; ok {
			return g
		}
		g := DetectGit(ctx, cwd)
		gitCache[cwd] = g
		return g
	}

	// Track listening ports per PID (for orphan enrichment).
	portsByPID := make(map[int][]int)

	// Deduplicate sockets by (protocol, address, port, pid).
	type sockKey struct {
		proto string
		addr  string
		port  int
		pid   int
	}
	seenSock := make(map[sockKey]bool)
	ports := make([]model.PortEntry, 0, len(sockets))
	gitRepos := make(map[string]bool)
	dockerContainers := make(map[string]bool)
	tcpCount, udpCount := 0, 0

	for _, s := range sockets {
		if s.Port <= 0 {
			continue
		}
		proto := strings.ToLower(s.Protocol)
		k := sockKey{proto: proto, addr: s.Address, port: s.Port, pid: s.PID}
		if seenSock[k] {
			continue
		}
		seenSock[k] = true

		if proto == "udp" {
			udpCount++
		} else {
			tcpCount++
		}

		p := procs[s.PID]
		name := p.Name
		if name == "" {
			name = s.Name
		}
		user := p.User
		if user == "" {
			user = s.User
		}
		cwd := getCWD(s.PID)
		gitInfo := getGit(cwd)
		if gitInfo.RepoRoot != "" {
			gitRepos[gitInfo.RepoRoot] = true
		}

		dockerInfo := dockerByPort[s.Port]
		if dockerInfo.ContainerID != "" {
			dockerContainers[dockerInfo.ContainerID] = true
		}

		ancestry := BuildAncestry(s.PID, procs)
		procConns := connsByPID[s.PID]
		if procConns == nil {
			procConns = []model.ConnectionInfo{}
		}

		isOrphan, _, _ := DetectOrphan(p, procs)
		protected := IsProtectedProcess(s.PID, name)
		category := ClassifyCategory(name, p.Command, s.Port, dockerInfo)

		portsByPID[s.PID] = appendUniqueInt(portsByPID[s.PID], s.Port)

		ports = append(ports, model.PortEntry{
			Protocol:    proto,
			Address:     s.Address,
			Port:        s.Port,
			State:       s.State,
			PID:         s.PID,
			ProcessName: name,
			Command:     p.Command,
			User:        user,
			CWD:         cwd,
			CPUPercent:  round1(p.CPUPercent),
			MemoryMB:    round1(p.MemoryMB),
			StartedAt:   p.StartedAt,
			Uptime:      FormatUptime(p.UptimeSec),
			Category:    category,
			Git:         gitInfo,
			Docker:      dockerInfo,
			Ancestry:    ancestry,
			Connections: procConns,
			IsOrphan:    isOrphan,
			Protected:   protected,
			Restricted:  p.Restricted || (s.PID > 0 && p.PID == 0),
		})
	}

	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		if ports[i].Protocol != ports[j].Protocol {
			return ports[i].Protocol < ports[j].Protocol
		}
		return ports[i].PID < ports[j].PID
	})

	// Detect orphan processes across all visible processes.
	orphans := make([]model.OrphanEntry, 0)
	var orphanMem float64
	for pid, p := range procs {
		if pid <= 1 || IsProtectedProcess(pid, p.Name) {
			continue
		}
		isOrphan, reason, kind := DetectOrphan(p, procs)
		if !isOrphan {
			continue
		}
		cwd := getCWD(pid)
		gitInfo := getGit(cwd)
		if gitInfo.RepoRoot != "" {
			gitRepos[gitInfo.RepoRoot] = true
		}
		lp := portsByPID[pid]
		if lp == nil {
			lp = []int{}
		}
		orphans = append(orphans, model.OrphanEntry{
			PID:        pid,
			PPID:       p.PPID,
			Name:       p.Name,
			Command:    p.Command,
			Reason:     reason,
			Kind:       kind,
			MemoryMB:   round1(p.MemoryMB),
			CPUPercent: round1(p.CPUPercent),
			Uptime:     FormatUptime(p.UptimeSec),
			CWD:        cwd,
			GitRepo:    gitInfo.RepoName,
			Ports:      lp,
		})
		orphanMem += p.MemoryMB
	}
	sort.Slice(orphans, func(i, j int) bool {
		if orphans[i].MemoryMB != orphans[j].MemoryMB {
			return orphans[i].MemoryMB > orphans[j].MemoryMB
		}
		return orphans[i].PID < orphans[j].PID
	})

	// Mark ports owned by detected orphans (safety net).
	orphanSet := make(map[int]bool, len(orphans))
	for _, o := range orphans {
		orphanSet[o.PID] = true
	}
	for i := range ports {
		if orphanSet[ports[i].PID] {
			ports[i].IsOrphan = true
		}
	}

	graph := BuildGraph(ports, orphans)

	return &model.Snapshot{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		OS:        runtime.GOOS,
		Summary: model.SnapshotSummary{
			TotalPorts:           len(ports),
			TCPPorts:             tcpCount,
			UDPPorts:             udpCount,
			OrphanCount:          len(orphans),
			OrphanMemoryMB:       round1(orphanMem),
			DockerContainerCount: len(dockerContainers),
			GitRepoCount:         len(gitRepos),
		},
		Ports:   ports,
		Orphans: orphans,
		Graph:   graph,
	}, nil
}

func appendUniqueInt(slice []int, v int) []int {
	for _, existing := range slice {
		if existing == v {
			return slice
		}
	}
	return append(slice, v)
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
