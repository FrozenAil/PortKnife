// PortKnife UI — Interactive Causal Topology Graph (pure SVG, zero deps).
// Layered causal layout: ORIGIN → LINEAGE → PROCESS → LISTEN → REPO · SERVICE,
// barycentric crossing reduction + neighbour-aligned vertical relaxation,
// keyed DOM reconciliation so 2s SSE ticks never flicker or reset animations.

import { ICON_PATHS, esc, truncate, fmtMB, clamp } from './util.js';

const NS = 'http://www.w3.org/2000/svg';
const COL_W = 270;
const GAP = 14;
const SIZE = { port: [112, 32], repo: [200, 42], service: [200, 42], default: [200, 48] };
const RES = new Set(['port', 'repo', 'service']);
const EDGE_KINDS = ['spawned', 'adopted', 'listens', 'connects', 'serves', 'belongs_to'];
const FLOW = new Set(['listens', 'connects', 'serves']);

const el = (tag, attrs = {}, parent) => {
  const n = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v);
  if (parent) parent.appendChild(n);
  return n;
};
const sizeOf = (n) => SIZE[n.type] || SIZE.default;
const avg = (a) => a.reduce((s, v) => s + v, 0) / a.length;

export class Topology {
  constructor(host, { onSelect = () => {} } = {}) {
    this.host = host;
    this.onSelect = onSelect;
    this.nodes = new Map();
    this.edges = [];
    this.out = new Map();
    this.inn = new Map();
    this.visible = new Set();
    this.auto = new Map();
    this.manual = new Map();
    this.nodeEls = new Map();
    this.edgeEls = new Map();
    this.t = { x: 0, y: 0, k: 1 };
    this.filter = 'all';
    this.query = '';
    this.selected = null;
    this.hover = null;
    this.ctx = { pidInfo: new Map() };
    this.sig = '';
    this.fitted = false;
    this.maxMem = 1;

    this.svg = el('svg', { class: 'topo-svg', role: 'img', 'aria-label': 'Causal process topology graph' }, host);
    const defs = el('defs', {}, this.svg);
    for (const k of EDGE_KINDS) {
      const m = el('marker', { id: `arw-${k}`, viewBox: '0 0 8 8', refX: '7', refY: '4', markerWidth: '7', markerHeight: '7', orient: 'auto-start-reverse', markerUnits: 'userSpaceOnUse' }, defs);
      el('path', { d: 'M0.5 0.8L7 4L0.5 7.2', class: `arw arw-${k}` }, m);
    }
    this.vp = el('g', { class: 'vp' }, this.svg);
    this.gCols = el('g', { class: 'cols' }, this.vp);
    this.gEdges = el('g', { class: 'edges' }, this.vp);
    this.gNodes = el('g', { class: 'nodes' }, this.vp);
    this.bind();
    new ResizeObserver(() => { if (!this.fitted && this.visible.size) this.fit(false); }).observe(host);
  }

  /* ------------------------------ data in ------------------------------ */
  setData(graph, ctx = {}) {
    this.ctx = { pidInfo: new Map(), ...ctx };
    const nodes = (graph?.nodes || []).filter((n) => n && n.id);
    this.nodes = new Map(nodes.map((n) => [n.id, n]));
    this.edges = (graph?.edges || []).filter((e) => this.nodes.has(e.source) && this.nodes.has(e.target) && e.source !== e.target);
    this.out = new Map(); this.inn = new Map();
    for (const e of this.edges) {
      if (!this.out.has(e.source)) this.out.set(e.source, []);
      if (!this.inn.has(e.target)) this.inn.set(e.target, []);
      this.out.get(e.source).push(e.target);
      this.inn.get(e.target).push(e.source);
    }
    this.maxMem = Math.max(1, ...nodes.map((n) => +n.memoryMB || 0));
    const sig = `${[...this.nodes.keys()].sort().join('|')}#${this.edges.map((e) => `${e.source}>${e.target}`).sort().join('|')}#${this.filter}`;
    if (sig !== this.sig) {
      this.sig = sig;
      this.computeVisible();
      this.layout();
    }
    if (this.selected && !this.nodes.has(this.selected)) this.selected = null;
    this.render();
    if (!this.fitted && this.visible.size && this.host.clientWidth) { this.fit(false); this.fitted = true; }
  }

