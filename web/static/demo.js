// PortKnife UI — offline DEMO MODE dataset + graph derivation.
// Shapes mirror docs/API_CONTRACT.md exactly so every view renders identically
// against the live Go backend and against this simulator.

import { fmtUptime } from './util.js';

const HOME = '/Users/frozen';
const PRJ = `${HOME}/Projects`;
const minsAgo = (m) => new Date(Date.now() - m * 60000).toISOString();
const A = (pid, name, kind) => ({ pid, name, kind });
const LAUNCHD = A(1, 'launchd', 'init');
const git = (repoName, branch, dirty = false) => ({ repoRoot: `${PRJ}/${repoName}`, repoName, branch, dirty });
const NODOCKER = () => ({ containerId: '', containerName: '', image: '', composeProject: '' });
const PG = { remoteAddr: '127.0.0.1:5432', service: 'PostgreSQL' };
const RD = { remoteAddr: '127.0.0.1:6379', service: 'Redis' };
const MG = { remoteAddr: '127.0.0.1:27017', service: 'MongoDB' };

function entry(o) {
  const { mins = 60, ...rest } = o;
  return {
    protocol: 'tcp', address: '127.0.0.1', state: 'LISTEN', user: 'frozen', cwd: HOME,
    cpuPercent: 0.1, memoryMB: 10, category: 'web', git: null, docker: NODOCKER(),
    connections: [], isOrphan: false, protected: false,
    ...rest,
    startedAt: minsAgo(mins),
  };
}

