// PortKnife UI — application shell: state, views, inspector, surgery actions.

import { api } from './api.js';
import { buildGraph } from './demo.js';
import { Topology } from './graph.js';
import {
  $, $$, esc, icon, toast, copyText, sparkline, fmtMB, fmtPct, fmtUptime, ago, truncate, truncateMid,
  originOf, gitOf, num, debounce, KIND_LABEL,
} from './util.js';

/* ================================ state ================================ */
const VIEWS = ['topology', 'ports', 'locks', 'orphans'];
const S = {
  snap: null,
  health: null,
  view: 'topology',
  filter: 'all',
  query: '',
  sort: { key: 'port', dir: 1 },
  sel: null,
  orphSel: new Set(),
  lock: { path: '', loading: false, result: null, error: null },
  hist: { ports: [], orphMB: [] },
  lastAt: 0,
  pidInfo: new Map(),
  gnodes: new Map(),
  graph: { nodes: [], edges: [] },
  prev: {},
};
let armed = null; // inline two-step confirmation { key, until, timer }
let localActUntil = 0; // suppress SSE echo toasts of our own actions

const topo = new Topology($('#topo'), { onSelect: (id) => (id ? openInspector(id) : closeInspector()) });

/* ============================== bootstrap ============================== */
function hydrateIcons(root = document) {
  $$('[data-icon]', root).forEach((n) => { n.innerHTML = icon(n.dataset.icon, n.classList.contains('empty-glyph') ? 28 : 14); });
}

function init() {
  hydrateIcons();
  $('#refreshBtn').innerHTML = icon('refresh', 15);
  $('.search-ico').innerHTML = icon('search', 14);
  $('#drawerClose').innerHTML = icon('close', 14);
  $('#zIn').innerHTML = icon('plus', 14);
  $('#zOut').innerHTML = icon('minus', 14);
  $('#zFit').innerHTML = icon('fit', 14);
  $('#zReset').innerHTML = icon('layout', 14);
  $('#sweepBtn').innerHTML = `${icon('broom', 14)}<span>Sweep Selected Orphans</span>`;

  api.on('snapshot', applySnapshot).on('action', onServerAction).on('mode', onMode);
  bindUI();
  const setTop = () => document.documentElement.style.setProperty('--drawer-top', `${Math.round($('.tabs').getBoundingClientRect().bottom)}px`);
  new ResizeObserver(setTop).observe(document.body);
  setTop();
  setView(viewFromHash(), false);
  setFilter('all');
  api.start().then((h) => { S.health = h || api.health; renderHost(); });
  setInterval(renderStatus, 1000);
}

/* =============================== snapshot ============================== */
function applySnapshot(snap) {
  if (!snap) return;
  S.snap = snap;
  S.lastAt = Date.now();
  if (api.health) S.health = api.health;
  const ports = snap.ports || [];
  const orphans = snap.orphans || [];
  const info = new Map();
  const slot = (pid) => {
    if (!info.has(pid)) info.set(pid, { cats: new Set(), docker: false, orphan: false, command: '', entries: [], orphanRec: null });
    return info.get(pid);
  };
  for (const p of ports) {
    const i = slot(p.pid);
    i.cats.add(p.category || 'other');
    i.docker ||= !!p.docker?.containerId;
    i.orphan ||= !!p.isOrphan;
    i.command ||= p.command;
    i.entries.push(p);
  }
  for (const o of orphans) {
    const i = slot(o.pid);
    i.orphan = true; i.orphanRec = o; i.command ||= o.command;
  }
  S.pidInfo = info;
  S.graph = snap.graph?.nodes?.length ? snap.graph : buildGraph(ports, orphans);
  S.gnodes = new Map(S.graph.nodes.map((n) => [n.id, n]));
  const alive = new Set(orphans.map((o) => o.pid));
  S.orphSel.forEach((p) => { if (!alive.has(p)) S.orphSel.delete(p); });

  const sum = summaryOf(snap);
  pushHist(S.hist.ports, sum.totalPorts);
  pushHist(S.hist.orphMB, sum.orphanMemoryMB);

  topo.setData(S.graph, { pidInfo: info });
  renderHost();
  renderPulse(sum);
  renderTabs(sum);
  renderTopoStats();
  renderTable();
  renderOrphans();
  if (S.sel) renderInspector();
  renderStatus();
  updateSearchCount();
}

function summaryOf(snap) {
  const s = snap.summary || {};
  const ports = snap.ports || [];
  const orphans = snap.orphans || [];
  return {
    totalPorts: num(s.totalPorts, ports.length),
    tcpPorts: num(s.tcpPorts, ports.filter((p) => p.protocol === 'tcp').length),
    udpPorts: num(s.udpPorts, ports.filter((p) => p.protocol === 'udp').length),
    orphanCount: num(s.orphanCount, orphans.length),
    orphanMemoryMB: num(s.orphanMemoryMB, orphans.reduce((a, o) => a + num(o.memoryMB), 0)),
    dockerContainerCount: num(s.dockerContainerCount),
    gitRepoCount: num(s.gitRepoCount),
  };
}

function pushHist(arr, v) { arr.push(v); if (arr.length > 40) arr.shift(); }

/* ============================== pulse bar ============================== */
function onMode(mode) {
  document.documentElement.dataset.mode = mode;
  const label = { live: 'LIVE · SSE', demo: 'DEMO MODE', connecting: 'CONNECTING' }[mode] || mode;
  $('#connLabel').textContent = label;
  $('#conn').title = mode === 'demo'
    ? 'Backend unreachable — showing simulated data. Run `portknife ui` to go live; reconnect is automatic.'
    : mode === 'live' ? 'Streaming /api/events (Server-Sent Events)' : 'Connecting…';
  if (mode === 'demo') toast('warn', 'DEMO MODE', 'PortKnife backend not reachable — rendering simulated telemetry. Actions are sandboxed.', 5200);
  if (mode === 'live' && S.lastAt) toast('ok', 'LIVE · SSE', 'Connected to portknife backend');
  renderHost();
  renderStatus();
}

function renderHost() {
  const h = S.health || api.health;
  if (!h) return;
  $('#hostOs').innerHTML = `${icon(h.os === 'darwin' ? 'process' : 'cpu', 12)}${esc(h.os || '?')}/${esc(h.arch || '?')}`;
  $('#hostName').innerHTML = `${icon('link', 12)}${esc(h.hostname || 'localhost')}`;
  $('#sbVersion').textContent = `portknife v${h.version || '?'}`;
}

