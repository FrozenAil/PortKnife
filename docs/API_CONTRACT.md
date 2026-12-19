# PortKnife Local HTTP & SSE API Contract (v0.1)

Base URL: `http://127.0.0.1:<port>` (default `portknife ui` binds `127.0.0.1:7777` or next free port).
All JSON responses use `Content-Type: application/json; charset=utf-8`.

## 1. `GET /api/health`
Returns server & platform metadata.
```json
{
  "ok": true,
  "version": "0.1.0",
  "os": "darwin",
  "arch": "arm64",
  "hostname": "MacBook-Pro.local",
  "uptimeSec": 120
}
```

## 2. `GET /api/snapshot`
Returns full current system snapshot for the dashboard & topology graph.
Query params: `?port=3000` (optional filter), `?q=node` (optional search).
```json
{
  "timestamp": "2026-12-20T01:30:00Z",
  "os": "darwin",
  "summary": {
    "totalPorts": 18,
    "tcpPorts": 15,
    "udpPorts": 3,
    "orphanCount": 2,
    "orphanMemoryMB": 412.5,
    "dockerContainerCount": 3,
    "gitRepoCount": 4
  },
  "ports": [
    {
      "protocol": "tcp",
      "address": "127.0.0.1",
      "port": 3000,
      "state": "LISTEN",
      "pid": 48210,
      "processName": "node",
      "command": "node ./node_modules/.bin/next dev -p 3000",
      "user": "frozen",
      "cwd": "/Users/frozen/Projects/webapp",
      "cpuPercent": 1.4,
      "memoryMB": 184.2,
      "startedAt": "2026-12-20T00:10:00Z",
      "uptime": "1h 20m",
      "category": "web",
      "git": {
        "repoRoot": "/Users/frozen/Projects/webapp",
        "repoName": "webapp",
        "branch": "feat/auth",
        "dirty": true
      },
      "docker": {
        "containerId": "",
        "containerName": "",
        "image": "",
        "composeProject": ""
      },
      "ancestry": [
        { "pid": 1, "name": "launchd", "kind": "init" },
        { "pid": 1200, "name": "Cursor", "kind": "ide" },
        { "pid": 1450, "name": "zsh", "kind": "shell" },
        { "pid": 48190, "name": "pnpm", "kind": "runner" },
        { "pid": 48210, "name": "node", "kind": "process" }
      ],
      "connections": [
        { "remoteAddr": "127.0.0.1:5432", "service": "PostgreSQL" },
        { "remoteAddr": "127.0.0.1:6379", "service": "Redis" }
      ],
      "isOrphan": false,
      "protected": false
    }
  ],
  "orphans": [
    {
      "pid": 51204,
      "ppid": 1,
      "name": "node",
      "command": "node /Users/frozen/Projects/api/node_modules/.bin/vitest",
      "reason": "Detached test runner (parent terminal exited)",
      "kind": "test-runner",
      "memoryMB": 268.4,
      "cpuPercent": 0.2,
      "uptime": "3h 14m",
      "cwd": "/Users/frozen/Projects/api",
      "gitRepo": "api",
      "ports": [51204]
    }
  ],
  "graph": {
    "nodes": [
      { "id": "repo:webapp", "type": "repo", "label": "webapp", "meta": { "branch": "feat/auth" } },
      { "id": "proc:1200", "type": "ide", "label": "Cursor", "pid": 1200 },
      { "id": "proc:48210", "type": "process", "label": "node :3000", "pid": 48210, "memoryMB": 184.2, "isOrphan": false },
      { "id": "port:tcp:3000", "type": "port", "label": ":3000", "protocol": "tcp", "port": 3000 },
      { "id": "svc:127.0.0.1:5432", "type": "service", "label": "PostgreSQL :5432" }
    ],
    "edges": [
      { "source": "proc:1200", "target": "proc:48210", "kind": "spawned" },
      { "source": "proc:48210", "target": "port:tcp:3000", "kind": "listens" },
      { "source": "proc:48210", "target": "repo:webapp", "kind": "belongs_to" },
      { "source": "proc:48210", "target": "svc:127.0.0.1:5432", "kind": "connects" }
    ]
  }
}
```

## 3. `GET /api/events` (Server-Sent Events)
Streams real-time snapshots every 2 seconds (or on action completion).
- Event name: `snapshot`
- Data: same JSON object as `GET /api/snapshot`
- Event name: `action`
- Data: `{ "type": "kill|restart|unlock|sweep", "target": "...", "ok": true, "message": "..." }`

## 4. `GET /api/locks?path=<absolute_or_relative_path>`
Finds processes holding open file descriptors / locks on a file or directory.
```json
{
  "path": "/Users/frozen/Projects/webapp/.git/index.lock",
  "exists": true,
  "isDir": false,
  "holders": [
    {
      "pid": 49100,
      "name": "git",
      "command": "git status",
      "user": "frozen",
      "fd": "3w",
      "mode": "write",
      "filePath": "/Users/frozen/Projects/webapp/.git/index.lock",
      "ancestry": [
        { "pid": 1200, "name": "Cursor", "kind": "ide" },
        { "pid": 49100, "name": "git", "kind": "process" }
      ]
    }
  ]
}
```

## 5. `POST /api/kill`
Gracefully (or forcefully) terminates a process or process tree.
Request:
```json
{
  "pid": 48210,
  "tree": true,
  "force": false,
  "graceMs": 3000
}
```
Response:
```json
{
  "ok": true,
  "pid": 48210,
  "killedPids": [48210, 48211],
  "method": "SIGTERM",
  "message": "Terminated process tree (2 processes) gracefully"
}
```

## 6. `POST /api/restart`
Terminates the process holding a port/PID and re-launches its original command in its original CWD.
Request:
```json
{
  "pid": 48210,
  "port": 3000
}
```
Response:
```json
{
  "ok": true,
  "oldPid": 48210,
  "newPid": 55102,
  "command": "node ./node_modules/.bin/next dev -p 3000",
  "cwd": "/Users/frozen/Projects/webapp",
  "message": "Restarted successfully as PID 55102"
}
```

## 7. `POST /api/sweep`
Terminates selected orphan processes (or all detected orphans if `pids` is empty).
Request:
```json
{
  "pids": [51204],
  "force": false
}
```
Response:
```json
{
  "ok": true,
  "sweptCount": 1,
  "freedMemoryMB": 268.4,
  "results": [
    { "pid": 51204, "ok": true, "message": "Terminated gracefully" }
  ]
}
```
