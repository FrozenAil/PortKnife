// PortKnife UI — shared helpers (zero dependencies)

export const $ = (sel, root = document) => root.querySelector(sel);
export const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

const ESC = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
export const esc = (v) => String(v ?? '').replace(/[&<>"']/g, (c) => ESC[c]);

export const clamp = (v, a, b) => Math.min(b, Math.max(a, v));
export const num = (v, d = 0) => (Number.isFinite(+v) ? +v : d);

export function fmtMB(mb) {
  const v = num(mb);
  if (v >= 1024) return `${(v / 1024).toFixed(2)} GB`;
  if (v >= 100) return `${v.toFixed(0)} MB`;
  return `${v.toFixed(1)} MB`;
}

export const fmtPct = (v) => `${num(v).toFixed(1)}%`;

export function fmtUptime(iso) {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return '—';
  let s = Math.max(0, Math.floor((Date.now() - t) / 1000));
  const d = Math.floor(s / 86400); s -= d * 86400;
  const h = Math.floor(s / 3600); s -= h * 3600;
  const m = Math.floor(s / 60);
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}h ${m}m`;
  if (m) return `${m}m`;
  return `${s}s`;
}

export function ago(ts) {
  if (!ts) return '—';
  const s = Math.max(0, Math.round((Date.now() - ts) / 1000));
  if (s < 60) return `${s}s ago`;
  return `${Math.floor(s / 60)}m ago`;
}

export function truncate(str, max) {
  const s = String(str ?? '');
  return s.length > max ? `${s.slice(0, Math.max(1, max - 1))}…` : s;
}

export function truncateMid(str, max) {
  const s = String(str ?? '');
  if (s.length <= max) return s;
  const half = Math.floor((max - 1) / 2);
  return `${s.slice(0, half)}…${s.slice(s.length - (max - 1 - half))}`;
}

export function debounce(fn, ms) {
  let t;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}

/* ---------- Icons: 16-grid stroke glyphs, shared by HTML + SVG graph ---------- */
export const ICON_PATHS = {
  ide: 'M2.5 3.5h11v9h-11z M5 7l1.8 1.5L5 10 M8.5 10.5h3',
  terminal: 'M2.5 3h11v10h-11z M4.8 6.2l2 1.8-2 1.8 M8.2 10h3',
  shell: 'M3.5 4.5l4 3.5-4 3.5 M8.5 12h4.5',
  runner: 'M4.5 3.2l8 4.8-8 4.8z',
  docker: 'M2 8.5h12v1.8A3.2 3.2 0 0 1 10.8 13.5H5.2A3.2 3.2 0 0 1 2 10.3z M4 6h2.2v2.5H4z M7 6h2.2v2.5H7z M7 3.2h2.2v2.5H7z M10 6h2.2v2.5H10z',
  init: 'M8 2.2a5.8 5.8 0 1 0 0.01 0 M8 5v3.2l2.2 1.6',
  process: 'M3.5 3.5h9v9h-9z M6.2 6.2h3.6v3.6H6.2z M6 1.5v2 M10 1.5v2 M6 12.5v2 M10 12.5v2 M1.5 6h2 M1.5 10h2 M12.5 6h2 M12.5 10h2',
  port: 'M2 8h7 M6.5 5L9.5 8l-3 3 M11 3.5v9 M13.5 3.5v9',
  repo: 'M6.5 3.2a1.5 1.5 0 1 1-3 0a1.5 1.5 0 1 1 3 0 M6.5 12.8a1.5 1.5 0 1 1-3 0a1.5 1.5 0 1 1 3 0 M12.5 5a1.5 1.5 0 1 1-3 0a1.5 1.5 0 1 1 3 0 M5 4.7v6.6 M11 6.5c0 3-6 1.8-6 4.8',
  service: 'M3 4.2c0-1.1 2.2-2 5-2s5 .9 5 2-2.2 2-5 2-5-.9-5-2z M3 4.2v7.6c0 1.1 2.2 2 5 2s5-.9 5-2V4.2 M3 8c0 1.1 2.2 2 5 2s5-.9 5-2',
  lock: 'M4 7.5h8v6H4z M5.8 7.5V5.2a2.2 2.2 0 0 1 4.4 0v2.3',
  ghost: 'M3.5 13.5V7a4.5 4.5 0 0 1 9 0v6.5l-1.5-1.2-1.5 1.2-1.5-1.2-1.5 1.2-1.5-1.2z M6.3 7.2v.6 M9.7 7.2v.6',
  graph: 'M4 4.5a1.5 1.5 0 1 1-.01 0 M12 3a1.5 1.5 0 1 1-.01 0 M12 11a1.5 1.5 0 1 1-.01 0 M5.3 5.4l5.3-1.6 M5.3 6.4l5.4 4.5',
  table: 'M2.5 3h11v10h-11z M2.5 6.3h11 M2.5 9.6h11 M6.5 3v10',
  search: 'M7 2.8a4.2 4.2 0 1 1-.01 0 M10.2 10.2l3.3 3.3',
  refresh: 'M13 8a5 5 0 1 1-1.5-3.6 M13 2.5v3h-3',
  copy: 'M5.5 5.5h7.5v8h-7.5z M3 10.5V2.5h7.5',
  close: 'M4 4l8 8 M12 4l-8 8',
  plus: 'M8 3v10 M3 8h10',
  minus: 'M3 8h10',
  fit: 'M2.5 6V2.5H6 M10 2.5h3.5V6 M13.5 10v3.5H10 M6 13.5H2.5V10',
  layout: 'M2.5 2.5h4v4h-4z M9.5 9.5h4v4h-4z M6.5 4.5h3a2 2 0 0 1 2 2v3',
  broom: 'M10.5 2l-3.5 6 M4 8.5h6l1 5.5H3z M6 11v3 M8 11v3',
  bolt: 'M9 1.8L3.8 9h4l-1 5.2L12.2 7h-4z',
  check: 'M3 8.5l3 3 7-7',
  warn: 'M8 2.2l6.2 11H1.8z M8 6.5v3 M8 11.3v.4',
  skull: 'M8 2a5 5 0 0 0-5 5c0 1.8.9 3 2 3.6V13h6v-2.4c1.1-.6 2-1.8 2-3.6a5 5 0 0 0-5-5z M6 7.2v.4 M10 7.2v.4 M7 13v-1.5 M9 13v-1.5',
  restart: 'M3 8a5 5 0 1 0 1.5-3.6 M3 2.5v3h3',
  tree: 'M8 2v4 M8 6H4v3 M8 6h4v3 M8 6v3 M2.8 9h2.4v2.4H2.8z M6.8 9h2.4v2.4H6.8z M10.8 9h2.4v2.4h-2.4z',
  arrow: 'M3 8h9 M9 5l3 3-3 3',
  cpu: 'M4.5 4.5h7v7h-7z M6.5 1.8v2.7 M9.5 1.8v2.7 M6.5 11.5v2.7 M9.5 11.5v2.7 M1.8 6.5h2.7 M1.8 9.5h2.7 M11.5 6.5h2.7 M11.5 9.5h2.7',
  folder: 'M2 4.5h4.2l1.3 1.5H14v7H2z',
  link: 'M6.8 9.2l2.4-2.4 M5.6 7.6L4.2 9a2.3 2.3 0 0 0 3.3 3.3l1.4-1.4 M10.4 8.4L11.8 7a2.3 2.3 0 0 0-3.3-3.3L7.1 5.1',
  scissors: 'M5 4a1.8 1.8 0 1 1-.01 0 M5 12a1.8 1.8 0 1 1-.01 0 M6.4 5.2L13.5 11 M6.4 10.8L13.5 5',
};

export function icon(name, size = 14, cls = '') {
  const d = ICON_PATHS[name] || ICON_PATHS.process;
  return `<svg class="ico ${cls}" width="${size}" height="${size}" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${d}"/></svg>`;
}

/* ---------- Toasts ---------- */
export function toast(type, title, msg = '', ms = 4200) {
  const host = document.getElementById('toasts');
  if (!host) return;
  const glyph = { ok: 'check', err: 'warn', info: 'bolt', warn: 'warn' }[type] || 'bolt';
  const el = document.createElement('div');
  el.className = `toast toast-${type}`;
  el.setAttribute('role', type === 'err' ? 'alert' : 'status');
  el.innerHTML = `<span class="toast-ico">${icon(glyph, 14)}</span>
    <div class="toast-body"><div class="toast-title">${esc(title)}</div>${msg ? `<div class="toast-msg">${esc(msg)}</div>` : ''}</div>
    <span class="toast-bar" style="animation-duration:${ms}ms"></span>`;
  el.addEventListener('click', () => dismiss());
  host.appendChild(el);
  requestAnimationFrame(() => el.classList.add('in'));
  const t = setTimeout(dismiss, ms);
  function dismiss() {
    clearTimeout(t);
    el.classList.remove('in');
    el.classList.add('out');
    setTimeout(() => el.remove(), 260);
  }
}

export async function copyText(text) {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
    } else {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
    toast('ok', 'Copied to clipboard', truncate(text, 90), 2200);
  } catch {
    toast('err', 'Copy failed', 'Clipboard access was denied by the browser');
  }
}

