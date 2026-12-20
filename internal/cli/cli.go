package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/FrozenAil/PortKnife/internal/collector"
	"github.com/FrozenAil/PortKnife/internal/model"
	"github.com/FrozenAil/PortKnife/internal/server"
	"github.com/FrozenAil/PortKnife/internal/surgeon"
)

// ANSI color codes (disabled when stdout is not a terminal or NO_COLOR is set).
var useColor = detectColor()

func detectColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func colorize(code, s string) string {
	if !useColor {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func dim(s string) string     { return colorize("2", s) }
func bold(s string) string    { return colorize("1", s) }
func green(s string) string   { return colorize("32", s) }
func yellow(s string) string  { return colorize("33", s) }
func red(s string) string     { return colorize("31", s) }
func cyan(s string) string    { return colorize("36", s) }
func magenta(s string) string { return colorize("35", s) }

// Run executes the PortKnife CLI with the given arguments (excluding argv[0]).
func Run(args []string) int {
	if len(args) == 0 {
		return cmdLS(nil)
	}
	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "ls", "list":
		return cmdLS(rest)
	case "why", "trace":
		return cmdWhy(rest)
	case "lock":
		return cmdLock(rest)
	case "sweep":
		return cmdSweep(rest)
	case "kill":
		return cmdKill(rest)
	case "restart":
		return cmdRestart(rest)
	case "ui":
		return cmdUI(rest)
	case "version", "-v", "--version":
		fmt.Printf("portknife v%s (%s/%s)\n", server.Version, runtime.GOOS, runtime.GOARCH)
		return 0
	case "help", "-h", "--help":
		printUsage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "%s unknown command: %s\n\n", red("error:"), cmd)
		printUsage()
		return 1
	}
}

func printUsage() {
	fmt.Printf(`%s — Cross-platform port, process lineage & file-lock inspector (v%s)

%s
  portknife <command> [flags]

%s
  ls [--json] [--port N] [--q query]     List listening ports with lineage, Git & memory
  why <port|pid>                         Show full causal ancestry tree ("who spawned it?")
  lock <path> [--unlock]                 Find (and optionally unlock) processes holding a file/dir
  sweep [--all] [--dry-run] [--force]    Detect and clean orphan / detached dev & test processes
  kill <port|pid> [--tree] [--force]     Gracefully terminate a process or process tree
  restart <port|pid>                     Free a port and re-launch its original command in CWD
  ui [--port 7777] [--no-open]           Launch embedded Web topology dashboard
  version                                Print version and platform
`, bold("PortKnife"), server.Version, bold("USAGE"), bold("COMMANDS"))
}