  setFilter(f) {
    if (f === this.filter) return;
    this.filter = f;
    this.sig = '';
    this.setData({ nodes: [...this.nodes.values()], edges: this.edges }, this.ctx);
    this.fit(true);
  }

  setQuery(q) {
    this.query = String(q || '').trim().toLowerCase();
    this.applyClasses();
    return this.matches();
  }

  matches() {
    if (!this.query) return [];
    return [...this.visible].filter((id) => this.matchNode(this.nodes.get(id)));
  }

  matchNode(n) {
    if (!this.query || !n) return false;
    const info = this.ctx.pidInfo.get(n.pid);
    const hay = `${n.label} ${n.pid ?? ''} ${n.port ?? ''} ${n.type} ${n.meta?.branch ?? ''} ${info?.command ?? ''}`.toLowerCase();
    return hay.includes(this.query);
  }

  select(id, { center = false } = {}) {
    this.selected = id && this.nodes.has(id) ? id : null;
    this.applyClasses();
    if (center && this.selected) this.centerOn(this.selected);
  }

  /* --------------------------- filter + layout -------------------------- */
  computeVisible() {
    const all = [...this.nodes.keys()];
    if (this.filter === 'all') { this.visible = new Set(all); return; }
    const info = (n) => this.ctx.pidInfo.get(n.pid) || {};
    const seed = (n) => {
      const i = info(n);
      switch (this.filter) {
        case 'web': return n.type === 'process' && i.cats?.has('web');
        case 'db': return n.type === 'service' || (n.type === 'process' && i.cats?.has('db'));
        case 'orphans': return n.isOrphan || (n.type === 'process' && i.orphan);
        case 'docker': return n.type === 'docker' || (n.type === 'process' && i.docker);
        default: return true;
      }
    };
    const vis = new Set();
    for (const id of all) {
      if (!seed(this.nodes.get(id))) continue;
      this.walk(id, this.inn).forEach((x) => vis.add(x));
      this.walk(id, this.out).forEach((x) => vis.add(x));
    }
    this.visible = vis;
  }

  walk(start, adj) {
    const seen = new Set([start]);
    const q = [start];
    while (q.length) {
      for (const nx of adj.get(q.shift()) || []) if (!seen.has(nx)) { seen.add(nx); q.push(nx); }
    }
    return seen;
  }

  lineage(id) {
    const up = this.walk(id, this.inn);
    const down = this.walk(id, this.out);
    return new Set([...up, ...down]);
  }

