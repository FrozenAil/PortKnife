package model

// HealthResponse matches GET /api/health.
type HealthResponse struct {
	OK        bool   `json:"ok"`
	Version   string `json:"version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Hostname  string `json:"hostname"`
	UptimeSec int64  `json:"uptimeSec"`
}

// Snapshot matches GET /api/snapshot and SSE `snapshot` event data.
type Snapshot struct {
	Timestamp string          `json:"timestamp"`
	OS        string          `json:"os"`
	Summary   SnapshotSummary `json:"summary"`
	Ports     []PortEntry     `json:"ports"`
	Orphans   []OrphanEntry   `json:"orphans"`
	Graph     GraphData       `json:"graph"`
}

// SnapshotSummary holds aggregate metrics for the snapshot.
type SnapshotSummary struct {
	TotalPorts           int     `json:"totalPorts"`
	TCPPorts             int     `json:"tcpPorts"`
	UDPPorts             int     `json:"udpPorts"`
	OrphanCount          int     `json:"orphanCount"`
	OrphanMemoryMB       float64 `json:"orphanMemoryMB"`
	DockerContainerCount int     `json:"dockerContainerCount"`
	GitRepoCount         int     `json:"gitRepoCount"`
}

// PortEntry describes a listening socket and its enriched process/context info.
type PortEntry struct {
	Protocol    string           `json:"protocol"`
	Address     string           `json:"address"`
	Port        int              `json:"port"`
	State       string           `json:"state"`
	PID         int              `json:"pid"`
	ProcessName string           `json:"processName"`
	Command     string           `json:"command"`
	User        string           `json:"user"`
	CWD         string           `json:"cwd"`
	CPUPercent  float64          `json:"cpuPercent"`
	MemoryMB    float64          `json:"memoryMB"`
	StartedAt   string           `json:"startedAt"`
	Uptime      string           `json:"uptime"`
	Category    string           `json:"category"`
	Git         GitInfo          `json:"git"`
	Docker      DockerInfo       `json:"docker"`
	Ancestry    []AncestryNode   `json:"ancestry"`
	Connections []ConnectionInfo `json:"connections"`
	IsOrphan    bool             `json:"isOrphan"`
	Protected   bool             `json:"protected"`
	Restricted  bool             `json:"restricted,omitempty"`
}

// AncestryNode represents one process in the parent-to-child chain.
type AncestryNode struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// GitInfo describes git repository context for a process CWD.
type GitInfo struct {
	RepoRoot string `json:"repoRoot"`
	RepoName string `json:"repoName"`
	Branch   string `json:"branch"`
	Dirty    bool   `json:"dirty"`
}

// DockerInfo describes Docker container mapping metadata if applicable.
type DockerInfo struct {
	ContainerID    string `json:"containerId"`
	ContainerName  string `json:"containerName"`
	Image          string `json:"image"`
	ComposeProject string `json:"composeProject"`
}

// ConnectionInfo describes an outbound local service connection from a process.
type ConnectionInfo struct {
	RemoteAddr string `json:"remoteAddr"`
	Service    string `json:"service"`
}

// OrphanEntry describes a suspected orphan / detached / zombie dev process.
type OrphanEntry struct {
	PID        int     `json:"pid"`
	PPID       int     `json:"ppid"`
	Name       string  `json:"name"`
	Command    string  `json:"command"`
	Reason     string  `json:"reason"`
	Kind       string  `json:"kind"`
	MemoryMB   float64 `json:"memoryMB"`
	CPUPercent float64 `json:"cpuPercent"`
	Uptime     string  `json:"uptime"`
	CWD        string  `json:"cwd"`
	GitRepo    string  `json:"gitRepo"`
	Ports      []int   `json:"ports"`
}

// GraphData contains nodes and edges for the causal topology visualization.
type GraphData struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// GraphNode represents a node in the causal topology graph.
type GraphNode struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Label    string         `json:"label"`
	PID      int            `json:"pid,omitempty"`
	Protocol string         `json:"protocol,omitempty"`
	Port     int            `json:"port,omitempty"`
	MemoryMB float64        `json:"memoryMB,omitempty"`
	IsOrphan bool           `json:"isOrphan,omitempty"`
	Meta     map[string]any `json:"meta,omitempty"`
}

// GraphEdge represents a directed relationship in the causal topology graph.
type GraphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
}

// LockResponse matches GET /api/locks?path=...
type LockResponse struct {
	Path    string       `json:"path"`
	Exists  bool         `json:"exists"`
	IsDir   bool         `json:"isDir"`
	Holders []LockHolder `json:"holders"`
}

// LockHolder describes a process holding an open file descriptor or lock.
type LockHolder struct {
	PID      int            `json:"pid"`
	Name     string         `json:"name"`
	Command  string         `json:"command"`
	User     string         `json:"user"`
	FD       string         `json:"fd"`
	Mode     string         `json:"mode"`
	FilePath string         `json:"filePath"`
	Ancestry []AncestryNode `json:"ancestry"`
}

// KillRequest matches POST /api/kill request body.
type KillRequest struct {
	PID     int  `json:"pid"`
	Tree    bool `json:"tree"`
	Force   bool `json:"force"`
	GraceMs int  `json:"graceMs"`
}

// KillResponse matches POST /api/kill response body.
type KillResponse struct {
	OK         bool   `json:"ok"`
	PID        int    `json:"pid"`
	KilledPIDs []int  `json:"killedPids"`
	Method     string `json:"method"`
	Message    string `json:"message"`
}

// RestartRequest matches POST /api/restart request body.
type RestartRequest struct {
	PID  int `json:"pid"`
	Port int `json:"port"`
}

// RestartResponse matches POST /api/restart response body.
type RestartResponse struct {
	OK      bool   `json:"ok"`
	OldPID  int    `json:"oldPid"`
	NewPID  int    `json:"newPid"`
	Command string `json:"command"`
	CWD     string `json:"cwd"`
	Message string `json:"message"`
}

// SweepRequest matches POST /api/sweep request body.
type SweepRequest struct {
	PIDs  []int `json:"pids"`
	Force bool  `json:"force"`
}

// SweepResult describes the outcome for a single swept orphan process.
type SweepResult struct {
	PID     int    `json:"pid"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// SweepResponse matches POST /api/sweep response body.
type SweepResponse struct {
	OK            bool          `json:"ok"`
	SweptCount    int           `json:"sweptCount"`
	FreedMemoryMB float64       `json:"freedMemoryMB"`
	Results       []SweepResult `json:"results"`
}

// ActionEvent matches SSE `action` event data.
type ActionEvent struct {
	Type    string `json:"type"`
	Target  string `json:"target"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// ProcessInfo is an internal normalized representation of a running OS process.
type ProcessInfo struct {
	PID        int
	PPID       int
	Name       string
	Command    string
	User       string
	CWD        string
	CPUPercent float64
	MemoryMB   float64
	StartedAt  string
	UptimeSec  int64
	Restricted bool
}