func cmdLS(args []string) int {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output snapshot as JSON")
	portFilter := fs.Int("port", 0, "filter by port number")
	query := fs.String("q", "", "filter by substring (process, command, repo, branch)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c := collector.New()
	snap, err := c.Snapshot(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", red("error:"), err)
		return 1
	}
	if *portFilter > 0 || strings.TrimSpace(*query) != "" {
		snap = server.FilterSnapshot(snap, *portFilter, *query)
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(snap)
		return 0
	}

	if len(snap.Ports) == 0 {
		fmt.Println(dim("No matching listening ports found."))
		return 0
	}

	fmt.Printf("%s  %s  %s  %s  %s  %s  %s\n",
		bold(pad("PORT", 10)),
		bold(pad("PID", 7)),
		bold(pad("PROCESS", 18)),
		bold(pad("ORIGIN / LINEAGE", 24)),
		bold(pad("GIT REPO", 20)),
		bold(pad("MEM", 9)),
		bold("UPTIME"),
	)
	fmt.Println(dim(strings.Repeat("─", 98)))

	for _, p := range snap.Ports {
		portStr := fmt.Sprintf("%s/%d", p.Protocol, p.Port)
		if p.Protected {
			portStr = dim(pad(portStr, 10))
		} else {
			portStr = cyan(pad(portStr, 10))
		}

		pidStr := pad(strconv.Itoa(p.PID), 7)
		procName := truncate(p.ProcessName, 18)
		if p.IsOrphan {
			procName = red(pad(procName, 18))
		} else {
			procName = pad(procName, 18)
		}

		origin := formatOrigin(p.Ancestry)
		if p.Docker.ContainerName != "" {
			origin = "docker:" + p.Docker.ContainerName
		}
		originStr := pad(truncate(origin, 24), 24)

		repo := "-"
		if p.Git.RepoName != "" {
			repo = p.Git.RepoName
			if p.Git.Branch != "" {
				repo += "@" + p.Git.Branch
			}
			if p.Git.Dirty {
				repo += "*"
			}
		}
		repoStr := pad(truncate(repo, 20), 20)
		if p.Git.RepoName != "" {
			repoStr = green(repoStr)
		} else {
			repoStr = dim(repoStr)
		}

		memStr := pad(fmt.Sprintf("%.1f MB", p.MemoryMB), 9)
		fmt.Printf("%s  %s  %s  %s  %s  %s  %s\n",
			portStr, pidStr, procName, originStr, repoStr, memStr, dim(p.Uptime))
	}

	fmt.Printf("\n%s %d ports (%d tcp, %d udp)",
		bold("Summary:"), snap.Summary.TotalPorts, snap.Summary.TCPPorts, snap.Summary.UDPPorts)
	if snap.Summary.OrphanCount > 0 {
		fmt.Printf(" · %s", yellow(fmt.Sprintf("%d orphan(s), %.1f MB reclaimable", snap.Summary.OrphanCount, snap.Summary.OrphanMemoryMB)))
	}
	if snap.Summary.DockerContainerCount > 0 {
		fmt.Printf(" · %s", magenta(fmt.Sprintf("%d docker container(s)", snap.Summary.DockerContainerCount)))
	}
	fmt.Println()
	return 0
}

func cmdWhy(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, red("error:"), "usage: portknife why <port|pid>")
		return 2
	}
	target, err := strconv.Atoi(args[0])
	if err != nil || target <= 0 {
		fmt.Fprintln(os.Stderr, red("error:"), "target must be a positive port or PID")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := collector.New()
	snap, err := c.Snapshot(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", red("error:"), err)
		return 1
	}

	var matched *model.PortEntry
	for i := range snap.Ports {
		if snap.Ports[i].Port == target {
			matched = &snap.Ports[i]
			break
		}
	}
	if matched == nil {
		for i := range snap.Ports {
			if snap.Ports[i].PID == target {
				matched = &snap.Ports[i]
				break
			}
		}
	}

	if matched != nil {
		printWhyPort(*matched)
		return 0
	}

	// Fallback: inspect raw process by PID.
	procs, _ := c.ListProcesses(ctx)
	p, ok := procs[target]
	if !ok {
		fmt.Fprintf(os.Stderr, "%s no listening port or process found for %d\n", red("not found:"), target)
		return 1
	}
	cwd := c.GetProcessCWD(ctx, target)
	gitInfo := collector.DetectGit(ctx, cwd)
	ancestry := collector.BuildAncestry(target, procs)

	fmt.Printf("%s PID %d (%s)\n", bold("Process:"), p.PID, cyan(p.Name))
	fmt.Printf("  %s %s\n", bold("Command:"), p.Command)
	if cwd != "" {
		fmt.Printf("  %s %s\n", bold("CWD:    "), cwd)
	}
	if gitInfo.RepoName != "" {
		dirty := ""
		if gitInfo.Dirty {
			dirty = yellow(" (dirty)")
		}
		fmt.Printf("  %s %s @ %s%s\n", bold("Git:    "), green(gitInfo.RepoName), gitInfo.Branch, dirty)
	}
	fmt.Printf("  %s %.1f MB · CPU %.1f%% · Uptime %s\n", bold("Usage:  "), p.MemoryMB, p.CPUPercent, collector.FormatUptime(p.UptimeSec))
	printAncestryTree(ancestry)
	return 0
}

func printWhyPort(p model.PortEntry) {
	status := green(p.State)
	if p.IsOrphan {
		status += " " + red("[ORPHAN]")
	}
	if p.Protected {
		status += " " + yellow("[PROTECTED]")
	}
	fmt.Printf("%s %s %s  %s\n", bold("Target:"), cyan(fmt.Sprintf("%s:%d", p.Protocol, p.Port)), status, dim(fmt.Sprintf("(%s)", p.Address)))
	fmt.Printf("  %s %s (PID %d, user %s)\n", bold("Process:"), bold(p.ProcessName), p.PID, p.User)
	if p.Command != "" {
		fmt.Printf("  %s %s\n", bold("Command:"), p.Command)
	}
	if p.CWD != "" {
		fmt.Printf("  %s %s\n", bold("CWD:    "), p.CWD)
	}
	if p.Git.RepoName != "" {
		dirty := ""
		if p.Git.Dirty {
			dirty = yellow(" (dirty)")
		}
		fmt.Printf("  %s %s @ %s%s\n", bold("Git:    "), green(p.Git.RepoName), p.Git.Branch, dirty)
	}
	if p.Docker.ContainerName != "" {
		fmt.Printf("  %s %s (%s)\n", bold("Docker: "), magenta(p.Docker.ContainerName), p.Docker.Image)
	}
	fmt.Printf("  %s %.1f MB · CPU %.1f%% · Uptime %s\n", bold("Usage:  "), p.MemoryMB, p.CPUPercent, p.Uptime)

	printAncestryTree(p.Ancestry)

	if len(p.Connections) > 0 {
		fmt.Println(bold("\nLocal Service Connections:"))
		for _, cn := range p.Connections {
			fmt.Printf("  → %s %s\n", magenta(cn.Service), dim(cn.RemoteAddr))
		}
	}
}