function seedPorts() {
  const cursor = A(1200, 'Cursor', 'ide');
  const code = A(1310, 'Code', 'ide');
  const nextCmd = 'node ./node_modules/.bin/next dev -p 3000';
  const nextAnc = [LAUNCHD, cursor, A(1450, 'zsh', 'shell'), A(48190, 'pnpm', 'runner'), A(48210, 'node', 'process')];
  return [
    entry({ port: 3000, pid: 48210, processName: 'node', command: nextCmd, cwd: `${PRJ}/webapp`, cpuPercent: 1.4, memoryMB: 184.2, mins: 80,
      category: 'web', git: git('webapp', 'feat/auth', true), ancestry: nextAnc, connections: [PG, RD] }),
    entry({ port: 9229, pid: 48210, processName: 'node', command: nextCmd, cwd: `${PRJ}/webapp`, cpuPercent: 1.4, memoryMB: 184.2, mins: 80,
      category: 'debug', git: git('webapp', 'feat/auth', true), ancestry: nextAnc, connections: [PG, RD] }),
    entry({ port: 6006, pid: 48633, processName: 'node', command: 'node ./node_modules/.bin/storybook dev -p 6006 --no-open', cwd: `${PRJ}/webapp`,
      cpuPercent: 0.6, memoryMB: 312.7, mins: 52, git: git('webapp', 'feat/auth', true),
      ancestry: [LAUNCHD, cursor, A(1452, 'zsh', 'shell'), A(48620, 'pnpm', 'runner'), A(48633, 'node', 'process')] }),
    entry({ port: 5173, pid: 50112, processName: 'node', command: 'node ./node_modules/.bin/vite --port 5173 --strictPort', cwd: `${PRJ}/dashboard`,
      cpuPercent: 0.9, memoryMB: 142.9, mins: 34, git: git('dashboard', 'main'),
      ancestry: [LAUNCHD, code, A(1502, 'zsh', 'shell'), A(50100, 'npm', 'runner'), A(50112, 'node', 'process')], connections: [MG] }),
    entry({ port: 8080, pid: 33021, processName: 'gateway', address: '*', command: '/private/var/folders/dz/T/go-build4182/b001/exe/gateway -addr :8080',
      cwd: `${PRJ}/api-gateway`, cpuPercent: 0.3, memoryMB: 38.6, mins: 245, git: git('api-gateway', 'fix/rate-limit'),
      ancestry: [LAUNCHD, A(902, 'tmux', 'terminal'), A(905, 'zsh', 'shell'), A(33000, 'go', 'runner'), A(33021, 'gateway', 'process')],
      connections: [PG, RD] }),
    entry({ port: 4000, pid: 61420, processName: 'python3.12', command: 'uv run uvicorn app.main:app --reload --port 4000', cwd: `${PRJ}/ml-service`,
      cpuPercent: 3.1, memoryMB: 402.3, mins: 18, git: git('ml-service', 'main', true),
      ancestry: [LAUNCHD, A(1610, 'iTerm2', 'terminal'), A(1622, 'zsh', 'shell'), A(61400, 'uv', 'runner'), A(61420, 'python3.12', 'process')],
      connections: [RD] }),
    entry({ port: 5432, pid: 2210, processName: 'postgres', address: '*', command: 'postgres -c shared_buffers=256MB -c max_connections=200',
      cwd: '/var/lib/postgresql/data', cpuPercent: 0.8, memoryMB: 96.4, mins: 1440 * 2 + 75, category: 'db',
      docker: { containerId: 'a1b2c3d4e5f6', containerName: 'webapp-postgres-1', image: 'postgres:16-alpine', composeProject: 'webapp' },
      ancestry: [LAUNCHD, A(880, 'com.docker.backend', 'docker'), A(2210, 'postgres', 'process')] }),
    entry({ port: 6379, pid: 2244, processName: 'redis-server', address: '*', command: 'redis-server *:6379 --appendonly yes',
      cwd: '/data', cpuPercent: 0.4, memoryMB: 14.8, mins: 1440 * 2 + 74, category: 'db',
      docker: { containerId: 'f6e5d4c3b2a1', containerName: 'webapp-redis-1', image: 'redis:7-alpine', composeProject: 'webapp' },
      ancestry: [LAUNCHD, A(880, 'com.docker.backend', 'docker'), A(2244, 'redis-server', 'process')] }),
    entry({ port: 27017, pid: 1721, processName: 'mongod', command: '/opt/homebrew/opt/mongodb-community/bin/mongod --config /opt/homebrew/etc/mongod.conf',
      cwd: '/', cpuPercent: 0.7, memoryMB: 221.0, mins: 1440 * 6, category: 'db', ancestry: [LAUNCHD, A(1721, 'mongod', 'process')] }),
    entry({ port: 7000, pid: 611, processName: 'ControlCenter', address: '*', command: '/System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter',
      cwd: '/', cpuPercent: 0.2, memoryMB: 58.1, mins: 1440 * 6, category: 'system', protected: true,
      ancestry: [LAUNCHD, A(611, 'ControlCenter', 'process')] }),
    entry({ port: 5353, pid: 382, processName: 'mDNSResponder', protocol: 'udp', address: '*', state: 'UNCONN', user: '_mdnsresponder',
      command: '/usr/sbin/mDNSResponder', cwd: '/', cpuPercent: 0.0, memoryMB: 9.3, mins: 1440 * 6, category: 'system', protected: true,
      ancestry: [LAUNCHD, A(382, 'mDNSResponder', 'process')] }),
    entry({ port: 7777, pid: 70011, processName: 'portknife', command: 'portknife ui --port 7777', cwd: `${PRJ}/portknife`,
      cpuPercent: 0.2, memoryMB: 21.4, mins: 6, category: 'tool', git: git('portknife', 'main'),
      ancestry: [LAUNCHD, A(1800, 'Ghostty', 'terminal'), A(1811, 'zsh', 'shell'), A(70011, 'portknife', 'process')] }),
    entry({ port: 51204, pid: 51204, processName: 'node', command: `node ${PRJ}/api/node_modules/.bin/vitest --ui --api.port 51204`, cwd: `${PRJ}/api`,
      cpuPercent: 0.2, memoryMB: 268.4, mins: 194, category: 'test', isOrphan: true, git: { repoRoot: `${PRJ}/api`, repoName: 'api', branch: 'main', dirty: false },
      ancestry: [LAUNCHD, A(51204, 'node', 'process')] }),
    entry({ port: 9222, pid: 51877, processName: 'Chrome for Testing', command: 'Google Chrome for Testing --headless=new --remote-debugging-port=9222 --user-data-dir=/tmp/puppeteer_dev_profile-x7Qd',
      cwd: `${PRJ}/webapp`, cpuPercent: 1.1, memoryMB: 144.1, mins: 121, category: 'test', isOrphan: true, git: git('webapp', 'feat/auth', true),
      ancestry: [LAUNCHD, A(51877, 'Chrome for Testing', 'process')] }),
  ];
}

