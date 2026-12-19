// PortKnife UI — transport layer. LIVE (HTTP + SSE per docs/API_CONTRACT.md)
// with automatic fallback to the offline DEMO simulator.

import { demoHealth, demoSnapshot, demoKill, demoRestart, demoSweep, demoLocks } from './demo.js';

const params = new URLSearchParams(location.search);
const FORCE_DEMO = params.has('demo') || location.protocol === 'file:';
const BASE = params.get('api') || '';
const PROBE_MS = 5000;
const DEMO_TICK_MS = 2000;

async function fetchJSON(path, { method = 'GET', body, timeout = 8000 } = {}) {
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), timeout);
  try {
    const res = await fetch(BASE + path, {
      method,
      signal: ctl.signal,
      cache: 'no-store',
      headers: body ? { 'Content-Type': 'application/json' } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    });
    const text = await res.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch { /* non-JSON error page */ }
    if (!res.ok) {
      const msg = data?.message || data?.error || `${res.status} ${res.statusText}`;
      const err = new Error(msg);
      err.status = res.status;
      err.data = data;
      throw err;
    }
    return data;
  } catch (e) {
    if (e.name === 'AbortError') throw new Error(`Request timed out: ${method} ${path}`);
    throw e;
  } finally {
    clearTimeout(t);
  }
}

class Api {
  constructor() {
    this.mode = 'connecting'; // connecting | live | demo
    this.handlers = { snapshot: () => {}, action: () => {}, mode: () => {} };
    this.es = null;
    this.timer = null;
    this.lastLatency = null;
  }

  on(evt, fn) { this.handlers[evt] = fn; return this; }

  setMode(m) {
    if (this.mode === m) return;
    this.mode = m;
    this.handlers.mode(m);
  }

  get isDemo() { return this.mode === 'demo'; }

  async start() {
    if (FORCE_DEMO) return this.enterDemo();
    try {
      const h = await fetchJSON('/api/health', { timeout: 2500 });
      if (!h || h.ok === false) throw new Error('unhealthy');
      this.health = h;
      await this.enterLive();
    } catch {
      this.enterDemo();
    }
    return this.health;
  }

  async enterLive() {
    this.stopTimers();
    this.setMode('live');
    // prime with an immediate snapshot, then follow the SSE stream
    try { this.handlers.snapshot(await this.snapshot()); } catch { /* SSE will deliver */ }
    if (typeof EventSource === 'undefined') {
      this.timer = setInterval(async () => {
        try { this.handlers.snapshot(await this.snapshot()); } catch { this.enterDemo(); }
      }, 2000);
      return;
    }
    const es = new EventSource(`${BASE}/api/events`);
    this.es = es;
    es.addEventListener('snapshot', (e) => {
      try { this.handlers.snapshot(JSON.parse(e.data)); } catch { /* ignore malformed frame */ }
    });
    es.addEventListener('action', (e) => {
      try { this.handlers.action(JSON.parse(e.data)); } catch { /* ignore */ }
    });
    es.onopen = () => this.setMode('live');
    es.onerror = () => {
      // any stream failure → degrade to DEMO immediately; the probe re-attaches LIVE
      if (this.es === es) {
        es.close();
        this.es = null;
        this.enterDemo();
      }
    };
  }

  enterDemo() {
    this.stopTimers();
    this.health = demoHealth();
    this.setMode('demo');
    this.handlers.snapshot(demoSnapshot());
    this.timer = setInterval(() => this.handlers.snapshot(demoSnapshot()), DEMO_TICK_MS);
    if (!FORCE_DEMO) {
      // keep probing so the dashboard flips back to LIVE when `portknife ui` is up
      this.probe = setInterval(async () => {
        try {
          const h = await fetchJSON('/api/health', { timeout: 1500 });
          if (h && h.ok !== false) { this.health = h; await this.enterLive(); }
        } catch { /* still offline */ }
      }, PROBE_MS);
    }
    return this.health;
  }

  stopTimers() {
    clearInterval(this.timer); this.timer = null;
    clearInterval(this.probe); this.probe = null;
    if (this.es) { this.es.close(); this.es = null; }
  }

  async timed(fn) {
    const t0 = performance.now();
    const r = await fn();
    this.lastLatency = Math.round(performance.now() - t0);
    return r;
  }

  snapshot() {
    return this.timed(() => (this.isDemo ? Promise.resolve(demoSnapshot()) : fetchJSON('/api/snapshot')));
  }

  locks(path) {
    return this.timed(() => (this.isDemo ? demoLocks(path) : fetchJSON(`/api/locks?path=${encodeURIComponent(path)}`)));
  }

  /** @param {{pid:number, tree?:boolean, force?:boolean, graceMs?:number}} body */
  kill(body) {
    const req = { pid: body.pid, tree: !!body.tree, force: !!body.force, graceMs: body.graceMs ?? 3000 };
    return this.timed(() => (this.isDemo ? demoKill(req) : fetchJSON('/api/kill', { method: 'POST', body: req, timeout: 15000 })));
  }

  /** @param {{pid:number, port?:number}} body */
  restart(body) {
    const req = { pid: body.pid };
    if (body.port) req.port = body.port;
    return this.timed(() => (this.isDemo ? demoRestart(req) : fetchJSON('/api/restart', { method: 'POST', body: req, timeout: 20000 })));
  }

  /** @param {{pids:number[], force?:boolean}} body */
  sweep(body) {
    const req = { pids: body.pids || [], force: !!body.force };
    return this.timed(() => (this.isDemo ? demoSweep(req) : fetchJSON('/api/sweep', { method: 'POST', body: req, timeout: 20000 })));
  }
}

export const api = new Api();