func printAncestryTree(ancestry []model.AncestryNode) {
	if len(ancestry) == 0 {
		return
	}
	fmt.Println(bold("\nWho spawned it? (Ancestry):"))
	for i, n := range ancestry {
		indent := strings.Repeat("  ", i)
		prefix := "└─ "
		if i == 0 {
			prefix = "● "
		}
		label := n.Name
		if i == len(ancestry)-1 {
			label = bold(cyan(n.Name))
		}
		fmt.Printf("%s%s%s %s\n", indent, dim(prefix), label, dim(fmt.Sprintf("(pid %d · %s)", n.PID, n.Kind)))
	}
}

func cmdLock(args []string) int {
	fs := flag.NewFlagSet("lock", flag.ContinueOnError)
	unlock := fs.Bool("unlock", false, "terminate processes holding locks on this path")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(os.Stderr, red("error:"), "usage: portknife lock <path> [--unlock]")
		return 2
	}
	target := fs.Arg(0)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c := collector.New()
	resp, err := c.FindLocks(ctx, target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", red("error:"), err)
		return 1
	}
	if !resp.Exists {
		fmt.Fprintf(os.Stderr, "%s path does not exist: %s\n", yellow("warn:"), resp.Path)
		return 1
	}
	if len(resp.Holders) == 0 {
		fmt.Printf("%s No processes holding %s\n", green("✓"), resp.Path)
		return 0
	}

	fmt.Printf("%s Found %d lock holder(s) on %s:\n", bold("Lock:"), len(resp.Holders), cyan(resp.Path))
	seenPIDs := make(map[int]bool)
	var pids []int
	for _, h := range resp.Holders {
		fmt.Printf("  • PID %-6d %-16s fd=%-4s mode=%-10s %s\n", h.PID, bold(h.Name), h.FD, h.Mode, dim(h.FilePath))
		if len(h.Ancestry) > 0 {
			fmt.Printf("    %s %s\n", dim("chain:"), dim(formatOriginChain(h.Ancestry)))
		}
		if !seenPIDs[h.PID] {
			seenPIDs[h.PID] = true
			pids = append(pids, h.PID)
		}
	}

	if *unlock {
		s := surgeon.New(c)
		for _, pid := range pids {
			kResp, err := s.Kill(ctx, model.KillRequest{PID: pid, Tree: false, GraceMs: 2500})
			if err != nil || kResp == nil || !kResp.OK {
				fmt.Fprintf(os.Stderr, "  %s failed to unlock PID %d: %v\n", red("✗"), pid, err)
			} else {
				fmt.Printf("  %s %s\n", green("✓"), kResp.Message)
			}
		}
	}
	return 0
}

func cmdSweep(args []string) int {
	fs := flag.NewFlagSet("sweep", flag.ContinueOnError)
	_ = fs.Bool("all", true, "sweep all detected orphan processes")
	dryRun := fs.Bool("dry-run", false, "show orphans without terminating them")
	force := fs.Bool("force", false, "force kill with SIGKILL")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := collector.New()
	snap, err := c.Snapshot(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", red("error:"), err)
		return 1
	}

	if len(snap.Orphans) == 0 {
		fmt.Printf("%s No orphan processes detected. System is clean.\n", green("✓"))
		return 0
	}

	fmt.Printf("%s Detected %d orphan process(es) (~%.1f MB reclaimable):\n",
		bold("Sweep:"), len(snap.Orphans), snap.Summary.OrphanMemoryMB)
	for _, o := range snap.Orphans {
		fmt.Printf("  • PID %-6d %-14s %7.1f MB  %-14s %s\n",
			o.PID, bold(truncate(o.Name, 14)), o.MemoryMB, yellow(o.Kind), dim(o.Reason))
	}

	if *dryRun {
		fmt.Println(dim("\n(dry-run mode — no processes were terminated)"))
		return 0
	}

	s := surgeon.New(c)
	resp, err := s.Sweep(ctx, model.SweepRequest{Force: *force})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", red("error:"), err)
		return 1
	}
	fmt.Printf("\n%s Swept %d process(es), freed %.1f MB\n", green("✓"), resp.SweptCount, resp.FreedMemoryMB)
	for _, r := range resp.Results {
		if !r.OK {
			fmt.Printf("  %s PID %d: %s\n", red("✗"), r.PID, r.Message)
		}
	}
	return 0
}