function seedOrphans() {
  return [
    { pid: 51204, ppid: 1, name: 'node', command: `node ${PRJ}/api/node_modules/.bin/vitest --ui --api.port 51204`,
      reason: 'Detached test runner (parent terminal exited)', kind: 'test-runner', memoryMB: 268.4, cpuPercent: 0.2, mins: 194, cwd: `${PRJ}/api`, gitRepo: 'api', ports: [51204] },
    { pid: 51877, ppid: 1, name: 'Chrome for Testing', command: 'Google Chrome for Testing --headless=new --remote-debugging-port=9222 --user-data-dir=/tmp/puppeteer_dev_profile-x7Qd',
      reason: 'Headless browser leaked by Puppeteer (test process gone)', kind: 'browser', memoryMB: 144.1, cpuPercent: 1.1, mins: 121, cwd: `${PRJ}/webapp`, gitRepo: 'webapp', ports: [9222] },
    { pid: 47302, ppid: 1, name: 'java', command: 'java -Xmx2048m -Dfile.encoding=UTF-8 -cp gradle-launcher-8.10.jar org.gradle.launcher.daemon.bootstrap.GradleDaemon 8.10',
      reason: 'Idle Gradle daemon — no client connected for 2h 41m', kind: 'daemon', memoryMB: 512.8, cpuPercent: 0.0, mins: 410, cwd: `${HOME}/.gradle/daemon/8.10`, gitRepo: '', ports: [] },
    { pid: 52011, ppid: 1, name: 'node', command: `node ${PRJ}/dashboard/node_modules/jest-worker/build/workers/processChild.js`,
      reason: 'Zombie Jest worker (parent jest exited on SIGINT)', kind: 'test-runner', memoryMB: 98.6, cpuPercent: 0.0, mins: 63, cwd: `${PRJ}/dashboard`, gitRepo: 'dashboard', ports: [] },
    { pid: 53390, ppid: 1, name: 'python3.12', command: 'python -m pytest -n auto --dist loadscope tests/',
      reason: 'pytest-xdist worker orphaned after Ctrl+C', kind: 'test-runner', memoryMB: 61.2, cpuPercent: 0.1, mins: 47, cwd: `${PRJ}/ml-service`, gitRepo: 'ml-service', ports: [] },
  ].map(({ mins, ...o }) => ({ ...o, startedAt: minsAgo(mins) }));
}

const LOCKS = [
  { match: /\.git\/index\.lock$/, resolve: `${PRJ}/webapp/.git/index.lock`, isDir: false, holders: [
    { pid: 49100, name: 'git', command: 'git status --porcelain=v2 --untracked-files=all', user: 'frozen', fd: '3w', mode: 'write',
      ancestry: [A(1200, 'Cursor', 'ide'), A(1288, 'Cursor Helper (Plugin)', 'runner'), A(49100, 'git', 'process')] },
  ] },
  { match: /node_modules\/?$/, resolve: `${PRJ}/webapp/node_modules`, isDir: true, holders: [
    { pid: 48210, name: 'node', command: 'node ./node_modules/.bin/next dev -p 3000', user: 'frozen', fd: 'cwd', mode: 'read',
      sub: 'node_modules/.cache/next', ancestry: [A(1200, 'Cursor', 'ide'), A(1450, 'zsh', 'shell'), A(48190, 'pnpm', 'runner'), A(48210, 'node', 'process')] },
    { pid: 48702, name: 'node', command: 'node ./node_modules/typescript/lib/tsserver.js --useInferredProjectPerProjectRoot', user: 'frozen', fd: '41r', mode: 'read',
      sub: 'node_modules/typescript/lib/lib.dom.d.ts', ancestry: [A(1200, 'Cursor', 'ide'), A(1288, 'Cursor Helper (Plugin)', 'runner'), A(48702, 'node', 'process')] },
    { pid: 48655, name: 'esbuild', command: 'esbuild --service=0.21.5 --ping', user: 'frozen', fd: '12r', mode: 'read',
      sub: 'node_modules/@esbuild/darwin-arm64/bin/esbuild', ancestry: [A(1200, 'Cursor', 'ide'), A(1452, 'zsh', 'shell'), A(48633, 'node', 'process'), A(48655, 'esbuild', 'process')] },
  ] },
  { match: /dev\.sqlite$/, resolve: `${PRJ}/ml-service/dev.sqlite`, isDir: false, holders: [
    { pid: 61420, name: 'python3.12', command: 'uv run uvicorn app.main:app --reload --port 4000', user: 'frozen', fd: '9u', mode: 'read-write',
      ancestry: [A(1610, 'iTerm2', 'terminal'), A(1622, 'zsh', 'shell'), A(61400, 'uv', 'runner'), A(61420, 'python3.12', 'process')] },
    { pid: 62001, name: 'sqlite3', command: 'sqlite3 dev.sqlite', user: 'frozen', fd: '3u', mode: 'read-write',
      ancestry: [A(1610, 'iTerm2', 'terminal'), A(1640, 'zsh', 'shell'), A(62001, 'sqlite3', 'process')] },
  ] },
];

