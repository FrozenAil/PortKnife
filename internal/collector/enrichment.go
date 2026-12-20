package collector

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/FrozenAil/PortKnife/internal/model"
)

// knownServices maps well-known local service ports to human-readable labels.
var knownServices = map[int]string{
	5432:  "PostgreSQL",
	5433:  "PostgreSQL",
	6379:  "Redis",
	6380:  "Redis",
	3306:  "MySQL",
	3307:  "MySQL",
	27017: "MongoDB",
	9200:  "Elasticsearch",
	9300:  "Elasticsearch",
	5672:  "RabbitMQ",
	9092:  "Kafka",
	11211: "Memcached",
	4222:  "NATS",
	8123:  "ClickHouse",
	9000:  "ClickHouse/MinIO",
	2379:  "etcd",
	8500:  "Consul",
	8086:  "InfluxDB",
	7474:  "Neo4j",
	7687:  "Neo4j",
	11434: "Ollama",
}

// IdentifyService returns a service name for a local connection target, or empty string if unrelated.
func IdentifyService(remoteIP string, remotePort int) string {
	if !isLoopback(remoteIP) {
		return ""
	}
	return knownServices[remotePort]
}

func isLoopback(ipStr string) bool {
	ipStr = strings.Trim(ipStr, "[]")
	if ipStr == "localhost" {
		return true
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	return ip.IsLoopback()
}

func formatHostPort(host string, port int) string {
	host = strings.Trim(host, "[]")
	if strings.Contains(host, ":") {
		return fmt.Sprintf("[%s]:%d", host, port)
	}
	return fmt.Sprintf("%s:%d", host, port)
}

// DetectGit locates the enclosing git repository for cwd and reads branch and dirty state.
func DetectGit(ctx context.Context, cwd string) model.GitInfo {
	if cwd == "" || cwd == "/" {
		return model.GitInfo{}
	}
	root := findGitRoot(cwd)
	if root == "" {
		return model.GitInfo{}
	}
	info := model.GitInfo{
		RepoRoot: root,
		RepoName: filepath.Base(root),
	}

	// Fast path: read .git/HEAD directly for branch name.
	gitDir := filepath.Join(root, ".git")
	if headBytes, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err == nil {
		head := strings.TrimSpace(string(headBytes))
		if strings.HasPrefix(head, "ref: refs/heads/") {
			info.Branch = strings.TrimPrefix(head, "ref: refs/heads/")
		} else if len(head) >= 7 {
			info.Branch = head[:7]
		}
	}

	// Check dirty status via git with a short timeout (best-effort).
	gctx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(gctx, "git", "-C", root, "status", "--porcelain", "--untracked-files=no")
	out, err := cmd.Output()
	if err == nil {
		info.Dirty = len(bytes.TrimSpace(out)) > 0
	}
	return info
}

func findGitRoot(start string) string {
	dir := filepath.Clean(start)
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// DetectDockerPorts queries `docker ps` to map host ports to container metadata.
// Gracefully returns an empty map when docker is not installed or daemon is stopped.
func DetectDockerPorts(ctx context.Context) map[int]model.DockerInfo {
	res := make(map[int]model.DockerInfo)
	dctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(dctx, "docker", "ps", "--format", "{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Label \"com.docker.compose.project\"}}\t{{.Ports}}")
	out, err := cmd.Output()
	if err != nil {
		return res
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 5 {
			continue
		}
		info := model.DockerInfo{
			ContainerID:    parts[0],
			ContainerName:  parts[1],
			Image:          parts[2],
			ComposeProject: parts[3],
		}
		portsStr := parts[4]
		for _, seg := range strings.Split(portsStr, ",") {
			seg = strings.TrimSpace(seg)
			idx := strings.Index(seg, "->")
			if idx < 0 {
				continue
			}
			hostPart := seg[:idx]
			colon := strings.LastIndex(hostPart, ":")
			if colon < 0 {
				continue
			}
			portStr := hostPart[colon+1:]
			// Handle port ranges like 8000-8002
			if dash := strings.Index(portStr, "-"); dash > 0 {
				p1, e1 := strconv.Atoi(portStr[:dash])
				p2, e2 := strconv.Atoi(portStr[dash+1:])
				if e1 == nil && e2 == nil && p2 >= p1 && p2-p1 <= 100 {
					for p := p1; p <= p2; p++ {
						res[p] = info
					}
				}
				continue
			}
			if p, err := strconv.Atoi(portStr); err == nil && p > 0 {
				res[p] = info
			}
		}
	}
	return res
}

// BuildAncestry walks PPID links from pid up to root (init/launchd/systemd) and returns root-first slice.
func BuildAncestry(pid int, procs map[int]model.ProcessInfo) []model.AncestryNode {
	if pid <= 0 {
		return []model.AncestryNode{}
	}
	var rev []model.AncestryNode
	visited := make(map[int]bool)
	cur := pid
	for i := 0; i < 20 && cur > 0 && !visited[cur]; i++ {
		visited[cur] = true
		p, ok := procs[cur]
		if !ok {
			rev = append(rev, model.AncestryNode{PID: cur, Name: fmt.Sprintf("pid:%d", cur), Kind: "process"})
			break
		}
		kind := ClassifyNodeKind(p.PID, p.Name, p.Command, i == 0)
		rev = append(rev, model.AncestryNode{PID: p.PID, Name: p.Name, Kind: kind})
		if p.PPID <= 0 || p.PPID == cur {
			break
		}
		cur = p.PPID
	}
	// Reverse to root-first order.
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

// ClassifyNodeKind categorizes a process node in an ancestry tree.
func ClassifyNodeKind(pid int, name, command string, isSelf bool) string {
	ln := strings.ToLower(name)
	lc := strings.ToLower(command)
	if pid == 1 || ln == "launchd" || ln == "systemd" || ln == "init" || ln == "wininit.exe" {
		return "init"
	}
	if strings.Contains(ln, "cursor") || strings.Contains(ln, "code") || strings.Contains(ln, "windsurf") ||
		strings.Contains(ln, "zed") || strings.Contains(ln, "intellij") || strings.Contains(ln, "goland") ||
		strings.Contains(ln, "webstorm") || strings.Contains(ln, "pycharm") || strings.Contains(ln, "orca") ||
		strings.Contains(ln, "iterm") || strings.Contains(ln, "terminal") || strings.Contains(ln, "warp") ||
		strings.Contains(ln, "alacritty") || strings.Contains(ln, "kitty") || strings.Contains(ln, "wezterm") ||
		strings.Contains(lc, "visual studio code") {
		return "ide"
	}
	switch ln {
	case "zsh", "bash", "sh", "fish", "pwsh", "powershell", "powershell.exe", "cmd.exe", "tmux", "screen":
		return "shell"
	case "npm", "pnpm", "yarn", "bun", "npx", "cargo", "make", "just", "nodemon", "air", "concurrently", "turbo":
		return "runner"
	}
	if strings.Contains(ln, "docker") || strings.Contains(ln, "containerd") || strings.Contains(ln, "com.docker") {
		return "container"
	}
	if isSelf {
		return "process"
	}
	return "process"
}

// ClassifyCategory classifies a listening port entry for UI filtering/coloring.
func ClassifyCategory(name, command string, port int, docker model.DockerInfo) string {
	if docker.ContainerID != "" {
		return "docker"
	}
	ln := strings.ToLower(name)
	lc := strings.ToLower(command)
	if _, ok := knownServices[port]; ok {
		return "database"
	}
	if strings.Contains(ln, "postgres") || strings.Contains(ln, "redis") || strings.Contains(ln, "mysqld") ||
		strings.Contains(ln, "mongod") || strings.Contains(ln, "clickhouse") || strings.Contains(ln, "ollama") {
		return "database"
	}
	if strings.Contains(lc, "next") || strings.Contains(lc, "vite") || strings.Contains(lc, "webpack") ||
		strings.Contains(lc, "nuxt") || strings.Contains(lc, "astro") || strings.Contains(lc, "http.server") ||
		strings.Contains(lc, "uvicorn") || strings.Contains(lc, "flask") || strings.Contains(lc, "django") ||
		strings.Contains(lc, "nginx") || strings.Contains(lc, "caddy") || port == 3000 || port == 5173 || port == 8080 || port == 8000 {
		return "web"
	}
	if strings.Contains(ln, "node") || strings.Contains(ln, "python") || strings.Contains(ln, "go") ||
		strings.Contains(ln, "ruby") || strings.Contains(ln, "java") || strings.Contains(ln, "deno") || strings.Contains(ln, "bun") {
		return "dev"
	}
	return "system"
}

// IsProtectedProcess returns true for critical OS processes that should not be accidentally killed.
func IsProtectedProcess(pid int, name string) bool {
	if pid <= 1 {
		return true
	}
	ln := strings.ToLower(filepath.Base(name))
	switch ln {
	case "launchd", "systemd", "init", "kernel_task", "windowserver", "loginwindow",
		"csrss.exe", "wininit.exe", "winlogon.exe", "services.exe", "lsass.exe", "smss.exe", "system":
		return true
	}
	return false
}

// DetectOrphan applies heuristics to identify detached/orphan dev & test processes.
func DetectOrphan(p model.ProcessInfo, procs map[int]model.ProcessInfo) (bool, string, string) {
	if p.PID <= 1 || p.Restricted {
		return false, "", ""
	}
	// Only consider processes whose parent is PID 1 (reparented) or missing from the process table.
	parentAlive := false
	if p.PPID > 1 {
		_, parentAlive = procs[p.PPID]
	}
	if p.PPID != 1 && parentAlive {
		return false, "", ""
	}

	lc := strings.ToLower(p.Command)
	ln := strings.ToLower(p.Name)

	switch {
	case strings.Contains(lc, "vitest") || strings.Contains(lc, "jest") || strings.Contains(lc, "mocha") ||
		strings.Contains(lc, "pytest") || strings.Contains(lc, "playwright") || strings.Contains(lc, "cypress"):
		return true, "Detached test runner (parent terminal exited)", "test-runner"
	case strings.Contains(lc, "gradle") && strings.Contains(lc, "daemon"):
		return true, "Detached Gradle daemon", "build-daemon"
	case (strings.Contains(lc, "chrome") || strings.Contains(lc, "chromium")) && strings.Contains(lc, "headless"):
		return true, "Detached headless browser", "browser"
	case strings.Contains(lc, "esbuild") && strings.Contains(lc, "--service"):
		return true, "Detached esbuild service", "bundler"
	case strings.Contains(lc, "next dev") || strings.Contains(lc, "vite") || strings.Contains(lc, "webpack-dev-server") ||
		strings.Contains(lc, "nodemon") || strings.Contains(lc, "uvicorn") || strings.Contains(lc, "flask run"):
		return true, "Detached dev server (parent exited)", "dev-server"
	case strings.Contains(lc, "tsserver") && p.MemoryMB > 100:
		return true, "Detached TypeScript language server", "lsp"
	case (ln == "node" || ln == "python" || ln == "python3" || ln == "ruby") &&
		!strings.Contains(lc, "mcp") && !strings.Contains(lc, "codex") && !strings.Contains(lc, "claude") &&
		p.UptimeSec > 300 && p.MemoryMB > 30:
		return true, "Detached runtime process (reparented to PID 1)", "detached-runtime"
	}
	return false, "", ""
}

// BuildGraph builds the causal topology GraphData from enriched ports and orphans.
func BuildGraph(ports []model.PortEntry, orphans []model.OrphanEntry) model.GraphData {
	nodes := make([]model.GraphNode, 0)
	edges := make([]model.GraphEdge, 0)
	nodeSeen := make(map[string]bool)
	edgeSeen := make(map[string]bool)

	addNode := func(n model.GraphNode) {
		if nodeSeen[n.ID] {
			return
		}
		nodeSeen[n.ID] = true
		nodes = append(nodes, n)
	}
	addEdge := func(src, dst, kind string) {
		if src == "" || dst == "" || src == dst {
			return
		}
		k := src + "->" + dst + ":" + kind
		if edgeSeen[k] {
			return
		}
		edgeSeen[k] = true
		edges = append(edges, model.GraphEdge{Source: src, Target: dst, Kind: kind})
	}

	for _, p := range ports {
		procID := fmt.Sprintf("proc:%d", p.PID)
		if p.PID > 0 {
			addNode(model.GraphNode{
				ID:       procID,
				Type:     "process",
				Label:    fmt.Sprintf("%s :%d", p.ProcessName, p.Port),
				PID:      p.PID,
				MemoryMB: p.MemoryMB,
				IsOrphan: p.IsOrphan,
			})
		}

		portID := fmt.Sprintf("port:%s:%d", p.Protocol, p.Port)
		addNode(model.GraphNode{
			ID:       portID,
			Type:     "port",
			Label:    fmt.Sprintf(":%d", p.Port),
			Protocol: p.Protocol,
			Port:     p.Port,
		})
		if p.PID > 0 {
			addEdge(procID, portID, "listens")
		}

		if p.Git.RepoName != "" {
			repoID := "repo:" + p.Git.RepoName
			addNode(model.GraphNode{
				ID:    repoID,
				Type:  "repo",
				Label: p.Git.RepoName,
				Meta:  map[string]any{"branch": p.Git.Branch, "dirty": p.Git.Dirty},
			})
			if p.PID > 0 {
				addEdge(procID, repoID, "belongs_to")
			}
		}

		if p.Docker.ContainerName != "" {
			dockerID := "docker:" + p.Docker.ContainerName
			addNode(model.GraphNode{
				ID:    dockerID,
				Type:  "docker",
				Label: p.Docker.ContainerName,
				Meta:  map[string]any{"image": p.Docker.Image},
			})
			addEdge(dockerID, portID, "exposes")
		}

		// Link ancestry chain up to nearest IDE/shell/init node (limit clutter).
		if len(p.Ancestry) > 1 {
			prevID := ""
			for i, a := range p.Ancestry {
				var nid string
				if i == len(p.Ancestry)-1 && a.PID == p.PID {
					nid = procID
				} else {
					nid = fmt.Sprintf("proc:%d", a.PID)
					addNode(model.GraphNode{
						ID:    nid,
						Type:  a.Kind,
						Label: a.Name,
						PID:   a.PID,
					})
				}
				if prevID != "" {
					addEdge(prevID, nid, "spawned")
				}
				prevID = nid
			}
		}

		for _, c := range p.Connections {
			svcID := "svc:" + c.RemoteAddr
			addNode(model.GraphNode{
				ID:    svcID,
				Type:  "service",
				Label: fmt.Sprintf("%s %s", c.Service, c.RemoteAddr),
			})
			if p.PID > 0 {
				addEdge(procID, svcID, "connects")
			}
		}
	}

	for _, o := range orphans {
		oid := fmt.Sprintf("proc:%d", o.PID)
		addNode(model.GraphNode{
			ID:       oid,
			Type:     "orphan",
			Label:    fmt.Sprintf("%s (orphan)", o.Name),
			PID:      o.PID,
			MemoryMB: o.MemoryMB,
			IsOrphan: true,
			Meta:     map[string]any{"kind": o.Kind, "reason": o.Reason},
		})
		if o.GitRepo != "" {
			repoID := "repo:" + o.GitRepo
			addNode(model.GraphNode{ID: repoID, Type: "repo", Label: o.GitRepo})
			addEdge(oid, repoID, "belongs_to")
		}
	}

	return model.GraphData{Nodes: nodes, Edges: edges}
}

// FormatUptime turns elapsed seconds into a compact human string like "1h 20m".
func FormatUptime(sec int64) string {
	if sec <= 0 {
		return "0s"
	}
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}
