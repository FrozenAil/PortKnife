package surgeon

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/portknife/portknife/internal/collector"
	"github.com/portknife/portknife/internal/model"
)

// Surgeon performs safe process termination, restart, and orphan sweeping.
type Surgeon struct {
	Collector collector.Collector
}

// New returns a Surgeon backed by the given Collector.
func New(c collector.Collector) *Surgeon {
	return &Surgeon{Collector: c}
}

// Kill safely terminates a process or process tree with graceful escalation.
func (s *Surgeon) Kill(ctx context.Context, req model.KillRequest) (*model.KillResponse, error) {
	if req.PID <= 0 {
		return nil, fmt.Errorf("invalid pid: %d", req.PID)
	}
	if req.GraceMs <= 0 {
		req.GraceMs = 3000
	}

	procs, _ := s.Collector.ListProcesses(ctx)
	targetProc := procs[req.PID]
	if collector.IsProtectedProcess(req.PID, targetProc.Name) {
		return &model.KillResponse{
			OK:      false,
			PID:     req.PID,
			Method:  "BLOCKED",
			Message: fmt.Sprintf("Refused to terminate protected system process %s (PID %d)", targetProc.Name, req.PID),
		}, fmt.Errorf("refused to terminate protected process PID %d (%s)", req.PID, targetProc.Name)
	}

	targets := []int{req.PID}
	if req.Tree {
		desc := collectDescendants(req.PID, procs)
		// Terminate children before parent.
		targets = append(desc, req.PID)
	}

	method := "SIGTERM"
	if req.Force {
		method = "SIGKILL"
		for _, pid := range targets {
			_ = sendForceKill(pid)
		}
		waitForExit(targets, 1000*time.Millisecond)
	} else {
		for _, pid := range targets {
			_ = sendGracefulKill(pid)
		}
		alive := waitForExit(targets, time.Duration(req.GraceMs)*time.Millisecond)
		if len(alive) > 0 {
			method = "SIGKILL"
			for _, pid := range alive {
				_ = sendForceKill(pid)
			}
			waitForExit(alive, 1000*time.Millisecond)
		}
	}

	stillAlive := filterAlive(targets)
	killed := make([]int, 0, len(targets))
	aliveSet := make(map[int]bool, len(stillAlive))
	for _, pid := range stillAlive {
		aliveSet[pid] = true
	}
	for _, pid := range targets {
		if !aliveSet[pid] {
			killed = append(killed, pid)
		}
	}

	if len(stillAlive) > 0 {
		return &model.KillResponse{
			OK:         false,
			PID:        req.PID,
			KilledPIDs: killed,
			Method:     method,
			Message:    fmt.Sprintf("Some processes did not exit: %v", stillAlive),
		}, fmt.Errorf("some processes did not exit: %v", stillAlive)
	}

	msg := fmt.Sprintf("Terminated PID %d gracefully", req.PID)
	if req.Tree && len(killed) > 1 {
		msg = fmt.Sprintf("Terminated process tree (%d processes) gracefully", len(killed))
	}
	if method == "SIGKILL" {
		msg = fmt.Sprintf("Terminated %d process(es) with %s", len(killed), method)
	}

	return &model.KillResponse{
		OK:         true,
		PID:        req.PID,
		KilledPIDs: killed,
		Method:     method,
		Message:    msg,
	}, nil
}