  layout() {
    const vis = [...this.visible].map((id) => this.nodes.get(id));
    const procs = vis.filter((n) => !RES.has(n.type));
    const pset = new Set(procs.map((n) => n.id));
    const kids = new Map(); const parents = new Map();
    for (const e of this.edges) {
      if (!pset.has(e.source) || !pset.has(e.target)) continue;
      (kids.get(e.source) || kids.set(e.source, []).get(e.source)).push(e.target);
      (parents.get(e.target) || parents.set(e.target, []).get(e.target)).push(e.source);
    }
    const rank = new Map();
    const visit = (id, stack) => {
      if (rank.has(id)) return rank.get(id);
      if (stack.has(id)) return 0;
      stack.add(id);
      let r = 0;
      for (const p of parents.get(id) || []) r = Math.max(r, visit(p, stack) + 1);
      stack.delete(id);
      rank.set(id, r);
      return r;
    };
    procs.forEach((n) => visit(n.id, new Set()));
    const maxR = procs.length ? Math.max(...rank.values()) : -1;
    // right-align leaves onto the PROCESS column, pull ancestors tight behind them
    procs.forEach((n) => { if (!(kids.get(n.id) || []).length) rank.set(n.id, maxR); });
    [...procs].sort((a, b) => rank.get(b.id) - rank.get(a.id)).forEach((n) => {
      const ks = kids.get(n.id) || [];
      if (ks.length) rank.set(n.id, Math.max(0, Math.min(...ks.map((k) => rank.get(k))) - 1));
    });
    const hasPorts = vis.some((n) => n.type === 'port');
    const portCol = maxR + 1;
    const resCol = hasPorts ? maxR + 2 : maxR + 1;
    const colOf = new Map();
    vis.forEach((n) => colOf.set(n.id, n.type === 'port' ? portCol : (n.type === 'repo' || n.type === 'service') ? resCol : rank.get(n.id)));
    const nCols = vis.length ? Math.max(...colOf.values()) + 1 : 0;
    const cols = Array.from({ length: nCols }, () => []);

    // initial ordering: DFS from roots so subtrees start grouped
    const order = new Map(); let k = 0;
    const roots = procs.filter((n) => !(parents.get(n.id) || []).length).sort((a, b) => a.label.localeCompare(b.label));
    const dfs = (id) => {
      if (order.has(id)) return;
      order.set(id, k++);
      for (const nx of (this.out.get(id) || []).slice().sort()) if (this.visible.has(nx)) dfs(nx);
    };
    roots.forEach((r) => dfs(r.id));
    vis.forEach((n) => { if (!order.has(n.id)) order.set(n.id, k++); });
    vis.forEach((n) => cols[colOf.get(n.id)].push(n));
    cols.forEach((c) => c.sort((a, b) => order.get(a.id) - order.get(b.id)));

    const nb = (id) => [...(this.out.get(id) || []), ...(this.inn.get(id) || [])].filter((x) => colOf.has(x) && colOf.get(x) !== colOf.get(id));
    const idx = new Map();
    const reindex = () => cols.forEach((c) => c.forEach((n, i) => idx.set(n.id, (i + 0.5) / c.length)));
    reindex();
    for (let it = 0; it < 10; it++) {
      const seq = [...cols.keys()];
      if (it % 2) seq.reverse();
      for (const ci of seq) {
        const bc = new Map(cols[ci].map((n) => { const ns = nb(n.id); return [n.id, ns.length ? avg(ns.map((m) => idx.get(m))) : idx.get(n.id)]; }));
        cols[ci].sort((a, b) => bc.get(a.id) - bc.get(b.id));
        cols[ci].forEach((n, i) => idx.set(n.id, (i + 0.5) / cols[ci].length));
      }
    }

    // vertical placement: evenly stacked, then relaxed toward neighbour centres
    const y = new Map();
    cols.forEach((c) => {
      const total = c.reduce((s, n) => s + sizeOf(n)[1], 0) + GAP * Math.max(0, c.length - 1);
      let cur = -total / 2;
      c.forEach((n) => { y.set(n.id, cur); cur += sizeOf(n)[1] + GAP; });
    });
    const biggest = cols.reduce((b, c, i) => (c.length > (cols[b]?.length || 0) ? i : b), 0);
    for (let it = 0; it < 6; it++) {
      const seq = [...cols.keys()].filter((i) => i !== biggest);
      if (it % 2) seq.reverse();
      for (const ci of seq) {
        const c = cols[ci];
        if (!c.length) continue;
        const want = c.map((n) => {
          const ns = nb(n.id);
          return ns.length ? avg(ns.map((m) => y.get(m) + sizeOf(this.nodes.get(m))[1] / 2)) - sizeOf(n)[1] / 2 : y.get(n.id);
        });
        const got = [];
        c.forEach((n, i) => { got[i] = i ? Math.max(want[i], got[i - 1] + sizeOf(c[i - 1])[1] + GAP) : want[i]; });
        const shift = avg(want) - avg(got);
        c.forEach((n, i) => y.set(n.id, got[i] + shift));
      }
    }

    this.auto = new Map();
    vis.forEach((n) => {
      const [w, h] = sizeOf(n);
      this.auto.set(n.id, { x: colOf.get(n.id) * COL_W, y: y.get(n.id), w, h });
    });
    this.colMeta = cols.map((c, i) => ({
      i,
      label: i === resCol ? 'REPO · SERVICE' : (i === portCol && hasPorts) ? 'LISTEN' : i === maxR ? 'PROCESS' : i === 0 ? 'ORIGIN' : 'LINEAGE',
      count: c.length,
    }));
  }

  pos(id) {
    const a = this.auto.get(id);
    if (!a) return null;
    const m = this.manual.get(id);
    return m ? { ...a, x: m.x, y: m.y } : a;
  }

  /* -------------------------------- render ------------------------------- */
  render() {
    this.renderCols();
    this.renderEdges();
    this.renderNodes();
    this.applyClasses();
    this.host.classList.toggle('is-empty', this.visible.size === 0);
  }