/* ---------- Sparkline (inline SVG) ---------- */
export function sparkline(values, w = 84, h = 22) {
  const v = values.length ? values : [0];
  const max = Math.max(...v), min = Math.min(...v);
  const span = max - min || 1;
  const step = v.length > 1 ? w / (v.length - 1) : w;
  const pts = v.map((y, i) => `${(i * step).toFixed(1)},${(h - 2 - ((y - min) / span) * (h - 4)).toFixed(1)}`);
  const last = pts[pts.length - 1].split(',');
  return `<svg class="spark" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" aria-hidden="true">
    <polyline points="0,${h} ${pts.join(' ')} ${w},${h}" class="spark-area"/>
    <polyline points="${pts.join(' ')}" class="spark-line"/>
    <circle cx="${last[0]}" cy="${last[1]}" r="1.8" class="spark-dot"/></svg>`;
}

/* ---------- Domain helpers ---------- */
const ORIGIN_RULES = [
  [/cursor/i, 'cursor', 'Cursor'],
  [/^(code|code helper|visual studio code|vscode|code - insiders)/i, 'vscode', 'VS Code'],
  [/(idea|webstorm|goland|pycharm|rider|clion|jetbrains)/i, 'jetbrains', 'JetBrains'],
  [/zed/i, 'zed', 'Zed'],
  [/tmux/i, 'tmux', 'tmux'],
  [/zellij/i, 'tmux', 'zellij'],
  [/iterm/i, 'term', 'iTerm2'],
  [/ghostty/i, 'term', 'Ghostty'],
  [/wezterm/i, 'term', 'WezTerm'],
  [/warp/i, 'term', 'Warp'],
  [/alacritty|kitty/i, 'term', 'Terminal'],
  [/^terminal$/i, 'term', 'Terminal'],
  [/docker|containerd|orbstack|colima/i, 'docker', 'Docker'],
];

export function originOf(p) {
  if (p?.docker?.containerId) return { key: 'docker', label: 'Docker', detail: p.docker.containerName || p.docker.image };
  const anc = p?.ancestry || [];
  for (const a of anc) {
    for (const [re, key, label] of ORIGIN_RULES) if (re.test(a.name)) return { key, label, detail: `PID ${a.pid}` };
  }
  const ide = anc.find((a) => a.kind === 'ide');
  if (ide) return { key: 'vscode', label: ide.name, detail: `PID ${ide.pid}` };
  if (p?.isOrphan) return { key: 'orphan', label: 'Orphan', detail: 'adopted by init' };
  if (anc.length <= 2 && anc[0]?.kind === 'init') return { key: 'system', label: anc[0].name, detail: 'system service' };
  return { key: 'system', label: anc[0]?.name || 'unknown', detail: '' };
}

export function gitOf(o) {
  if (!o) return null;
  if (o.git && o.git.repoName) return o.git;
  if (o.gitRepo) return { repoName: o.gitRepo, branch: '', dirty: false, repoRoot: '' };
  return null;
}

export const KIND_LABEL = {
  init: 'init', ide: 'IDE', terminal: 'terminal', shell: 'shell', runner: 'runner', docker: 'docker', process: 'process',
};