function setMetric(id, value) {
  const n = $(id);
  const s = String(value);
  if (n.textContent !== s) {
    n.textContent = s;
    n.classList.remove('bump'); void n.offsetWidth; n.classList.add('bump');
  }
}

function renderPulse(sum) {
  setMetric('#mPorts', sum.totalPorts);
  $('#mPortsSub').innerHTML = `tcp <b>${sum.tcpPorts}</b> · udp <b>${sum.udpPorts}</b>`;
  $('#mPortsSpark').innerHTML = sparkline(S.hist.ports);
  setMetric('#mOrphans', sum.orphanCount);
  $('#mOrphansSub').innerHTML = `<b>${fmtMB(sum.orphanMemoryMB)}</b> reclaimable`;
  $('#mOrphansSpark').innerHTML = sparkline(S.hist.orphMB);
  $('.m-orphans').classList.toggle('hot', sum.orphanCount > 0);
  setMetric('#mDocker', sum.dockerContainerCount);
  setMetric('#mGit', sum.gitRepoCount);
}

function renderTabs(sum) {
  $('#tcTopo').textContent = S.graph.nodes.length || '';
  $('#tcPorts').textContent = sum.totalPorts || '';
  $('#tcOrphans').textContent = sum.orphanCount || '';
  const lh = S.lock.result?.holders?.length;
  $('#tcLocks').textContent = lh ? lh : '';
}

function renderStatus() {
  const m = api.mode;
  $('#sbMode').innerHTML = `<i class="sb-dot ${m}"></i>${m === 'live' ? 'live · /api/events' : m === 'demo' ? 'demo · simulated' : 'connecting'}`;
  $('#sbTick').textContent = `last snapshot ${ago(S.lastAt)}`;
  $('#sbLatency').textContent = api.lastLatency != null ? `rtt ${api.lastLatency}ms` : '';
  $('#conn').classList.toggle('stale', !!S.lastAt && Date.now() - S.lastAt > 6500);
}