  renderCols() {
    this.gCols.textContent = '';
    if (!this.colMeta?.length) return;
    let minY = Infinity; let maxY = -Infinity;
    for (const id of this.visible) { const p = this.pos(id); if (p) { minY = Math.min(minY, p.y); maxY = Math.max(maxY, p.y + p.h); } }
    if (!Number.isFinite(minY)) return;
    for (const c of this.colMeta) {
      if (!c.count) continue;
      const x = c.i * COL_W;
      el('line', { x1: x + 100, x2: x + 100, y1: minY - 22, y2: maxY + 24, class: 'col-guide' }, this.gCols);
      const t = el('text', { x, y: minY - 34, class: 'col-label' }, this.gCols);
      t.textContent = `${String(c.i + 1).padStart(2, '0')} ${c.label}`;
      const n = el('text', { x: x + 200, y: minY - 34, class: 'col-count', 'text-anchor': 'end' }, this.gCols);
      n.textContent = String(c.count);
    }
  }

  edgePath(e) {
    const s = this.pos(e.source); const t = this.pos(e.target);
    if (!s || !t) return null;
    const x1 = s.x + s.w; const y1 = s.y + s.h / 2;
    let x2 = t.x - 2; const y2 = t.y + t.h / 2;
    if (x2 <= x1 + 10) {
      x2 = t.x + t.w + 2;
      const cx = Math.max(x1, x2) + 70;
      return `M${x1} ${y1}C${cx} ${y1} ${cx} ${y2} ${x2} ${y2}`;
    }
    const dx = Math.max(40, (x2 - x1) * 0.5);
    return `M${x1} ${y1}C${x1 + dx} ${y1} ${x2 - dx} ${y2} ${x2} ${y2}`;
  }

  renderEdges() {
    const keep = new Set();
    for (const e of this.edges) {
      if (!this.visible.has(e.source) || !this.visible.has(e.target)) continue;
      const key = `${e.source}>${e.target}>${e.kind}`;
      keep.add(key);
      let rec = this.edgeEls.get(key);
      if (!rec) {
        const g = el('g', { class: `edge k-${e.kind}` }, this.gEdges);
        const base = el('path', { class: 'e-base', 'marker-end': `url(#arw-${EDGE_KINDS.includes(e.kind) ? e.kind : 'spawned'})` }, g);
        const flow = FLOW.has(e.kind) ? el('path', { class: 'e-flow' }, g) : null;
        rec = { g, base, flow, e };
        this.edgeEls.set(key, rec);
      }
      const d = this.edgePath(e);
      if (d) { rec.base.setAttribute('d', d); rec.flow?.setAttribute('d', d); }
    }
    for (const [key, rec] of this.edgeEls) if (!keep.has(key)) { rec.g.remove(); this.edgeEls.delete(key); }
  }

  nodeMarkup(n, p) {
    const { w, h } = p;
    if (n.type === 'port') {
      const info = this.ctx.pidInfo.get(n.pid);
      return `<rect class="nb" width="${w}" height="${h}" rx="${h / 2}"/>
        <circle class="port-led" cx="14" cy="${h / 2}" r="3"/>
        <text class="nl port-num" x="24" y="${h / 2 + 4}">${esc(n.label || `:${n.port}`)}</text>
        <text class="nsub port-proto" x="${w - 12}" y="${h / 2 + 3.5}" text-anchor="end">${esc(String(n.protocol || 'tcp').toUpperCase())}${info?.docker ? ' ▣' : ''}</text>`;
    }
    const info = this.ctx.pidInfo.get(n.pid);
    let sub = '';
    if (n.type === 'repo') sub = n.meta?.branch ? `⑂ ${n.meta.branch}${n.meta.dirty ? ' ●' : ''}` : 'git repository';
    else if (n.type === 'service') sub = n.meta?.remoteAddr || n.id.replace(/^svc:/, '');
    else if (n.type === 'process') sub = `PID ${n.pid ?? '?'}${n.memoryMB != null ? ` · ${fmtMB(n.memoryMB)}` : ''}`;
    else sub = `PID ${n.pid ?? '?'} · ${n.type}`;
    const tag = n.protected ? 'PROTECTED' : n.isOrphan ? 'ORPHAN' : info?.docker ? 'DOCKER' : '';
    const labelMax = Math.floor((w - 44 - (tag ? 0 : 0)) / 7.3);
    const memW = n.type === 'process' && n.memoryMB != null ? Math.max(2, ((w - 46) * Math.min(1, n.memoryMB / this.maxMem))) : 0;
    const icon = ICON_PATHS[n.type] || ICON_PATHS.process;
    return `<rect class="nb" width="${w}" height="${h}" rx="6"/>
      <rect class="ns" x="0" y="6" width="2.5" height="${h - 12}" rx="1.25"/>
      <g class="ni" transform="translate(12 ${(h - 16) / 2})"><path d="${icon}"/></g>
      <text class="nl" x="36" y="${n.type === 'process' ? 19 : h / 2 - 2}">${esc(truncate(n.label, labelMax))}</text>
      <text class="nsub" x="36" y="${n.type === 'process' ? 33 : h / 2 + 12}">${esc(truncate(sub, Math.floor((w - 46 - tag.length * 6.4) / 6.3)))}</text>
      ${tag ? `<text class="ntag tag-${tag.toLowerCase()}" x="${w - 10}" y="${n.type === 'process' ? 33 : h / 2 + 12}" text-anchor="end">${tag}</text>` : ''}
      ${memW ? `<rect class="mem-bg" x="36" y="${h - 8}" width="${w - 46}" height="2" rx="1"/><rect class="mem" x="36" y="${h - 8}" width="${memW.toFixed(1)}" height="2" rx="1"/>` : ''}
      <rect class="ring" x="-4" y="-4" width="${w + 8}" height="${h + 8}" rx="9"/>`;
  }