/* ------------------------------- simulator ------------------------------- */
const state = { ports: seedPorts(), orphans: seedOrphans(), dead: new Set(), bootAt: Date.now() };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const jit = (v, amt, min = 0) => Math.max(min, +(v + (Math.random() - 0.5) * amt).toFixed(1));

function tick() {
  const byPid = new Map();
  for (const p of state.ports) {
    if (!byPid.has(p.pid)) byPid.set(p.pid, { cpu: jit(p.cpuPercent, p.cpuPercent > 1 ? 1.6 : 0.4), mem: jit(p.memoryMB, p.memoryMB * 0.012, 1) });
    const v = byPid.get(p.pid);
    p.cpuPercent = v.cpu; p.memoryMB = v.mem;
  }
  for (const o of state.orphans) {
    const v = byPid.get(o.pid);
    if (v) { o.cpuPercent = v.cpu; o.memoryMB = v.mem; } else { o.memoryMB = jit(o.memoryMB, 0.6, 1); }
  }
}

export function demoHealth() {
  return { ok: true, version: '0.1.0-demo', os: 'darwin', arch: 'arm64', hostname: 'MacBook-Pro.local', uptimeSec: Math.round((Date.now() - state.bootAt) / 1000) + 120 };
}

export function demoSnapshot() {
  tick();
  const ports = state.ports.map((p) => ({ ...p, uptime: fmtUptime(p.startedAt) }));
  const orphans = state.orphans.map((o) => ({ ...o, uptime: fmtUptime(o.startedAt) }));
  const repos = new Set([...ports.map((p) => p.git?.repoName), ...orphans.map((o) => o.gitRepo)].filter(Boolean));
  const containers = new Set(ports.map((p) => p.docker?.containerId).filter(Boolean));
  const snap = {
    timestamp: new Date().toISOString(),
    os: 'darwin',
    summary: {
      totalPorts: ports.length,
      tcpPorts: ports.filter((p) => p.protocol === 'tcp').length,
      udpPorts: ports.filter((p) => p.protocol === 'udp').length,
      orphanCount: orphans.length,
      orphanMemoryMB: +orphans.reduce((s, o) => s + o.memoryMB, 0).toFixed(1),
      dockerContainerCount: containers.size,
      gitRepoCount: repos.size,
    },
    ports,
    orphans,
  };
  snap.graph = buildGraph(ports, orphans);
  return JSON.parse(JSON.stringify(snap));
}

function descendantsOf(pid) {
  const out = new Set([pid]);
  for (const p of state.ports) {
    const idx = (p.ancestry || []).findIndex((a) => a.pid === pid);
    if (idx >= 0) p.ancestry.slice(idx).forEach((a) => out.add(a.pid));
  }
  return out;
}

function protectedPid(pid) {
  return pid <= 1 || state.ports.some((p) => p.pid === pid && p.protected);
}