// Restart captures a process's original command and CWD, terminates it gracefully, and re-launches it.
func (s *Surgeon) Restart(ctx context.Context, req model.RestartRequest) (*model.RestartResponse, error) {
	pid := req.PID
	if pid <= 0 && req.Port > 0 {
		snap, err := s.Collector.Snapshot(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range snap.Ports {
			if p.Port == req.Port && p.PID > 0 {
				pid = p.PID
				break
			}
		}
	}
	if pid <= 0 {
		return nil, fmt.Errorf("could not resolve target process (pid=%d, port=%d)", req.PID, req.Port)
	}

	procs, _ := s.Collector.ListProcesses(ctx)
	info, ok := procs[pid]
	if !ok || strings.TrimSpace(info.Command) == "" {
		return nil, fmt.Errorf("cannot inspect command line for PID %d", pid)
	}
	cwd := s.Collector.GetProcessCWD(ctx, pid)
	if cwd == "" {
		cwd = info.CWD
	}

	killResp, err := s.Kill(ctx, model.KillRequest{
		PID:     pid,
		Tree:    true,
		Force:   false,
		GraceMs: 3000,
	})
	if err != nil && (killResp == nil || !killResp.OK) {
		return nil, fmt.Errorf("failed to stop PID %d before restart: %w", pid, err)
	}

	// Small pause to let OS release socket TIME_WAIT/reuse state.
	time.Sleep(250 * time.Millisecond)

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd.exe", "/C", info.Command)
	} else {
		cmd = exec.Command("/bin/sh", "-c", info.Command)
	}
	if cwd != "" {
		if st, err := os.Stat(cwd); err == nil && st.IsDir() {
			cmd.Dir = cwd
		}
	}
	if err := cmd.Start(); err != nil {
		return &model.RestartResponse{
			OK:      false,
			OldPID:  pid,
			Command: info.Command,
			CWD:     cwd,
			Message: fmt.Sprintf("Stopped PID %d but failed to restart: %v", pid, err),
		}, err
	}
	newPID := cmd.Process.Pid
	_ = cmd.Process.Release()

	return &model.RestartResponse{
		OK:      true,
		OldPID:  pid,
		NewPID:  newPID,
		Command: info.Command,
		CWD:     cwd,
		Message: fmt.Sprintf("Restarted successfully as PID %d", newPID),
	}, nil
}

// Sweep terminates selected orphan processes (or all detected orphans when pids is empty).
func (s *Surgeon) Sweep(ctx context.Context, req model.SweepRequest) (*model.SweepResponse, error) {
	snap, err := s.Collector.Snapshot(ctx)
	if err != nil {
		return nil, err
	}

	memByPID := make(map[int]float64, len(snap.Orphans))
	targetPIDs := req.PIDs
	if len(targetPIDs) == 0 {
		targetPIDs = make([]int, 0, len(snap.Orphans))
		for _, o := range snap.Orphans {
			targetPIDs = append(targetPIDs, o.PID)
			memByPID[o.PID] = o.MemoryMB
		}
	} else {
		for _, o := range snap.Orphans {
			memByPID[o.PID] = o.MemoryMB
		}
	}

	resp := &model.SweepResponse{
		OK:      true,
		Results: make([]model.SweepResult, 0, len(targetPIDs)),
	}
	for _, pid := range targetPIDs {
		kResp, err := s.Kill(ctx, model.KillRequest{
			PID:     pid,
			Tree:    false,
			Force:   req.Force,
			GraceMs: 2500,
		})
		if err != nil || kResp == nil || !kResp.OK {
			msg := "failed to terminate"
			if kResp != nil && kResp.Message != "" {
				msg = kResp.Message
			} else if err != nil {
				msg = err.Error()
			}
			resp.Results = append(resp.Results, model.SweepResult{PID: pid, OK: false, Message: msg})
			resp.OK = false
			continue
		}
		resp.SweptCount++
		resp.FreedMemoryMB += memByPID[pid]
		resp.Results = append(resp.Results, model.SweepResult{PID: pid, OK: true, Message: kResp.Message})
	}
	resp.FreedMemoryMB = float64(int(resp.FreedMemoryMB*10+0.5)) / 10
	return resp, nil
}

func collectDescendants(rootPID int, procs map[int]model.ProcessInfo) []int {
	children := make(map[int][]int)
	for pid, p := range procs {
		if p.PPID > 0 && p.PPID != pid {
			children[p.PPID] = append(children[p.PPID], pid)
		}
	}
	var out []int
	visited := map[int]bool{rootPID: true}
	var dfs func(pid int)
	dfs = func(pid int) {
		for _, ch := range children[pid] {
			if visited[ch] {
				continue
			}
			visited[ch] = true
			dfs(ch)
			out = append(out, ch)
		}
	}
	dfs(rootPID)
	return out
}

func waitForExit(pids []int, timeout time.Duration) []int {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		alive := filterAlive(pids)
		if len(alive) == 0 {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return filterAlive(pids)
}

func filterAlive(pids []int) []int {
	var alive []int
	for _, pid := range pids {
		if isProcessAlive(pid) {
			alive = append(alive, pid)
		}
	}
	return alive
}
