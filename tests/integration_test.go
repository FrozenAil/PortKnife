package tests

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FrozenAil/PortKnife/internal/collector"
	"github.com/FrozenAil/PortKnife/internal/model"
	"github.com/FrozenAil/PortKnife/internal/server"
	"github.com/FrozenAil/PortKnife/internal/surgeon"
)

// TestPortKnifeHelperListener is used as a subprocess that listens on a random localhost port.
func TestPortKnifeHelperListener(t *testing.T) {
	if os.Getenv("PORTKNIFE_HELPER_LISTENER") != "1" {
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
		os.Exit(1)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	fmt.Printf("LISTENING:%d\n", port)
	_ = os.Stdout.Sync()

	// Stay alive until terminated by SIGTERM/SIGKILL.
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
	}
}

func spawnListenerSubprocess(t *testing.T) (cmd *exec.Cmd, port int, cwd string) {
	t.Helper()
	cwd = t.TempDir()
	// Resolve symlinks on macOS (/var -> /private/var) for accurate CWD matching.
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable failed: %v", err)
	}
	cmd = exec.Command(exe, "-test.run=^TestPortKnifeHelperListener$")
	cmd.Env = append(os.Environ(), "PORTKNIFE_HELPER_LISTENER=1")
	cmd.Dir = cwd
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe failed: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start helper listener: %v", err)
	}

	sc := bufio.NewScanner(stdout)
	lineCh := make(chan string, 1)
	go func() {
		if sc.Scan() {
			lineCh <- sc.Text()
		}
	}()

	select {
	case line := <-lineCh:
		if !strings.HasPrefix(line, "LISTENING:") {
			_ = cmd.Process.Kill()
			t.Fatalf("unexpected helper output: %q", line)
		}
		p, err := strconv.Atoi(strings.TrimPrefix(line, "LISTENING:"))
		if err != nil || p <= 0 {
			_ = cmd.Process.Kill()
			t.Fatalf("invalid helper port: %q", line)
		}
		return cmd, p, cwd
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("timed out waiting for helper listener port")
		return nil, 0, ""
	}
}

func TestCollectorAndSurgeonEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd, port, expectedCWD := spawnListenerSubprocess(t)
	childPID := cmd.Process.Pid
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}()

	c := collector.New()
	snap, err := c.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	var found *model.PortEntry
	for i := range snap.Ports {
		if snap.Ports[i].Port == port && snap.Ports[i].PID == childPID {
			found = &snap.Ports[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("did not find helper listener port %d (pid %d) in snapshot (%d ports)", port, childPID, len(snap.Ports))
	}
	if len(found.Ancestry) == 0 {
		t.Errorf("expected non-empty ancestry chain for PID %d", childPID)
	}
	if found.CWD != "" {
		resolvedFoundCWD, _ := filepath.EvalSymlinks(found.CWD)
		if resolvedFoundCWD == "" {
			resolvedFoundCWD = found.CWD
		}
		if resolvedFoundCWD != expectedCWD {
			t.Errorf("CWD mismatch: got %q, want %q", resolvedFoundCWD, expectedCWD)
		}
	} else {
		t.Logf("warning: CWD empty for PID %d", childPID)
	}

	// Verify protected PID blocking.
	s := surgeon.New(c)
	blockedResp, blockedErr := s.Kill(ctx, model.KillRequest{PID: 1, Force: false})
	if blockedErr == nil || (blockedResp != nil && blockedResp.OK) {
		t.Fatalf("expected Kill(PID 1) to be blocked, got resp=%+v err=%v", blockedResp, blockedErr)
	}

	// Gracefully terminate the helper listener.
	killResp, err := s.Kill(ctx, model.KillRequest{PID: childPID, Tree: false, Force: false, GraceMs: 3000})
	if err != nil || !killResp.OK {
		t.Fatalf("Surgeon.Kill failed: resp=%+v err=%v", killResp, err)
	}
	_ = cmd.Wait()

	// Assert port is released.
	time.Sleep(150 * time.Millisecond)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("expected port %d to be released after kill, got listen error: %v", port, err)
	}
	_ = ln.Close()
}

func TestFileLockDetection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	dir := t.TempDir()
	lockFile := filepath.Join(dir, "index.lock")
	f, err := os.OpenFile(lockFile, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("failed to create temp lock file: %v", err)
	}
	defer f.Close()

	c := collector.New()
	resp, err := c.FindLocks(ctx, lockFile)
	if err != nil {
		t.Fatalf("FindLocks failed: %v", err)
	}
	if !resp.Exists {
		t.Fatalf("expected lock file to exist: %s", resp.Path)
	}

	selfPID := os.Getpid()
	foundSelf := false
	for _, h := range resp.Holders {
		if h.PID == selfPID {
			foundSelf = true
			break
		}
	}
	if !foundSelf {
		t.Fatalf("expected PID %d to be detected holding %s, got holders: %+v", selfPID, lockFile, resp.Holders)
	}
}

func TestHTTPServerEndpoints(t *testing.T) {
	c := collector.New()
	s := surgeon.New(c)
	srv := server.New(c, s)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. GET /api/health
	res, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health failed: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("/api/health status = %d, want 200", res.StatusCode)
	}
	var health model.HealthResponse
	if err := json.NewDecoder(res.Body).Decode(&health); err != nil {
		t.Fatalf("invalid /api/health JSON: %v", err)
	}
	if !health.OK || health.Version == "" || health.OS == "" {
		t.Fatalf("unexpected /api/health payload: %+v", health)
	}

	// 2. GET /api/snapshot
	res2, err := http.Get(ts.URL + "/api/snapshot")
	if err != nil {
		t.Fatalf("GET /api/snapshot failed: %v", err)
	}
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusOK {
		t.Fatalf("/api/snapshot status = %d, want 200", res2.StatusCode)
	}
	var snap model.Snapshot
	if err := json.NewDecoder(res2.Body).Decode(&snap); err != nil {
		t.Fatalf("invalid /api/snapshot JSON: %v", err)
	}
	if snap.Timestamp == "" || snap.OS == "" {
		t.Fatalf("unexpected /api/snapshot metadata: timestamp=%q os=%q", snap.Timestamp, snap.OS)
	}

	// 3. GET /api/locks
	tmpFile := filepath.Join(t.TempDir(), "test.lock")
	f, err := os.Create(tmpFile)
	if err != nil {
		t.Fatalf("failed to create tmp file: %v", err)
	}
	defer f.Close()

	res3, err := http.Get(ts.URL + "/api/locks?path=" + tmpFile)
	if err != nil {
		t.Fatalf("GET /api/locks failed: %v", err)
	}
	defer res3.Body.Close()
	if res3.StatusCode != http.StatusOK {
		t.Fatalf("/api/locks status = %d, want 200", res3.StatusCode)
	}
	var lockResp model.LockResponse
	if err := json.NewDecoder(res3.Body).Decode(&lockResp); err != nil {
		t.Fatalf("invalid /api/locks JSON: %v", err)
	}
	if !lockResp.Exists {
		t.Fatalf("expected /api/locks exists=true, got %+v", lockResp)
	}

	// 4. GET / (embedded placeholder UI)
	res4, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET / failed: %v", err)
	}
	defer res4.Body.Close()
	if res4.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", res4.StatusCode)
	}
}