export async function demoKill({ pid, tree = false }) {
  await sleep(380 + Math.random() * 380);
  if (protectedPid(pid)) return { ok: false, pid, killedPids: [], method: 'NONE', message: `Refusing to terminate protected system process (PID ${pid}) — ADR-005` };
  const known = state.ports.some((p) => p.pid === pid) || state.orphans.some((o) => o.pid === pid)
    || state.ports.some((p) => p.ancestry?.some((a) => a.pid === pid))
    || LOCKS.some((l) => l.holders.some((h) => h.pid === pid));
  if (!known || state.dead.has(pid)) return { ok: false, pid, killedPids: [], method: 'NONE', message: `No such process: ${pid}` };
  const victims = tree ? descendantsOf(pid) : new Set([pid]);
  victims.forEach((v) => state.dead.add(v));
  state.ports = state.ports.filter((p) => !victims.has(p.pid) && !(tree && p.ancestry?.some((a) => a.pid === pid)));
  state.orphans = state.orphans.filter((o) => !victims.has(o.pid));
  const killedPids = [...victims];
  return {
    ok: true, pid, killedPids, method: 'SIGTERM',
    message: tree ? `Terminated process tree (${killedPids.length} processes) gracefully` : `Terminated PID ${pid} gracefully (SIGTERM)`,
  };
}

export async function demoRestart({ pid, port }) {
  await sleep(700 + Math.random() * 500);
  if (protectedPid(pid)) return { ok: false, oldPid: pid, newPid: 0, command: '', cwd: '', message: 'Refusing to restart a protected system process' };
  const hits = state.ports.filter((p) => p.pid === pid);
  if (!hits.length) return { ok: false, oldPid: pid, newPid: 0, command: '', cwd: '', message: `No listening process found for PID ${pid}${port ? ` / :${port}` : ''}` };
  const newPid = 55000 + Math.floor(Math.random() * 9000);
  const startedAt = new Date().toISOString();
  for (const p of hits) {
    p.pid = newPid; p.startedAt = startedAt; p.cpuPercent = 6.5; p.memoryMB = +(p.memoryMB * 0.72).toFixed(1);
    p.ancestry = p.ancestry.map((a) => (a.pid === pid ? { ...a, pid: newPid } : a));
  }
  state.dead.add(pid);
  return { ok: true, oldPid: pid, newPid, command: hits[0].command, cwd: hits[0].cwd, message: `Restarted successfully as PID ${newPid}` };
}

export async function demoSweep({ pids = [] }) {
  await sleep(600 + Math.random() * 400);
  const targets = pids.length ? state.orphans.filter((o) => pids.includes(o.pid)) : state.orphans.slice();
  const set = new Set(targets.map((o) => o.pid));
  const freed = targets.reduce((s, o) => s + o.memoryMB, 0);
  state.orphans = state.orphans.filter((o) => !set.has(o.pid));
  state.ports = state.ports.filter((p) => !set.has(p.pid));
  set.forEach((p) => state.dead.add(p));
  return {
    ok: true, sweptCount: targets.length, freedMemoryMB: +freed.toFixed(1),
    results: targets.map((o) => ({ pid: o.pid, ok: true, message: 'Terminated gracefully' })),
  };
}

export async function demoLocks(path) {
  await sleep(260 + Math.random() * 260);
  const raw = String(path || '').trim();
  const norm = raw.startsWith('/') ? raw : `${PRJ}/webapp/${raw.replace(/^\.\//, '')}`;
  const rule = LOCKS.find((l) => l.match.test(raw.replace(/\/$/, '')) || l.match.test(raw));
  if (!rule) return { path: norm, exists: !/nonexist|missing/i.test(raw), isDir: raw.endsWith('/'), holders: [] };
  const root = rule.resolve;
  return {
    path: root, exists: true, isDir: rule.isDir,
    holders: rule.holders.filter((h) => !state.dead.has(h.pid)).map(({ sub, ...h }) => ({
      ...h, filePath: sub ? `${root.replace(/node_modules$/, '')}${sub}` : root,
    })),
  };
}

/* --------------------------- graph derivation ---------------------------- */
// Used by the simulator, and as a fallback when a live snapshot has no graph.
const KIND_TYPE = { init: 'init', ide: 'ide', terminal: 'terminal', shell: 'shell', runner: 'runner', docker: 'docker' };
const portOf = (addr) => +String(addr).split(':').pop();