  renderNodes() {
    for (const [id, rec] of this.nodeEls) if (!this.visible.has(id)) { rec.g.remove(); this.nodeEls.delete(id); }
    for (const id of this.visible) {
      const n = this.nodes.get(id);
      const p = this.pos(id);
      if (!p) continue;
      let rec = this.nodeEls.get(id);
      if (!rec) {
        const g = el('g', { class: 'node', 'data-id': id, tabindex: '0', role: 'button' }, this.gNodes);
        g.classList.add('enter');
        setTimeout(() => g.classList.remove('enter'), 400);
        rec = { g, html: '' };
        this.nodeEls.set(id, rec);
      }
      const cls = `node t-${n.type}${n.isOrphan ? ' is-orphan' : ''}${n.protected ? ' is-protected' : ''}`;
      if (rec.cls !== cls) { rec.g.setAttribute('class', cls); rec.cls = cls; }
      rec.g.setAttribute('transform', `translate(${p.x.toFixed(1)} ${p.y.toFixed(1)})`);
      rec.g.setAttribute('aria-label', `${n.type} ${n.label}`);
      const html = this.nodeMarkup(n, p);
      if (html !== rec.html) { rec.g.innerHTML = html; rec.html = html; }
    }
  }

  applyClasses() {
    const focus = this.hover || this.selected;
    const rel = focus && this.nodes.has(focus) ? this.lineage(focus) : null;
    const q = !!this.query;
    for (const [id, rec] of this.nodeEls) {
      const m = q && this.matchNode(this.nodes.get(id));
      rec.g.classList.toggle('sel', id === this.selected);
      rec.g.classList.toggle('focus', id === focus);
      rec.g.classList.toggle('dim', rel ? !rel.has(id) : (q && !m));
      rec.g.classList.toggle('match', !!m);
    }
    for (const rec of this.edgeEls.values()) {
      const { source, target } = rec.e;
      const hot = rel ? rel.has(source) && rel.has(target) : false;
      rec.g.classList.toggle('hot', hot);
      rec.g.classList.toggle('dim', rel ? !hot : q);
    }
    this.svg.classList.toggle('has-focus', !!rel);
  }

  /* ------------------------------ viewport ------------------------------ */
  applyT(animate = false) {
    this.vp.classList.toggle('anim', animate);
    this.vp.style.transform = `translate(${this.t.x}px, ${this.t.y}px) scale(${this.t.k})`;
    if (animate) { clearTimeout(this.animT); this.animT = setTimeout(() => this.vp.classList.remove('anim'), 420); }
    this.host.dispatchEvent(new CustomEvent('zoom', { detail: this.t.k }));
  }

  bbox() {
    let x0 = Infinity; let y0 = Infinity; let x1 = -Infinity; let y1 = -Infinity;
    for (const id of this.visible) {
      const p = this.pos(id);
      if (!p) continue;
      x0 = Math.min(x0, p.x); y0 = Math.min(y0, p.y - 44); x1 = Math.max(x1, p.x + p.w); y1 = Math.max(y1, p.y + p.h);
    }
    return Number.isFinite(x0) ? { x0, y0, x1, y1 } : null;
  }