/* ================================ views ================================ */
function viewFromHash() {
  const v = location.hash.replace(/^#\/?/, '');
  return VIEWS.includes(v) ? v : 'topology';
}

function setView(v, push = true) {
  if (!VIEWS.includes(v)) return;
  S.view = v;
  document.body.dataset.view = v;
  VIEWS.forEach((name) => { $(`#view-${name}`).hidden = name !== v; });
  $$('.tab').forEach((t) => {
    const on = t.dataset.view === v;
    t.classList.toggle('on', on);
    t.setAttribute('aria-selected', on);
  });
  if (push && location.hash !== `#/${v}`) history.replaceState(null, '', `#/${v}`);
  if (v === 'topology') requestAnimationFrame(() => { if (!topo.fitted && topo.visible.size) { topo.fit(false); topo.fitted = true; } });
  if (v === 'locks') setTimeout(() => $('#lockPath').focus(), 30);
  updateSearchCount();
}

function setFilter(f) {
  S.filter = f;
  $$('.seg').forEach((b) => { const on = b.dataset.filter === f; b.classList.toggle('on', on); b.setAttribute('aria-checked', on); });
  topo.setFilter(f);
  renderTopoStats();
  renderTable();
  updateSearchCount();
}

function renderTopoStats() {
  const n = S.graph.nodes.length; const e = S.graph.edges.length; const v = topo.visible.size;
  $('#topoStats').innerHTML = `<b>${v}</b>${v !== n ? `/${n}` : ''} nodes · <b>${e}</b> edges · filter <b>${esc(S.filter)}</b>`;
}

/* ============================ port table ============================= */
const CAT_FILTER = {
  all: () => true,
  web: (p) => p.category === 'web',
  db: (p) => p.category === 'db',
  orphans: (p) => p.isOrphan || S.pidInfo.get(p.pid)?.orphan,
  docker: (p) => !!p.docker?.containerId,
};

function rowMatches(p) {
  if (!S.query) return true;
  const g = gitOf(p);
  const hay = `${p.port} ${p.protocol} ${p.pid} ${p.processName} ${p.command} ${p.cwd} ${g?.repoName || ''} ${g?.branch || ''} ${originOf(p).label} ${p.docker?.containerName || ''} ${p.category}`.toLowerCase();
  return hay.includes(S.query);
}

const SORTERS = {
  port: (p) => p.port,
  process: (p) => (p.processName || '').toLowerCase(),
  origin: (p) => originOf(p).label.toLowerCase(),
  repo: (p) => gitOf(p)?.repoName?.toLowerCase() || '~',
  mem: (p) => num(p.memoryMB),
  cpu: (p) => num(p.cpuPercent),
  uptime: (p) => Date.now() - (Date.parse(p.startedAt) || Date.now()),
};

function visiblePorts() {
  const rows = (S.snap?.ports || []).filter((p) => (CAT_FILTER[S.filter] || CAT_FILTER.all)(p) && rowMatches(p));
  const f = SORTERS[S.sort.key] || SORTERS.port;
  return rows.sort((a, b) => {
    const x = f(a); const y = f(b);
    return (x < y ? -1 : x > y ? 1 : a.port - b.port) * S.sort.dir;
  });
}

function renderTable() {
  if (!S.snap) return;
  const rows = visiblePorts();
  const all = S.snap.ports || [];
  const maxMem = Math.max(1, ...all.map((p) => num(p.memoryMB)));
  $$('#ptable th[data-sort]').forEach((th) => {
    th.classList.toggle('sorted', th.dataset.sort === S.sort.key);
    th.dataset.dir = th.dataset.sort === S.sort.key ? (S.sort.dir > 0 ? 'asc' : 'desc') : '';
    th.setAttribute('aria-sort', th.dataset.sort === S.sort.key ? (S.sort.dir > 0 ? 'ascending' : 'descending') : 'none');
  });
  $('#portsSub').innerHTML = `<b>${rows.length}</b> of ${all.length} sockets · sorted by <b>${esc(S.sort.key)}</b> ${S.sort.dir > 0 ? '↑' : '↓'}${S.query ? ` · query “${esc(S.query)}”` : ''}`;
  $('#ptEmpty').hidden = rows.length > 0;
  $('#ptbody').innerHTML = rows.map((p) => {
    const o = originOf(p);
    const g = gitOf(p);
    const memPct = Math.min(100, (num(p.memoryMB) / maxMem) * 100);
    const cpu = num(p.cpuPercent);
    const prot = !!p.protected;
    return `<tr class="${p.isOrphan ? 'row-orphan' : ''}${prot ? ' row-protected' : ''}" data-node="proc:${p.pid}" data-row="1">
      <td class="num c-port">
        <span class="proto proto-${esc(p.protocol)}">${esc(String(p.protocol).toUpperCase())}</span><span class="portnum">:${p.port}</span>
        <div class="addr">${esc(p.address || '*')} · <span class="cat cat-${esc(p.category)}">${esc(p.category || '—')}</span></div>
      </td>
      <td class="c-proc">
        <div class="proc"><b>${esc(p.processName)}</b><span class="pid">${p.pid}</span>${p.isOrphan ? '<span class="tag tag-orphan">ORPHAN</span>' : ''}${prot ? `<span class="tag tag-protected">${icon('lock', 10)}PROTECTED</span>` : ''}</div>
        <div class="cmd" title="${esc(p.command)}">${esc(truncate(p.command, 64))}</div>
      </td>
      <td class="c-origin"><span class="origin o-${o.key}">${esc(o.label)}</span><div class="sub">${esc(o.detail || '')}</div></td>
      <td class="c-repo">${g ? `<span class="repo">${icon('repo', 12)}${esc(g.repoName)}</span><div class="sub">${esc(g.branch || '')}${g.dirty ? ' <i class="dirty" title="uncommitted changes">●</i>' : ''}</div>` : '<span class="muted">—</span>'}</td>
      <td class="num c-mem">${fmtMB(p.memoryMB)}<div class="micro"><i style="width:${memPct.toFixed(1)}%"></i></div></td>
      <td class="num c-cpu ${cpu > 50 ? 'hot' : cpu > 10 ? 'warm' : ''}">${fmtPct(cpu)}</td>
      <td class="num c-up">${esc(p.uptime || fmtUptime(p.startedAt))}</td>
      <td class="acts">
        ${actBtn('kill', 'Kill', 'skull', { pid: p.pid, disabled: prot }, 'btn-sm btn-ghost-danger')}
        ${actBtn('restart', 'Restart', 'restart', { pid: p.pid, port: p.port, disabled: prot || !!p.docker?.containerId }, 'btn-sm btn-ghost')}
        <button class="btn btn-sm btn-ghost" data-act="inspect" data-pid="${p.pid}" data-port="${p.port}" title="Open Surgical Inspector">${icon('search', 12)}<span>Inspect</span></button>
      </td>
    </tr>`;
  }).join('');
}

/* ============================== inline confirm ============================== */
function actKey(act, d) { return `${act}:${d.pid ?? ''}${d.port ? `:${d.port}` : ''}`; }

function actBtn(act, label, ico, d, cls = '') {
  const key = actKey(act, d);
  const on = armed && armed.key === key && Date.now() < armed.until;
  return `<button class="btn ${cls}${on ? ' armed' : ''}" data-act="${act}" data-key="${esc(key)}" data-label="${esc(label)}" data-pid="${d.pid ?? ''}"${d.port ? ` data-port="${d.port}"` : ''}${d.disabled ? ' disabled' : ''}${d.title ? ` title="${esc(d.title)}"` : ''}>${icon(ico, 12)}<span>${on ? `Confirm ${esc(label)}?` : esc(label)}</span></button>`;
}

function syncArmedDom() {
  $$('[data-key]').forEach((b) => {
    const on = !!armed && b.dataset.key === armed.key;
    b.classList.toggle('armed', on);
    const span = b.querySelector('span') || b;
    span.textContent = on ? `Confirm ${b.dataset.label}?` : b.dataset.label;
  });
}

function disarm() { if (armed) { clearTimeout(armed.timer); armed = null; syncArmedDom(); } }

async function handleAct(btn) {
  const act = btn.dataset.act;
  const pid = num(btn.dataset.pid, NaN);
  const port = btn.dataset.port ? num(btn.dataset.port) : undefined;
  if (act === 'inspect') { openInspector(`proc:${pid}`); return; }
  const key = btn.dataset.key;
  if (!armed || armed.key !== key || Date.now() > armed.until) {
    disarm();
    armed = { key, until: Date.now() + 3500, timer: setTimeout(disarm, 3500) };
    syncArmedDom();
    return;
  }
  disarm();
  localActUntil = Date.now() + 30000;
  btn.classList.add('busy'); btn.disabled = true;
  try {
    if (act === 'kill' || act === 'tree' || act === 'unlock') await doKill(pid, act);
    else if (act === 'unlockall') await doUnlockAll();
    else if (act === 'restart') await doRestart(pid, port);
    else if (act === 'sweep') await doSweep([...S.orphSel]);
    else if (act === 'sweep1') await doSweep([pid]);
  } catch (e) {
    toast('err', 'Surgery failed', e.message || String(e));
  } finally {
    btn.classList.remove('busy'); btn.disabled = false;
    localActUntil = Date.now() + 2500;
  }
}

async function refresh(silent = true) {
  try {
    const snap = await api.snapshot();
    applySnapshot(snap);
    if (!silent) toast('info', 'Snapshot refreshed', `${(snap.ports || []).length} sockets · ${api.lastLatency}ms`, 1800);
  } catch (e) {
    if (!silent) toast('err', 'Refresh failed', e.message);
  }
}

async function doKill(pid, act) {
  const r = await api.kill({ pid, tree: act === 'tree', force: false, graceMs: 3000 });
  const title = act === 'tree' ? 'Kill Tree' : act === 'unlock' ? 'Lock released' : 'Graceful Kill';
  if (r?.ok) {
    const n = r.killedPids?.length || 1;
    toast('ok', `${title} · PID ${pid}`, `${r.message || 'Terminated'}${n > 1 ? ` · ${n} pids` : ''}`);
    const gone = new Set([pid, ...(r.killedPids || [])].map((x) => `proc:${x}`));
    if (S.sel && gone.has(S.sel)) closeInspector();
  } else {
    toast('err', `${title} refused · PID ${pid}`, r?.message || 'Unknown error');
  }
  await refresh();
  if (act === 'unlock' && S.lock.path) await scanLocks(S.lock.path, true);
}

async function doUnlockAll() {
  const holders = S.lock.result?.holders || [];
  let ok = 0;
  for (const h of holders) {
    try { const r = await api.kill({ pid: h.pid, tree: false, force: false, graceMs: 3000 }); if (r?.ok) ok++; } catch { /* reported below */ }
  }
  toast(ok === holders.length ? 'ok' : 'warn', `Released ${ok}/${holders.length} holders`, S.lock.path);
  await refresh();
  await scanLocks(S.lock.path, true);
}

async function doRestart(pid, port) {
  const r = await api.restart({ pid, port });
  if (r?.ok) {
    toast('ok', `Free & Restart${port ? ` · :${port}` : ''}`, `${r.message || 'Restarted'} · PID ${r.oldPid} → ${r.newPid}`);
    if (S.sel === `proc:${pid}` || S.sel === `proc:${r.oldPid}`) S.sel = `proc:${r.newPid}`;
  } else {
    toast('err', 'Restart failed', r?.message || 'Unknown error');
  }
  await refresh();
  if (S.sel) { topo.select(S.sel); renderInspector(); }
}

async function doSweep(pids) {
  if (!pids.length) return;
  const r = await api.sweep({ pids, force: false });
  if (!r) throw new Error('Empty sweep response');
  const failed = (r.results || []).filter((x) => !x.ok);
  S.orphSel.clear();
  const box = $('#sweepResult');
  box.hidden = false;
  box.className = `sweep-result ${failed.length ? 'partial' : 'ok'}`;
  box.innerHTML = `<div class="sr-ico">${icon(failed.length ? 'warn' : 'check', 18)}</div>
    <div class="sr-main"><div class="sr-freed"><span id="srMB">0.0</span><small>MB freed</small></div>
    <div class="sr-sub">${r.sweptCount} process${r.sweptCount === 1 ? '' : 'es'} swept${failed.length ? ` · ${failed.length} failed: ${failed.map((f) => `${f.pid} (${esc(f.message)})`).join(', ')}` : ' · all terminated gracefully'}</div></div>
    <div class="sr-list">${(r.results || []).map((x) => `<span class="sr-pid ${x.ok ? 'ok' : 'bad'}">${x.pid}</span>`).join('')}</div>`;
  countUp($('#srMB'), num(r.freedMemoryMB));
  toast(failed.length ? 'warn' : 'ok', `Swept ${r.sweptCount} orphan${r.sweptCount === 1 ? '' : 's'}`, `Freed ${fmtMB(r.freedMemoryMB)} of memory`);
  await refresh();
}

function countUp(node, to, ms = 900) {
  const t0 = performance.now();
  const step = (t) => {
    const k = Math.min(1, (t - t0) / ms);
    const e = 1 - (1 - k) ** 3;
    node.textContent = (to * e).toFixed(1);
    if (k < 1) requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
}

function onServerAction(a) {
  if (!a || Date.now() < localActUntil) return;
  toast(a.ok ? 'info' : 'err', `${String(a.type || 'action').toUpperCase()} · ${a.target ?? ''}`, a.message || '', 3000);
}

/* ============================== inspector ============================== */
function openInspector(id) {
  if (!id) return;
  S.sel = id;
  topo.select(id, { center: S.view === 'topology' });
  document.body.classList.add('drawer-open');
  $('#drawer').setAttribute('aria-hidden', 'false');
  renderInspector();
}

function closeInspector() {
  S.sel = null;
  topo.select(null);
  document.body.classList.remove('drawer-open');
  $('#drawer').setAttribute('aria-hidden', 'true');
}

function crumbs(anc, { severed = false } = {}) {
  if (!anc?.length) return '<span class="muted">no ancestry recorded</span>';
  return `<div class="crumbs">${anc.map((a, i) => {
    const last = i === anc.length - 1;
    const sep = i ? (severed && last ? `<span class="crumb-sep severed" title="Parent exited — process re-parented to init">${icon('scissors', 12)}</span>` : '<span class="crumb-sep">›</span>') : '';
    const known = S.gnodes.has(`proc:${a.pid}`);
    return `${sep}<button class="crumb k-${esc(a.kind)}${last ? ' last' : ''}" ${known ? `data-node="proc:${a.pid}"` : 'disabled'} title="${esc(KIND_LABEL[a.kind] || a.kind)} · PID ${a.pid}"><span>${esc(a.name)}</span><small>${a.pid}</small></button>`;
  }).join('')}</div>`;
}

function bar(pct, cls = '') {
  return `<div class="meter ${cls}"><i style="width:${Math.max(1, Math.min(100, pct)).toFixed(1)}%"></i></div>`;
}

function kv(label, value, extra = '') { return `<div class="kv-k">${label}</div><div class="kv-v">${value}${extra}</div>`; }

function copyBtn(text, title = 'Copy') { return `<button class="icon-btn icon-btn-sm" data-copy="${esc(text)}" title="${esc(title)}" aria-label="${esc(title)}">${icon('copy', 12)}</button>`; }

function section(title, body, cls = '') { return `<section class="insp-sec ${cls}"><h4>${title}</h4>${body}</section>`; }

function renderInspector() {
  const body = $('#drawerBody');
  const id = S.sel;
  if (!id) { body.innerHTML = ''; return; }
  const n = S.gnodes.get(id);
  let html;
  if (!n) {
    const pid = id.startsWith('proc:') ? id.slice(5) : '';
    html = `<div class="insp-gone">${icon('ghost', 28)}<h3>Process exited</h3><p class="muted">${pid ? `PID ${esc(pid)}` : esc(id)} is no longer present in the latest snapshot.</p></div>`;
  } else if (n.type === 'port') {
    const entry = (S.snap?.ports || []).find((p) => p.port === n.port && (!n.protocol || p.protocol === n.protocol));
    html = processInspector(entry?.pid ?? n.pid, n.port);
  } else if (n.type === 'repo') html = repoInspector(n);
  else if (n.type === 'service') html = serviceInspector(n);
  else {
    const info = S.pidInfo.get(n.pid);
    html = info ? processInspector(n.pid) : ancestorInspector(n);
  }
  // keep scroll position across live re-renders
  const st = body.scrollTop;
  body.innerHTML = html;
  body.scrollTop = st;
}

function processInspector(pid, focusPort) {
  const info = S.pidInfo.get(pid);
  if (!info) return `<div class="insp-gone">${icon('ghost', 28)}<h3>Process exited</h3><p class="muted">PID ${esc(pid)} is no longer present.</p></div>`;
  const e = info.entries.find((p) => p.port === focusPort) || info.entries[0];
  const o = info.orphanRec;
  const name = e?.processName || o?.name || 'process';
  const cmd = e?.command || o?.command || '';
  const cwd = e?.cwd || o?.cwd || '';
  const prot = info.entries.some((p) => p.protected);
  const isOrphan = info.orphan;
  const g = gitOf(e) || gitOf(o);
  const anc = e?.ancestry?.length ? e.ancestry : (o ? [{ pid: o.ppid || 1, name: 'launchd', kind: 'init' }, { pid, name, kind: 'process' }] : []);
  const mem = num(e?.memoryMB ?? o?.memoryMB);
  const cpu = num(e?.cpuPercent ?? o?.cpuPercent);
  const maxMem = Math.max(1, ...(S.snap?.ports || []).map((p) => num(p.memoryMB)), ...(S.snap?.orphans || []).map((x) => num(x.memoryMB)));
  const origin = e ? originOf(e) : { key: 'orphan', label: 'Orphan' };
  const docker = e?.docker?.containerId ? e.docker : null;
  const conns = e?.connections || [];
  const portsHtml = info.entries.map((p) => `<button class="pchip${p.port === focusPort ? ' on' : ''}" data-node="port:${esc(p.protocol)}:${p.port}"><span class="proto proto-${esc(p.protocol)}">${esc(p.protocol.toUpperCase())}</span>:${p.port}<small>${esc(p.address)}</small></button>`).join('')
    || (o?.ports || []).map((p) => `<span class="pchip">:${p}</span>`).join('') || '<span class="muted">none</span>';
  const badges = [
    e ? `<span class="badge b-state">${esc(e.state || 'LISTEN')}</span>` : '',
    `<span class="badge b-origin o-${origin.key}">${esc(origin.label)}</span>`,
    isOrphan ? '<span class="badge b-orphan">ORPHAN</span>' : '',
    prot ? `<span class="badge b-protected">${icon('lock', 10)}PROTECTED</span>` : '',
    docker ? '<span class="badge b-docker">DOCKER</span>' : '',
    ...[...info.cats].filter((c) => c && c !== 'other').map((c) => `<span class="badge b-cat">${esc(c)}</span>`),
  ].join('');

  const canRestart = !prot && info.entries.length > 0 && !docker;
  const p0 = e?.port;
  return `
    <div class="insp-head">
      <div class="insp-ico t-process${isOrphan ? ' is-orphan' : ''}">${icon('process', 20)}</div>
      <div class="insp-id">
        <div class="insp-title">${esc(name)}${p0 ? `<span class="insp-port">:${p0}</span>` : ''}</div>
        <div class="insp-pid">PID <b>${pid}</b>${e?.user ? ` · ${esc(e.user)}` : ''}${o?.ppid ? ` · PPID ${o.ppid}` : ''}</div>
        <div class="badges">${badges}</div>
      </div>
    </div>
    ${section('Causal Lineage', crumbs(anc, { severed: isOrphan }), 'sec-lineage')}
    ${isOrphan && o?.reason ? `<div class="callout callout-warn">${icon('warn', 14)}<div><b>Why it's an orphan</b><br>${esc(o.reason)}</div></div>` : ''}
    ${section('Command', `<div class="codeblock"><code>${esc(cmd)}</code>${copyBtn(cmd, 'Copy command')}</div>`)}
    ${section('Vitals', `<div class="vitals">
        <div class="vital"><span class="v-k">${icon('cpu', 12)}CPU</span><span class="v-v">${fmtPct(cpu)}</span>${bar(cpu, cpu > 50 ? 'hot' : '')}</div>
        <div class="vital"><span class="v-k">${icon('process', 12)}Memory</span><span class="v-v">${fmtMB(mem)}</span>${bar((mem / maxMem) * 100, 'mem')}</div>
        <div class="vital"><span class="v-k">${icon('restart', 12)}Uptime</span><span class="v-v">${esc(e?.uptime || o?.uptime || fmtUptime(e?.startedAt || o?.startedAt))}</span><div class="v-s">${e?.startedAt ? esc(new Date(e.startedAt).toLocaleString()) : ''}</div></div>
      </div>`)}
    ${section('Context', `<div class="kv">
        ${kv('CWD', `<code title="${esc(cwd)}">${esc(truncateMid(cwd, 40) || '—')}</code>`, cwd ? copyBtn(cwd, 'Copy CWD') : '')}
        ${kv('Git', g ? `<button class="repo-badge" data-node="repo:${esc(g.repoName)}">${icon('repo', 12)}${esc(g.repoName)}</button>${g.branch ? `<span class="branch">${esc(g.branch)}</span>` : ''}${g.dirty ? '<span class="dirty-tag">● dirty</span>' : ''}` : '<span class="muted">not in a repository</span>')}
        ${kv('Listening', `<div class="pchips">${portsHtml}</div>`)}
        ${docker ? kv('Container', `<code>${esc(docker.containerName)}</code><span class="muted"> ${esc(docker.image)}</span><div class="muted small">${esc(docker.containerId.slice(0, 12))}${docker.composeProject ? ` · compose ${esc(docker.composeProject)}` : ''}</div>`) : ''}
      </div>`)}
    ${section(`Connected Services <span class="count">${conns.length}</span>`, conns.length ? `<div class="svc-list">${conns.map((c) => `
        <button class="svc-row" data-node="svc:${esc(c.remoteAddr)}"><span class="svc-ico">${icon('service', 14)}</span><b>${esc(c.service || 'unknown')}</b><code>${esc(c.remoteAddr)}</code><span class="svc-arrow">${icon('arrow', 12)}</span></button>`).join('')}</div>` : '<div class="muted small">No local DB / cache connections detected.</div>')}
    ${section('Surgery', `
      ${prot ? `<div class="callout callout-danger">${icon('lock', 14)}<div><b>Protected system process</b><br>Termination is blocked by policy (ADR-005).</div></div>` : ''}
      <div class="surgery">
        ${actBtn('kill', 'Graceful Kill', 'skull', { pid, disabled: prot, title: 'SIGTERM → 3s grace → escalate' }, 'btn-danger')}
        ${actBtn('tree', 'Kill Tree', 'tree', { pid, disabled: prot, title: 'Terminate this process and all descendants' }, 'btn-danger-outline')}
        ${actBtn('restart', 'Free & Restart', 'restart', { pid, port: p0, disabled: !canRestart, title: docker ? 'Restart containers via docker compose' : 'Kill, then relaunch original command in original CWD' }, 'btn-primary')}
      </div>
      <div class="muted small surgery-note">Two-step confirm · click again within 3.5s · SIGTERM with 3000ms grace</div>`, 'sec-surgery')}`;
}

function ancestorInspector(n) {
  const desc = [...topo.walk(n.id, topo.out)].filter((x) => x !== n.id).map((x) => S.gnodes.get(x)).filter((x) => x?.type === 'process');
  const anc = [...topo.walk(n.id, topo.inn)].map((x) => S.gnodes.get(x)).filter(Boolean).reverse();
  const isRoot = n.pid != null && n.pid <= 1;
  return `
    <div class="insp-head">
      <div class="insp-ico t-${esc(n.type)}">${icon(n.type, 20)}</div>
      <div class="insp-id">
        <div class="insp-title">${esc(n.label)}</div>
        <div class="insp-pid">PID <b>${esc(n.pid ?? '?')}</b> · ${esc(KIND_LABEL[n.type] || n.type)}</div>
        <div class="badges"><span class="badge b-cat">${desc.length} descendant process${desc.length === 1 ? '' : 'es'}</span></div>
      </div>
    </div>
    ${anc.length > 1 ? section('Causal Lineage', crumbs(anc.map((a) => ({ pid: a.pid, name: a.label, kind: a.type })))) : ''}
    ${section('Spawned Processes', desc.length ? `<div class="svc-list">${desc.map((d) => `<button class="svc-row" data-node="${esc(d.id)}"><span class="svc-ico">${icon('process', 14)}</span><b>${esc(d.label)}</b><code>PID ${d.pid}${d.memoryMB != null ? ` · ${fmtMB(d.memoryMB)}` : ''}</code><span class="svc-arrow">${icon('arrow', 12)}</span></button>`).join('')}</div>` : '<div class="muted small">No tracked descendants.</div>')}
    ${section('Surgery', isRoot
    ? `<div class="callout callout-danger">${icon('lock', 14)}<div><b>Init process</b><br>PID ${esc(n.pid)} can never be terminated.</div></div>`
    : `<div class="surgery">${actBtn('tree', `Kill Tree (${desc.length + 1})`, 'tree', { pid: n.pid }, 'btn-danger')}${actBtn('kill', 'Graceful Kill', 'skull', { pid: n.pid }, 'btn-danger-outline')}</div>
       <div class="muted small surgery-note">Killing an origin takes every listener it spawned down with it.</div>`, 'sec-surgery')}`;
}

function repoInspector(n) {
  const procs = (topo.inn.get(n.id) || []).map((x) => S.gnodes.get(x)).filter(Boolean);
  const entry = (S.snap?.ports || []).find((p) => gitOf(p)?.repoName === n.label);
  const g = entry ? gitOf(entry) : { branch: n.meta?.branch, dirty: n.meta?.dirty, repoRoot: n.meta?.repoRoot };
  return `
    <div class="insp-head">
      <div class="insp-ico t-repo">${icon('repo', 20)}</div>
      <div class="insp-id">
        <div class="insp-title">${esc(n.label)}</div>
        <div class="insp-pid">git repository</div>
        <div class="badges">${g?.branch ? `<span class="badge b-branch">${icon('repo', 10)}${esc(g.branch)}</span>` : ''}${g?.dirty ? '<span class="badge b-orphan">● dirty</span>' : '<span class="badge b-ok">clean</span>'}</div>
      </div>
    </div>
    ${g?.repoRoot ? section('Root', `<div class="codeblock"><code>${esc(g.repoRoot)}</code>${copyBtn(g.repoRoot)}</div>`) : ''}
    ${section(`Live Processes <span class="count">${procs.length}</span>`, `<div class="svc-list">${procs.map((d) => `<button class="svc-row" data-node="${esc(d.id)}"><span class="svc-ico">${icon('process', 14)}</span><b>${esc(d.label)}</b><code>PID ${d.pid}</code><span class="svc-arrow">${icon('arrow', 12)}</span></button>`).join('')}</div>`)}`;
}

function serviceInspector(n) {
  const ins = (topo.inn.get(n.id) || []).map((x) => S.gnodes.get(x)).filter(Boolean);
  const edges = S.graph.edges.filter((e) => e.target === n.id);
  const servers = edges.filter((e) => e.kind === 'serves').map((e) => S.gnodes.get(e.source)).filter(Boolean);
  const clients = ins.filter((x) => !servers.includes(x));
  const row = (d) => `<button class="svc-row" data-node="${esc(d.id)}"><span class="svc-ico">${icon('process', 14)}</span><b>${esc(d.label)}</b><code>PID ${d.pid}</code><span class="svc-arrow">${icon('arrow', 12)}</span></button>`;
  return `
    <div class="insp-head">
      <div class="insp-ico t-service">${icon('service', 20)}</div>
      <div class="insp-id">
        <div class="insp-title">${esc(n.meta?.service || n.label)}</div>
        <div class="insp-pid"><code>${esc(n.meta?.remoteAddr || n.id.replace(/^svc:/, ''))}</code></div>
        <div class="badges"><span class="badge b-cat">${clients.length} client${clients.length === 1 ? '' : 's'}</span></div>
      </div>
    </div>
    ${section('Served By', servers.length ? `<div class="svc-list">${servers.map(row).join('')}</div>` : '<div class="muted small">External or untracked listener.</div>')}
    ${section(`Connected Clients <span class="count">${clients.length}</span>`, `<div class="svc-list">${clients.map(row).join('')}</div>`)}`;
}

/* ============================== lock surgeon ============================== */
async function scanLocks(path, quiet = false) {
  const p = String(path || '').trim();
  if (!p) { $('#lockPath').focus(); return; }
  S.lock = { path: p, loading: true, result: S.lock.path === p ? S.lock.result : null, error: null };
  $('#lockPath').value = p;
  renderLocks();
  try {
    const r = await api.locks(p);
    S.lock = { path: p, loading: false, result: r, error: null };
    if (!quiet) {
      const n = r?.holders?.length || 0;
      toast(n ? 'warn' : 'ok', n ? `${n} process${n === 1 ? '' : 'es'} holding path` : 'Path is free', truncateMid(r?.path || p, 70), 2600);
    }
  } catch (e) {
    S.lock = { path: p, loading: false, result: null, error: e.message };
  }
  renderLocks();
  if (S.snap) renderTabs(summaryOf(S.snap));
}

function MODE_CLS(m) {
  const s = String(m).toLowerCase();
  if (/read-write|rw|^\d*u$/.test(s)) return 'rw';
  if (/write|^\d*w$/.test(s)) return 'write';
  return 'read';
}

function renderLocks() {
  const box = $('#lockResult');
  const { loading, result: r, error, path } = S.lock;
  if (!path) {
    box.innerHTML = `<div class="lock-idle">${icon('lock', 26)}<div><b>Paste a path that refuses to delete, rename or checkout.</b><br><span class="muted">PortKnife queries open file descriptors (lsof · /proc · Restart Manager) and maps every holder back to its causal origin.</span></div></div>`;
    return;
  }
  if (error) {
    box.innerHTML = `<div class="callout callout-danger">${icon('warn', 14)}<div><b>Lock scan failed</b><br>${esc(error)}</div></div>`;
    return;
  }
  if (loading && !r) {
    box.innerHTML = `<div class="lock-scan"><span class="scanline"></span>Scanning file descriptors for <code>${esc(path)}</code>…</div>`;
    return;
  }
  const holders = r?.holders || [];
  const head = `<div class="lock-head${loading ? ' loading' : ''}">
      <div class="lock-path"><span class="lp-ico">${icon(r.isDir ? 'folder' : 'lock', 16)}</span><code title="${esc(r.path)}">${esc(r.path)}</code>${copyBtn(r.path, 'Copy path')}</div>
      <div class="badges">
        <span class="badge ${r.exists ? 'b-ok' : 'b-protected'}">${r.exists ? 'EXISTS' : 'NOT FOUND'}</span>
        <span class="badge b-cat">${r.isDir ? 'DIRECTORY' : 'FILE'}</span>
        <span class="badge ${holders.length ? 'b-orphan' : 'b-ok'}">${holders.length} HOLDER${holders.length === 1 ? '' : 'S'}</span>
        ${holders.length > 1 ? actBtn('unlockall', `Release All (${holders.length})`, 'scissors', { pid: 'all' }, 'btn-sm btn-danger') : ''}
      </div>
    </div>`;
  if (!holders.length) {
    const rm = r.isDir ? `rm -rf "${r.path}"` : `rm -f "${r.path}"`;
    box.innerHTML = `${head}<div class="lock-free">
      <div class="lf-ico">${icon('check', 22)}</div>
      <div><b>${r.exists ? 'No process holds this path.' : 'Path does not exist.'}</b><br><span class="muted">${r.exists ? 'It is safe to remove or rename.' : 'Nothing to release — check the path spelling.'}</span>
      ${r.exists && /index\.lock$/.test(r.path) ? `<div class="codeblock sm"><code>${esc(rm)}</code>${copyBtn(rm, 'Copy command')}</div>` : ''}</div></div>`;
    return;
  }
  box.innerHTML = `${head}<div class="holders">${holders.map((h) => {
    const mc = MODE_CLS(h.mode || h.fd || '');

    const inGraph = S.gnodes.has(`proc:${h.pid}`);
    return `<article class="holder">
      <div class="h-mode m-${mc}"><span class="h-fd">${esc(h.fd || '?')}</span><span class="h-m">${esc((h.mode || '').toUpperCase() || 'OPEN')}</span></div>
      <div class="h-main">
        <div class="h-title"><b>${esc(h.name)}</b><span class="pid">${h.pid}</span><span class="muted">${esc(h.user || '')}</span></div>
        <div class="codeblock sm"><code>${esc(h.command)}</code>${copyBtn(h.command, 'Copy command')}</div>
        ${h.filePath && h.filePath !== r.path ? `<div class="h-file">${icon('link', 11)}<code>${esc(h.filePath)}</code></div>` : ''}
        ${crumbs(h.ancestry)}
      </div>
      <div class="h-acts">
        ${actBtn('unlock', 'Release', 'scissors', { pid: h.pid, title: 'Terminate holder (SIGTERM) to release the handle' }, 'btn-sm btn-danger')}
        ${actBtn('tree', 'Kill Tree', 'tree', { pid: h.pid }, 'btn-sm btn-ghost-danger')}
        ${inGraph ? `<button class="btn btn-sm btn-ghost" data-act="inspect" data-pid="${h.pid}">${icon('search', 12)}<span>Inspect</span></button>` : ''}
      </div>
    </article>`;
  }).join('')}</div>`;
}

/* ============================== orphan sweep ============================== */
const KIND_META = {
  'test-runner': { label: 'TEST RUNNER', ico: 'bolt' },
  browser: { label: 'HEADLESS BROWSER', ico: 'ghost' },
  daemon: { label: 'IDLE DAEMON', ico: 'cpu' },
  build: { label: 'BUILD WORKER', ico: 'tree' },
};

function orphanMatches(o) {
  if (!S.query) return true;
  return `${o.pid} ${o.name} ${o.command} ${o.reason} ${o.kind} ${o.gitRepo} ${o.cwd}`.toLowerCase().includes(S.query);
}

function renderOrphans() {
  if (!S.snap) return;
  const all = S.snap.orphans || [];
  const list = all.filter(orphanMatches).sort((a, b) => num(b.memoryMB) - num(a.memoryMB));
  const maxMem = Math.max(1, ...all.map((o) => num(o.memoryMB)));
  const total = all.reduce((s, o) => s + num(o.memoryMB), 0);
  const selMB = all.filter((o) => S.orphSel.has(o.pid)).reduce((s, o) => s + num(o.memoryMB), 0);
  $('#orphTotMB').textContent = fmtMB(total);
  $('#orphSelMB').textContent = fmtMB(selMB);
  const allBox = $('#orphAll');
  allBox.checked = all.length > 0 && S.orphSel.size === all.length;
  allBox.indeterminate = S.orphSel.size > 0 && S.orphSel.size < all.length;
  allBox.disabled = !all.length;
  const sb = $('#sweepBtn');
  sb.disabled = S.orphSel.size === 0;
  sb.dataset.label = S.orphSel.size ? `Sweep ${S.orphSel.size} Selected · ${fmtMB(selMB)}` : 'Sweep Selected Orphans';
  if (!(armed && armed.key === 'sweep')) sb.querySelector('span').textContent = sb.dataset.label;

  const grid = $('#orphGrid');
  if (!all.length) {
    grid.innerHTML = `<div class="orph-clean">${icon('check', 30)}<h3>Operating table is clean</h3><p class="muted">No orphaned processes or ghost daemons detected.</p></div>`;
    return;
  }
  if (!list.length) { grid.innerHTML = '<div class="table-empty">No orphans match the current search.</div>'; return; }
  grid.innerHTML = list.map((o) => {
    const km = KIND_META[o.kind] || { label: String(o.kind || 'process').toUpperCase(), ico: 'process' };
    const sel = S.orphSel.has(o.pid);
    const pct = (num(o.memoryMB) / maxMem) * 100;
    return `<article class="ocard${sel ? ' sel' : ''}" data-opid="${o.pid}" tabindex="0" aria-pressed="${sel}">
      <div class="oc-top">
        <label class="check" title="Select"><input type="checkbox" data-orph="${o.pid}" ${sel ? 'checked' : ''}><span></span></label>
        <span class="oc-kind k-${esc(o.kind)}">${icon(km.ico, 11)}${esc(km.label)}</span>
        <span class="oc-pid">PID ${o.pid} · PPID ${esc(o.ppid ?? 1)}</span>
      </div>
      <div class="oc-name">${esc(o.name)}</div>
      <div class="oc-reason">${icon('scissors', 12)}<span>${esc(o.reason || 'Detached from parent')}</span></div>
      <div class="oc-mem">
        <div class="oc-mem-v">${fmtMB(o.memoryMB)}<small>wasted</small></div>
        <div class="meter mem big"><i style="width:${pct.toFixed(1)}%"></i></div>
      </div>
      <div class="oc-meta">
        <span>${icon('cpu', 11)}${fmtPct(o.cpuPercent)}</span>
        <span>${icon('restart', 11)}${esc(o.uptime || fmtUptime(o.startedAt))}</span>
        ${o.gitRepo ? `<span>${icon('repo', 11)}${esc(o.gitRepo)}</span>` : ''}
        ${(o.ports || []).length ? `<span>${icon('port', 11)}${o.ports.map((p) => `:${p}`).join(' ')}</span>` : ''}
      </div>
      <div class="codeblock sm"><code title="${esc(o.command)}">${esc(o.command)}</code>${copyBtn(o.command, 'Copy command')}</div>
      <div class="oc-cwd" title="${esc(o.cwd)}">${icon('folder', 11)}${esc(truncateMid(o.cwd || '—', 48))}</div>
      <div class="oc-acts">
        ${actBtn('sweep1', 'Sweep', 'broom', { pid: o.pid }, 'btn-sm btn-danger')}
        <button class="btn btn-sm btn-ghost" data-act="inspect" data-pid="${o.pid}">${icon('search', 12)}<span>Inspect</span></button>
      </div>
    </article>`;
  }).join('');
}

function toggleOrphan(pid, force) {
  const on = force ?? !S.orphSel.has(pid);
  if (on) S.orphSel.add(pid); else S.orphSel.delete(pid);
  renderOrphans();
}

/* ================================ search ================================ */
function updateSearchCount() {
  const c = $('#searchCount');
  if (!S.query || !S.snap) { c.textContent = ''; return; }
  let n;
  if (S.view === 'topology') n = topo.matches().length;
  else if (S.view === 'orphans') n = (S.snap.orphans || []).filter(orphanMatches).length;
  else n = visiblePorts().length;
  c.textContent = `${n} hit${n === 1 ? '' : 's'}`;
  c.classList.toggle('zero', n === 0);
}

const applyQuery = debounce((q) => {
  S.query = q.trim().toLowerCase();
  topo.setQuery(S.query);
  renderTable();
  renderOrphans();
  updateSearchCount();
}, 90);

/* ================================ events ================================ */
function bindUI() {
  $$('.tab').forEach((t) => t.addEventListener('click', () => setView(t.dataset.view)));
  $$('.seg').forEach((b) => b.addEventListener('click', () => setFilter(b.dataset.filter)));
  window.addEventListener('hashchange', () => setView(viewFromHash(), false));

  $('#refreshBtn').addEventListener('click', async (e) => {
    const b = e.currentTarget;
    b.classList.add('spin');
    await refresh(false);
    setTimeout(() => b.classList.remove('spin'), 500);
  });

  const search = $('#search');
  search.addEventListener('input', () => applyQuery(search.value));
  search.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') { search.value = ''; applyQuery(''); search.blur(); }
    if (e.key === 'Enter') {
      if (S.view === 'topology') {
        const m = topo.matches();
        if (m.length) openInspector(m[0]);
      } else if (S.view === 'ports') {
        const r = visiblePorts()[0];
        if (r) openInspector(`proc:${r.pid}`);
      }
    }
  });

  $('#zIn').addEventListener('click', () => topo.zoomBy(1.25));
  $('#zOut').addEventListener('click', () => topo.zoomBy(0.8));
  $('#zFit').addEventListener('click', () => topo.fit(true));
  $('#zReset').addEventListener('click', () => topo.resetLayout());
  $('#topo').addEventListener('zoom', (e) => { $('#zVal').textContent = `${Math.round(e.detail * 100)}%`; });

  $('#drawerClose').addEventListener('click', closeInspector);

  $$('#ptable th[data-sort]').forEach((th) => th.addEventListener('click', () => {
    const k = th.dataset.sort;
    S.sort = { key: k, dir: S.sort.key === k ? -S.sort.dir : (['mem', 'cpu', 'uptime'].includes(k) ? -1 : 1) };
    renderTable();
  }));

  $('#lockForm').addEventListener('submit', (e) => { e.preventDefault(); scanLocks($('#lockPath').value); });
  $$('#lockChips [data-path]').forEach((c) => c.addEventListener('click', () => scanLocks(c.dataset.path)));

  $('#orphAll').addEventListener('change', (e) => {
    const all = (S.snap?.orphans || []).map((o) => o.pid);
    S.orphSel = new Set(e.target.checked ? all : []);
    renderOrphans();
  });

  document.addEventListener('change', (e) => {
    const cb = e.target.closest('[data-orph]');
    if (cb) toggleOrphan(num(cb.dataset.orph), cb.checked);
  });

  document.addEventListener('click', (e) => {
    const act = e.target.closest('[data-act]');
    if (act) { e.stopPropagation(); if (!act.disabled) handleAct(act); return; }
    const cp = e.target.closest('[data-copy]');
    if (cp) { copyText(cp.dataset.copy); return; }
    const go = e.target.closest('[data-goto]');
    if (go) { setView(go.dataset.goto); if (go.dataset.filter) setFilter(go.dataset.filter); return; }
    if (e.target.closest('.check')) return;
    const card = e.target.closest('.ocard');
    if (card) { toggleOrphan(num(card.dataset.opid)); return; }
    const nd = e.target.closest('[data-node]');
    if (nd && !nd.disabled) {
      openInspector(nd.dataset.node);
    }
  });

  document.addEventListener('keydown', (e) => {
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName);
    if (e.key === 'Escape') {
      if (armed) { disarm(); return; }
      if (document.body.classList.contains('drawer-open')) { closeInspector(); return; }
      if (typing) document.activeElement.blur();
      return;
    }
    if (typing || e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === '/') { e.preventDefault(); search.focus(); search.select(); return; }
    if (/^[1-4]$/.test(e.key)) { setView(VIEWS[+e.key - 1]); return; }
    if (e.key === 'f' || e.key === 'F') { if (S.view === 'topology') topo.fit(true); return; }
    if (e.key === 'r' || e.key === 'R') { $('#refreshBtn').click(); return; }
    if (S.view === 'topology' && (e.key === '+' || e.key === '=')) topo.zoomBy(1.2);
    if (S.view === 'topology' && (e.key === '-' || e.key === '_')) topo.zoomBy(0.83);
    if (e.key === ' ' && document.activeElement?.classList.contains('ocard')) { e.preventDefault(); toggleOrphan(num(document.activeElement.dataset.opid)); }
  });

  renderLocks();
}

init();