export function buildGraph(ports = [], orphans = []) {
  const nodes = new Map();
  const edges = new Map();
  const orphanBy = new Map(orphans.map((o) => [o.pid, o]));
  const addE = (source, target, kind) => {
    if (source === target) return;
    const k = `${source}>${target}>${kind}`;
    if (!edges.has(k)) edges.set(k, { source, target, kind });
  };
  const addProc = (n) => {
    const ex = nodes.get(n.id);
    if (!ex) { nodes.set(n.id, n); return; }
    if (n.type === 'process') {
      // process facts win over an ancestor stub, but keep the first port label
      Object.assign(ex, { ...n, label: ex.type === 'process' ? ex.label : n.label });
    }
  };

  for (const p of ports) {
    let chain = p.ancestry?.length ? p.ancestry.slice() : [{ pid: p.pid, name: p.processName, kind: 'process' }];
    if (chain[chain.length - 1].pid !== p.pid) chain.push({ pid: p.pid, name: p.processName, kind: 'process' });
    if (chain.length > 2 && chain[0].kind === 'init') chain = chain.slice(1);
    const orphan = p.isOrphan || orphanBy.has(p.pid);
    chain.forEach((a, i) => {
      const last = i === chain.length - 1;
      addProc(last
        ? { id: `proc:${a.pid}`, type: 'process', label: `${p.processName} :${p.port}`, pid: p.pid, memoryMB: p.memoryMB, isOrphan: orphan, protected: !!p.protected }
        : { id: `proc:${a.pid}`, type: KIND_TYPE[a.kind] || 'process', label: a.name, pid: a.pid });
      if (i > 0) addE(`proc:${chain[i - 1].pid}`, `proc:${a.pid}`, last && orphan ? 'adopted' : 'spawned');
    });
    const pid = `proc:${p.pid}`;
    const portId = `port:${p.protocol}:${p.port}`;
    if (!nodes.has(portId)) nodes.set(portId, { id: portId, type: 'port', label: `:${p.port}`, protocol: p.protocol, port: p.port, pid: p.pid });
    addE(pid, portId, 'listens');
    if (p.git?.repoName) {
      const rid = `repo:${p.git.repoName}`;
      if (!nodes.has(rid)) nodes.set(rid, { id: rid, type: 'repo', label: p.git.repoName, meta: { branch: p.git.branch, dirty: p.git.dirty, repoRoot: p.git.repoRoot } });
      addE(pid, rid, 'belongs_to');
    }
    for (const c of p.connections || []) {
      const sid = `svc:${c.remoteAddr}`;
      if (!nodes.has(sid)) nodes.set(sid, { id: sid, type: 'service', label: `${c.service} :${portOf(c.remoteAddr)}`, meta: { service: c.service, remoteAddr: c.remoteAddr } });
      addE(pid, sid, 'connects');
    }
  }

  for (const o of orphans) {
    const id = `proc:${o.pid}`;
    addProc({ id, type: 'process', label: nodes.get(id)?.label || o.name, pid: o.pid, memoryMB: o.memoryMB, isOrphan: true });
    const parent = `proc:${o.ppid || 1}`;
    if (!nodes.has(parent)) nodes.set(parent, { id: parent, type: 'init', label: o.ppid === 1 || !o.ppid ? 'launchd' : `ppid ${o.ppid}`, pid: o.ppid || 1 });
    addE(parent, id, 'adopted');
    for (const port of o.ports || []) {
      const existing = [...nodes.values()].find((n) => n.type === 'port' && n.port === port);
      const portId = existing?.id || `port:tcp:${port}`;
      if (!existing) nodes.set(portId, { id: portId, type: 'port', label: `:${port}`, protocol: 'tcp', port, pid: o.pid });
      addE(id, portId, 'listens');
    }
    if (o.gitRepo) {
      const rid = `repo:${o.gitRepo}`;
      if (!nodes.has(rid)) nodes.set(rid, { id: rid, type: 'repo', label: o.gitRepo, meta: {} });
      addE(id, rid, 'belongs_to');
    }
  }

  // service nodes that are served by a local listener: link the listener → service
  for (const n of nodes.values()) {
    if (n.type !== 'service') continue;
    const sp = portOf(n.meta?.remoteAddr || n.id);
    const srv = ports.find((p) => p.port === sp && p.protocol === 'tcp');
    if (srv) addE(`proc:${srv.pid}`, n.id, 'serves');
  }

  return { nodes: [...nodes.values()], edges: [...edges.values()] };
}