func cmdKill(args []string) int {
	fs := flag.NewFlagSet("kill", flag.ContinueOnError)
	tree := fs.Bool("tree", false, "terminate entire child process tree")
	force := fs.Bool("force", false, "force kill with SIGKILL immediately")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(os.Stderr, red("error:"), "usage: portknife kill <port|pid> [--tree] [--force]")
		return 2
	}
	target, err := strconv.Atoi(fs.Arg(0))
	if err != nil || target <= 0 {
		fmt.Fprintln(os.Stderr, red("error:"), "target must be a positive port or PID")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := collector.New()
	pid := resolveTargetPID(ctx, c, target)
	if pid <= 0 {
		fmt.Fprintf(os.Stderr, "%s could not find port or PID %d\n", red("error:"), target)
		return 1
	}

	s := surgeon.New(c)
	resp, err := s.Kill(ctx, model.KillRequest{
		PID:     pid,
		Tree:    *tree,
		Force:   *force,
		GraceMs: 3000,
	})
	if err != nil {
		if resp != nil && resp.Message != "" {
			fmt.Fprintf(os.Stderr, "%s %s\n", red("✗"), resp.Message)
		} else {
			fmt.Fprintf(os.Stderr, "%s %v\n", red("✗"), err)
		}
		return 1
	}
	fmt.Printf("%s %s\n", green("✓"), resp.Message)
	return 0
}

func cmdRestart(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, red("error:"), "usage: portknife restart <port|pid>")
		return 2
	}
	target, err := strconv.Atoi(args[0])
	if err != nil || target <= 0 {
		fmt.Fprintln(os.Stderr, red("error:"), "target must be a positive port or PID")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := collector.New()
	s := surgeon.New(c)

	req := model.RestartRequest{PID: resolveTargetPID(ctx, c, target)}
	resp, err := s.Restart(ctx, req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", red("✗"), err)
		return 1
	}
	fmt.Printf("%s %s\n", green("✓"), resp.Message)
	if resp.CWD != "" {
		fmt.Printf("  %s %s\n", dim("cwd:"), resp.CWD)
	}
	fmt.Printf("  %s %s\n", dim("cmd:"), resp.Command)
	return 0
}

func cmdUI(args []string) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	port := fs.Int("port", 7777, "HTTP port to bind (falls back to next free port if busy)")
	noOpen := fs.Bool("no-open", false, "do not open browser automatically")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ln, actualPort, err := listenFreePort(*port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s failed to bind local server: %v\n", red("error:"), err)
		return 1
	}

	url := fmt.Sprintf("http://127.0.0.1:%d", actualPort)
	c := collector.New()
	s := surgeon.New(c)
	srv := server.New(c, s)
	httpSrv := &http.Server{Handler: srv.Handler()}

	fmt.Printf("%s PortKnife UI listening at %s\n", green("●"), bold(cyan(url)))
	fmt.Println(dim("  Press Ctrl+C to stop."))

	if !*noOpen {
		go openBrowser(url)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}()

	if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "%s server error: %v\n", red("error:"), err)
		return 1
	}
	return 0
}

func listenFreePort(preferred int) (net.Listener, int, error) {
	for p := preferred; p < preferred+20; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			return ln, p, nil
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, 0, err
	}
	return ln, ln.Addr().(*net.TCPAddr).Port, nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func resolveTargetPID(ctx context.Context, c collector.Collector, target int) int {
	if snap, err := c.Snapshot(ctx); err == nil {
		for _, p := range snap.Ports {
			if p.Port == target && p.PID > 0 {
				return p.PID
			}
		}
	}
	return target
}

func formatOrigin(ancestry []model.AncestryNode) string {
	if len(ancestry) <= 1 {
		return "-"
	}
	for i := len(ancestry) - 2; i >= 0; i-- {
		if ancestry[i].Kind == "ide" || ancestry[i].Kind == "runner" {
			return ancestry[i].Name
		}
	}
	for i := len(ancestry) - 2; i >= 0; i-- {
		if ancestry[i].Kind != "init" {
			return ancestry[i].Name
		}
	}
	return ancestry[0].Name
}

func formatOriginChain(ancestry []model.AncestryNode) string {
	names := make([]string, 0, len(ancestry))
	for _, n := range ancestry {
		names = append(names, fmt.Sprintf("%s(%d)", n.Name, n.PID))
	}
	return strings.Join(names, " → ")
}

func pad(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if max <= 1 {
		return s[:max]
	}
	return s[:max-1] + "…"
}