  fit(animate = true) {
    const b = this.bbox();
    const W = this.host.clientWidth; const H = this.host.clientHeight;
    if (!b || !W || !H) return;
    const pad = 56;
    const k = clamp(Math.min((W - pad * 2) / (b.x1 - b.x0 || 1), (H - pad * 2) / (b.y1 - b.y0 || 1)), 0.25, 1.25);
    this.t = { k, x: (W - (b.x1 - b.x0) * k) / 2 - b.x0 * k, y: (H - (b.y1 - b.y0) * k) / 2 - b.y0 * k };
    this.applyT(animate);
  }

  centerOn(id) {
    const p = this.pos(id);
    if (!p) return;
    const W = this.host.clientWidth; const H = this.host.clientHeight;
    const k = Math.max(this.t.k, 0.85);
    this.t = { k, x: W * 0.42 - (p.x + p.w / 2) * k, y: H / 2 - (p.y + p.h / 2) * k };
    this.applyT(true);
  }

  zoomBy(f, cx, cy, animate = true) {
    const W = this.host.clientWidth; const H = this.host.clientHeight;
    const mx = cx ?? W / 2; const my = cy ?? H / 2;
    const k2 = clamp(this.t.k * f, 0.2, 3);
    this.t.x = mx - (mx - this.t.x) * (k2 / this.t.k);
    this.t.y = my - (my - this.t.y) * (k2 / this.t.k);
    this.t.k = k2;
    this.applyT(animate);
  }

  resetLayout() {
    this.manual.clear();
    this.render();
    this.fit(true);
  }

  /* ------------------------------ interaction ---------------------------- */
  bind() {
    const svg = this.svg;
    svg.addEventListener('wheel', (e) => {
      e.preventDefault();
      const r = svg.getBoundingClientRect();
      const f = Math.exp(-(e.ctrlKey ? e.deltaY * 3 : e.deltaY) * 0.0015);
      this.zoomBy(f, e.clientX - r.left, e.clientY - r.top, false);
    }, { passive: false });

    let drag = null;
    svg.addEventListener('pointerdown', (e) => {
      if (e.button !== 0) return;
      const g = e.target.closest('.node');
      drag = { id: g?.dataset.id || null, sx: e.clientX, sy: e.clientY, moved: false, t0: { ...this.t } };
      if (drag.id) { const p = this.pos(drag.id); drag.p0 = { x: p.x, y: p.y }; }
      svg.setPointerCapture(e.pointerId);
      svg.classList.add(drag.id ? 'dragging-node' : 'panning');
    });
    svg.addEventListener('pointermove', (e) => {
      if (!drag) return;
      const dx = e.clientX - drag.sx; const dy = e.clientY - drag.sy;
      if (!drag.moved && Math.hypot(dx, dy) < 4) return;
      drag.moved = true;
      if (drag.id) {
        this.manual.set(drag.id, { x: drag.p0.x + dx / this.t.k, y: drag.p0.y + dy / this.t.k });
        const rec = this.nodeEls.get(drag.id); const p = this.pos(drag.id);
        rec?.g.setAttribute('transform', `translate(${p.x.toFixed(1)} ${p.y.toFixed(1)})`);
        this.renderEdges();
      } else {
        this.t.x = drag.t0.x + dx; this.t.y = drag.t0.y + dy;
        this.applyT(false);
      }
    });
    const end = (e) => {
      if (!drag) return;
      svg.classList.remove('dragging-node', 'panning');
      if (svg.hasPointerCapture(e.pointerId)) svg.releasePointerCapture(e.pointerId);
      if (!drag.moved) {
        this.select(drag.id);
        this.onSelect(drag.id);
      } else if (drag.id) this.renderCols();
      drag = null;
    };
    svg.addEventListener('pointerup', end);
    svg.addEventListener('pointercancel', end);
    svg.addEventListener('dblclick', (e) => { if (!e.target.closest('.node')) this.fit(true); });

    svg.addEventListener('pointerover', (e) => {
      const id = e.target.closest('.node')?.dataset.id || null;
      if (id !== this.hover && !drag?.moved) { this.hover = id; this.applyClasses(); }
    });
    svg.addEventListener('pointerleave', () => { if (this.hover) { this.hover = null; this.applyClasses(); } });
    svg.addEventListener('keydown', (e) => {
      const id = e.target.closest?.('.node')?.dataset.id;
      if (id && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); this.select(id); this.onSelect(id); }
    });
  }
}
