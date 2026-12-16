/* ============================================================
   LS SSH — frontend (no build step, no framework)
   ============================================================ */
(() => {
  'use strict';

  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => Array.from(r.querySelectorAll(s));

  const state = {
    boot: null,
    settings: null,
    connections: [],
    sessions: [],
    current: null,
    ws: null,
    term: null,
    fit: null,
    connState: 'idle',
    sessionClosed: false,
    wsAttempts: 0,
    stats: null,
    cpuHistory: [],
    files: { root: null, rootPath: '', byPath: new Map(), selected: null, home: '', roots: [] },
    editor: { path: '' },
    authMode: 'login',
    ctrlArmed: false,
    bound: false,
    tick: null,
    snippets: [],
    snippetFilter: '',
    ai: null,
    aiMsgs: [],
    aiBusy: false,
    aiOpen: false,
    aiDraft: '',
    aiTools: new Map(),
    aiWaits: new Map(),
    update: null,
    updateDismissed: false,
    cm: null,
    extrasBound: false,
  };

  /* ---------------- utils ---------------- */

  const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

  const fmtBytes = (n) => {
    if (!n || n < 0) return '0 B';
    const u = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
    let i = 0, v = n;
    while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
    return `${v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`;
  };
  const fmtRate = (b) => `${fmtBytes(b)}/s`;
  const pad2 = (n) => String(n).padStart(2, '0');
  const fmtDur = (sec) => {
    sec = Math.max(0, Math.floor(sec || 0));
    const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
    if (d) return `${d}d ${pad2(h)}h`;
    if (h) return `${h}h ${pad2(m)}m`;
    if (m) return `${m}m ${pad2(s)}s`;
    return `${s}s`;
  };
  const fmtTtl = (sec) => {
    if (!sec) return '24h';
    const h = sec / 3600;
    if (h >= 720) return `${Math.round(h / 720)} 个月`;
    if (h >= 24) return `${Math.round(h / 24)} 天`;
    return `${Math.round(h)} 小时`;
  };
  const timeAgo = (iso) => {
    if (!iso) return '未连接';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return '未连接';
    const s = (Date.now() - d.getTime()) / 1000;
    if (s < 60) return '刚刚';
    if (s < 3600) return `${Math.floor(s / 60)} 分钟前`;
    if (s < 86400) return `${Math.floor(s / 3600)} 小时前`;
    if (s < 86400 * 30) return `${Math.floor(s / 86400)} 天前`;
    return d.toLocaleDateString('zh-CN');
  };
  const debounce = (fn, ms) => {
    let t;
    return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
  };

  async function api(path, opts = {}) {
    const headers = Object.assign({ 'X-LS-SSH': '1' }, opts.headers || {});
    let body = opts.body;
    if (body !== undefined && !(body instanceof FormData) && typeof body !== 'string' && !(body instanceof Blob)) {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(body);
    }
    const res = await fetch(path, {
      method: opts.method || 'GET',
      headers,
      body,
      credentials: 'same-origin',
      cache: 'no-store',
    });
    const ct = res.headers.get('content-type') || '';
    const data = ct.includes('application/json') ? await res.json().catch(() => null) : await res.text();
    if (!res.ok) {
      if (res.status === 401 && !path.includes('/api/auth/login')) {
        showAuth('login');
      }
      throw new Error((data && data.error) || `请求失败 (${res.status})`);
    }
    return data;
  }

  let toastTimer = null;
  function toast(msg, isErr = false, ms = 2600) {
    const t = $('#toast');
    t.textContent = msg;
    t.classList.toggle('err', !!isErr);
    t.hidden = false;
    requestAnimationFrame(() => t.classList.add('show'));
    clearTimeout(toastTimer);
    if (ms > 0) {
      toastTimer = setTimeout(() => {
        t.classList.remove('show');
        setTimeout(() => { if (!t.classList.contains('show')) t.hidden = true; }, 220);
      }, ms);
    }
  }

  async function copyText(text) {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
        return true;
      }
    } catch { /* fall through */ }
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.cssText = 'position:fixed;left:-9999px;top:0;opacity:0';
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch { /* ignore */ }
    ta.remove();
    return ok;
  }

  function clipboardCanRead() {
    return !!(window.isSecureContext && navigator.clipboard && navigator.clipboard.readText);
  }

  function pasteIntoTerm(text) {
    if (!text) return;
    if (state.term && typeof state.term.paste === 'function') state.term.paste(text);
    else sendInput(text);
  }

  const LS_RAIL = 'ls-ssh.rail';
  const LS_PANEL = 'ls-ssh.panel';

  function stGet(key, fallback) {
    try {
      const v = localStorage.getItem(key);
      return v === null ? fallback : v;
    } catch { return fallback; }
  }

  function stSet(key, value) {
    try { localStorage.setItem(key, value); } catch { /* private mode */ }
  }

  /* ---------------- modal layer ---------------- */

  const modalStack = [];

  function openModal(id) {
    const m = document.getElementById(id);
    if (!m) return;
    m.hidden = false;
    $('#scrim').hidden = false;
    if (!modalStack.includes(id)) modalStack.push(id);
    const focusable = m.querySelector('input:not([type=hidden]), textarea, select');
    if (focusable) setTimeout(() => focusable.focus({ preventScroll: true }), 80);
  }

  function closeModal(id) {
    const m = document.getElementById(id);
    if (!m || m.hidden) return;
    m.hidden = true;
    const i = modalStack.lastIndexOf(id);
    if (i >= 0) modalStack.splice(i, 1);
    if (!modalStack.length) $('#scrim').hidden = true;
  }

  function closeAllModals() {
    while (modalStack.length) closeModal(modalStack[modalStack.length - 1]);
  }

  function confirmDialog(title, text, okLabel = '删除') {
    return new Promise((resolve) => {
      $('#confirmTitle').textContent = title;
      $('#confirmText').textContent = text;
      $('#confirmOk').textContent = okLabel;
      openModal('confirmModal');
      const done = (v) => { closeModal('confirmModal'); $('#confirmOk').onclick = null; resolve(v); };
      $('#confirmOk').onclick = () => done(true);
      $('#confirmModal').addEventListener('click', (e) => {
        if (e.target.closest('[data-close]')) done(false);
      }, { once: true });
    });
  }

  function promptDialog(title, value, hint = '') {
    return new Promise((resolve) => {
      $('#promptTitle').textContent = title;
      $('#promptHint').textContent = hint;
      const input = $('#promptInput');
      input.value = value || '';
      openModal('promptModal');
      setTimeout(() => { input.focus(); input.select(); }, 60);
      const done = (v) => { closeModal('promptModal'); $('#promptForm').onsubmit = null; resolve(v); };
      $('#promptForm').onsubmit = (e) => { e.preventDefault(); done(input.value.trim()); };
      $('#promptModal').addEventListener('click', (e) => {
        if (e.target.closest('[data-close]')) done(null);
      }, { once: true });
    });
  }

  /* ---------------- menu ---------------- */

  let menuCleanup = null;

  function showMenu(x, y, items) {
    closeMenu();
    const m = $('#ctxMenu');
    m.innerHTML = items.map((it, i) => it.sep
      ? '<div class="ctx-sep"></div>'
      : `<button data-i="${i}" class="${it.danger ? 'danger' : ''}"${it.disabled ? ' disabled' : ''}><svg><use href="#${it.icon}"/></svg><span>${esc(it.label)}</span></button>`).join('');
    m.hidden = false;
    const rect = m.getBoundingClientRect();
    m.style.left = `${Math.min(x, window.innerWidth - rect.width - 10)}px`;
    m.style.top = `${Math.min(y, window.innerHeight - rect.height - 10)}px`;
    m.onclick = (e) => {
      const btn = e.target.closest('button[data-i]');
      if (!btn) return;
      const it = items[Number(btn.dataset.i)];
      closeMenu();
      it.onClick && it.onClick();
    };
    const off = (e) => { if (!m.contains(e.target)) closeMenu(); };
    setTimeout(() => document.addEventListener('pointerdown', off), 0);
    menuCleanup = () => document.removeEventListener('pointerdown', off);
  }

  function closeMenu() {
    const m = $('#ctxMenu');
    if (m.hidden) return;
    m.hidden = true;
    if (menuCleanup) { menuCleanup(); menuCleanup = null; }
  }

  /* ---------------- auth ---------------- */

  function hideBoot() {
    const b = $('#boot');
    if (!b) return;
    b.classList.add('hide');
    // The breathing logo animates its own opacity and can keep painting on
    // top of the card in some Chromium builds; drop the node once faded.
    setTimeout(() => { b.hidden = true; }, 450);
  }

  function showAuth(mode) {
    state.authMode = mode;
    const setup = mode === 'setup';
    hideBoot();
    $('#app').hidden = true;
    $('#auth').hidden = false;
    $('#authTitle').textContent = 'LS SSH';
    $('#authEyebrow').textContent = setup ? 'FIRST RUN' : 'SELF-HOSTED';
    $('#authSub').textContent = setup ? '首次运行，设置一个访问密码。' : '输入访问密码继续。';
    $('#authLabel1').textContent = setup ? '设置密码' : '访问密码';
    $('#authConfirmWrap').hidden = !setup;
    $('#authPass').setAttribute('autocomplete', setup ? 'new-password' : 'current-password');
    $('#authPass').value = '';
    $('#authPass2').value = '';
    $('#authError').textContent = '';
    $('#authSubmit').textContent = setup ? '创建并进入' : '进入工作台';
    const st = state.boot || {};
    $('#authMode').textContent = `${st.mode || 'ls-ssh'} · v${st.version || '1.0.0'}`;
    setTimeout(() => $('#authPass').focus(), 80);
  }

  async function submitAuth(e) {
    e.preventDefault();
    const setup = state.authMode === 'setup';
    const pw = $('#authPass').value;
    const pw2 = $('#authPass2').value;
    const err = $('#authError');
    err.textContent = '';
    if (pw.length < 6) { err.textContent = '密码至少 6 位'; return; }
    if (setup && pw !== pw2) { err.textContent = '两次输入的密码不一致'; return; }
    const btn = $('#authSubmit');
    btn.disabled = true;
    try {
      if (setup) await api('/api/setup', { method: 'POST', body: { password: pw } });
      else await api('/api/auth/login', { method: 'POST', body: { password: pw } });
      await enterApp();
    } catch (ex) {
      err.textContent = ex.message;
      $('#authPass').focus();
    } finally {
      btn.disabled = false;
    }
  }

  /* ---------------- app entry ---------------- */

  async function enterApp() {
    hideBoot();
    $('#auth').hidden = true;
    $('#app').hidden = false;
    try {
      const [settings, conns, sessions] = await Promise.all([
        api('/api/settings'),
        api('/api/connections'),
        api('/api/sessions'),
      ]);
      state.settings = settings;
      state.connections = conns.connections || [];
      state.sessions = sessions.sessions || [];
    } catch (e) {
      toast(e.message, true);
    }
    applySettings();
    applyRailState();
    renderRail();
    renderHome();
    bindApp();
    loadSnippets().catch(() => {});
    loadAI().catch(() => {});
    loadUpdate().catch(() => {});
    startTick();
  }

  /* ---------------- rail / panel layout ---------------- */

  function applyRailState() {
    const collapsed = window.innerWidth > 820 && stGet(LS_RAIL, 'open') === 'closed';
    $('#app').classList.toggle('rail-collapsed', collapsed);
  }

  function setRail(open) {
    if (window.innerWidth <= 820) {
      $('#rail').classList.toggle('open', open);
      return;
    }
    stSet(LS_RAIL, open ? 'open' : 'closed');
    $('#app').classList.toggle('rail-collapsed', !open);
    setTimeout(fitNow, 60);
    setTimeout(fitNow, 320);
  }

  function panelIsOpen() {
    const p = $('#panel');
    if (window.innerWidth <= 1024) return p.classList.contains('open');
    return !p.classList.contains('hide');
  }

  function applyPanelState() {
    const p = $('#panel');
    const stored = stGet(LS_PANEL, null);
    const open = stored === null ? window.innerWidth > 1024 : stored === '1';
    if (window.innerWidth <= 1024) {
      p.classList.remove('hide');
      p.classList.toggle('open', open);
    } else {
      p.classList.remove('open');
      p.classList.toggle('hide', !open);
    }
  }

  function setPanel(open) {
    stSet(LS_PANEL, open ? '1' : '0');
    const p = $('#panel');
    if (window.innerWidth <= 1024) {
      p.classList.remove('hide');
      p.classList.toggle('open', open);
    } else {
      p.classList.remove('open');
      p.classList.toggle('hide', !open);
    }
    setTimeout(fitNow, 60);
    setTimeout(fitNow, 320);
  }

  /* ---------------- rail ---------------- */

  function renderRail() {
    const live = state.sessions;
    $('#liveGroup').hidden = live.length === 0;
    $('#liveCount').textContent = live.length;
    $('#liveList').innerHTML = live.map((s) => `
      <div class="rail-item ${state.current && state.current.id === s.id ? 'active' : ''}" role="button" tabindex="0" data-session="${s.id}">
        <span class="dot ${s.attached > 0 ? 'live' : ''}"></span>
        <span class="rc-body">
          <span class="rc-name">${esc(s.name)}</span>
          <span class="rc-host">${esc(s.user)}@${esc(s.host)}</span>
        </span>
        <span class="rc-more" role="button" tabindex="0" data-session-menu="${s.id}"><svg><use href="#i-more"/></svg></span>
      </div>`).join('');

    const list = state.connections;
    $('#connCount').textContent = list.length;
    $('#connList').innerHTML = list.map((c) => `
      <div class="rail-item" role="button" tabindex="0" data-conn="${c.id}" title="${esc(c.name)} · ${esc(c.user)}@${esc(c.host)}">
        <svg class="file-ico" style="color:var(--text-3)"><use href="#i-server"/></svg>
        <span class="rc-body">
          <span class="rc-name">${esc(c.name)}</span>
          <span class="rc-host">${esc(c.host)}${c.port !== 22 ? ':' + c.port : ''}</span>
        </span>
        <span class="rc-more" role="button" tabindex="0" data-conn-menu="${c.id}"><svg><use href="#i-more"/></svg></span>
      </div>`).join('');
  }

  function renderHome() {
    const list = state.connections;
    $('#serverGrid').innerHTML = list.map((c) => `
      <div class="server-card" role="button" tabindex="0" data-conn="${c.id}">
        <div class="sc-top">
          <span class="sc-icon"><svg><use href="#i-server"/></svg></span>
          <span class="sc-name">${esc(c.name)}</span>
          <button class="sc-more" data-conn-menu="${c.id}" aria-label="更多"><svg><use href="#i-more"/></svg></button>
        </div>
        <div class="sc-host">${esc(c.user)}@${esc(c.host)}:${c.port}</div>
        <div class="sc-meta"><span class="dot"></span>${c.lastUsedAt ? timeAgo(c.lastUsedAt) : '尚未连接'}</div>
      </div>`).join('');
    $('#serverEmpty').hidden = list.length > 0;
  }

  async function refreshConnections() {
    const r = await api('/api/connections');
    state.connections = r.connections || [];
    renderRail();
    renderHome();
  }

  async function refreshSessions() {
    try {
      const r = await api('/api/sessions');
      state.sessions = r.sessions || [];
      renderRail();
    } catch { /* ignore */ }
  }

  /* ---------------- connection modal ---------------- */

  function setAuthTab(which) {
    $$('#authSegment .seg').forEach((b) => b.classList.toggle('active', b.dataset.auth === which));
    $('#passField').hidden = which === 'key';
    $('#keyFields').hidden = which !== 'key';
  }

  function openConnModal(conn) {
    state.connMode = conn ? 'edit' : 'create';
    $('#connEyebrow').textContent = conn ? 'EDIT SERVER' : 'NEW SERVER';
    $('#connTitle').textContent = conn ? '编辑服务器' : '添加服务器';
    $('#fId').value = conn ? conn.id : '';
    $('#fName').value = conn ? conn.name : '';
    $('#fHost').value = conn ? conn.host : '';
    $('#fPort').value = conn ? conn.port : 22;
    $('#fUser').value = conn ? conn.user : '';
    $('#fNote').value = conn ? (conn.note || '') : '';
    $('#fPass').value = '';
    $('#fKey').value = '';
    $('#fPassphrase').value = '';
    $('#fPass').placeholder = conn && conn.hasSecret ? '留空则沿用已保存的凭据' : '登录密码';
    setAuthTab(conn ? conn.auth : 'password');
    $('#testResult').hidden = true;
    openModal('connModal');
  }

  function connPayload() {
    const auth = $('#authSegment .seg.active').dataset.auth;
    return {
      id: $('#fId').value || '',
      name: $('#fName').value.trim(),
      host: $('#fHost').value.trim(),
      port: Number($('#fPort').value) || 22,
      user: $('#fUser').value.trim(),
      auth,
      password: $('#fPass').value,
      privateKey: auth === 'key' ? $('#fKey').value : '',
      passphrase: auth === 'key' ? $('#fPassphrase').value : '',
      note: $('#fNote').value.trim(),
    };
  }

  function showTestResult(res, elId = 'testResult') {
    const box = document.getElementById(elId);
    box.hidden = false;
    box.className = `test-result ${res.ok ? 'ok' : 'bad'}`;
    box.innerHTML = `
      <span class="tr-icon"><svg><use href="#${res.ok ? 'i-check' : 'i-close'}"/></svg></span>
      <span>${esc(res.ok ? '连接成功' : (res.message || '连接失败'))}</span>
      ${res.ok ? `<span class="tr-meta">${res.ms} ms${res.banner ? ' · ' + esc(res.banner) : ''}</span>` : ''}`;
  }

  async function testConn() {
    const btn = $('#testBtn');
    btn.disabled = true;
    btn.textContent = '测试中…';
    try {
      const res = await api('/api/connections/test', { method: 'POST', body: connPayload() });
      showTestResult(res);
    } catch (e) {
      showTestResult({ ok: false, message: e.message });
    } finally {
      btn.disabled = false;
      btn.textContent = '测试连接';
    }
  }

  async function saveConn(mode) {
    const p = connPayload();
    if (!p.name) return toast('请填写名称', true);
    if (!p.host) return toast('请填写主机地址', true);
    if (!p.user) return toast('请填写用户名', true);
    if (!p.id && p.auth === 'password' && !p.password) return toast('请填写登录密码', true);
    if (!p.id && p.auth === 'key' && !p.privateKey) return toast('请粘贴私钥内容', true);
    try {
      let id = p.id;
      if (id) {
        await api(`/api/connections/${id}`, { method: 'PUT', body: p });
      } else {
        const c = await api('/api/connections', { method: 'POST', body: p });
        id = c.id;
      }
      closeModal('connModal');
      await refreshConnections();
      toast('已保存');
      if (mode === 'connect') await connectTo(id);
    } catch (e) {
      toast(e.message, true);
    }
  }

  /* ---------------- local ---------------- */

  function openLocalModal() {
    const st = state.boot || {};
    $('#lUser').value = 'root';
    $('#lPort').value = st.localPort || 22;
    $('#lPass').value = '';
    $('#localResult').hidden = true;
    $('#localHint').textContent = `目标 ${st.localHost || '127.0.0.1'}:${st.localPort || 22}`;
    openModal('localModal');
  }

  async function submitLocal(e) {
    e.preventDefault();
    const body = {
      local: true,
      user: $('#lUser').value.trim() || 'root',
      password: $('#lPass').value,
      port: Number($('#lPort').value) || 22,
    };
    if (!body.password) { showTestResult({ ok: false, message: '请输入本机登录密码' }, 'localResult'); return; }
    const btn = e.target.querySelector('button[type=submit]');
    btn.disabled = true;
    btn.textContent = '连接中…';
    try {
      const r = await api('/api/sessions', { method: 'POST', body });
      closeModal('localModal');
      await openSession(r.session);
    } catch (ex) {
      showTestResult({ ok: false, message: ex.message }, 'localResult');
    } finally {
      btn.disabled = false;
      btn.textContent = '连接';
    }
  }

  /* ---------------- terminal ---------------- */

  const TERM_THEMES = {
    graphite: {
      background: 'rgba(0,0,0,0)', foreground: '#dde1d7', cursor: '#e2a15f', cursorAccent: '#0b0c0b',
      selectionBackground: 'rgba(226,161,95,.24)', selectionForeground: '#f2f3ea',
      black: '#1b1e1a', red: '#d97b6c', green: '#8fbf8b', yellow: '#d8b06a', blue: '#82a9c6',
      magenta: '#b592c4', cyan: '#7fbdb2', white: '#cfd4c8',
      brightBlack: '#5b6157', brightRed: '#e79284', brightGreen: '#a5cfa1', brightYellow: '#e6c384',
      brightBlue: '#9dc0d8', brightMagenta: '#c9aad6', brightCyan: '#96d0c5', brightWhite: '#f0f2e8',
    },
    paper: {
      background: 'rgba(0,0,0,0)', foreground: '#23261f', cursor: '#ac6229', cursorAccent: '#fdfcf8',
      selectionBackground: 'rgba(172,98,41,.18)', selectionForeground: '#111310',
      black: '#23261f', red: '#a83c2c', green: '#3d7250', yellow: '#8a6a18', blue: '#335f80',
      magenta: '#7a4a86', cyan: '#2f6e66', white: '#d9d6cb',
      brightBlack: '#6b6f62', brightRed: '#bf5241', brightGreen: '#4d8763', brightYellow: '#9d7d28',
      brightBlue: '#44749a', brightMagenta: '#91589e', brightCyan: '#3e847b', brightWhite: '#efede4',
    },
  };

  function termTheme() {
    const t = document.documentElement.dataset.theme === 'paper' ? 'paper' : 'graphite';
    return TERM_THEMES[t];
  }

  function monoStack() {
    return getComputedStyle(document.documentElement).getPropertyValue('--mono').trim() || 'monospace';
  }

  // GPU rendering is a big win on phones and 4K screens. It can misbehave on
  // odd drivers, so any failure silently falls back to the DOM renderer.
  function attachRenderer(term) {
    if (!window.WebglAddon || !window.WebglAddon.WebglAddon) return;
    if ((state.settings && state.settings.renderer) === 'dom') return;
    try {
      const addon = new window.WebglAddon.WebglAddon();
      addon.onContextLoss(() => {
        try { addon.dispose(); } catch { /* ignore */ }
        state.webgl = null;
      });
      term.loadAddon(addon);
      state.webgl = addon;
    } catch (e) {
      state.webgl = null;
    }
  }

  function ensureTerm() {
    if (state.term) return;
    const s = state.settings || {};
    const term = new window.Terminal({
      allowTransparency: true,
      convertEol: false,
      cursorBlink: s.cursorBlink !== false,
      cursorStyle: s.cursorStyle || 'bar',
      fontFamily: monoStack(),
      fontSize: s.fontSize || 13,
      lineHeight: 1.28,
      letterSpacing: 0,
      scrollback: s.scrollback || 5000,
      theme: termTheme(),
      macOptionIsMeta: true,
      rightClickSelectsWord: false,
    });
    const fit = new window.FitAddon.FitAddon();
    term.loadAddon(fit);
    term.open($('#terminal'));
    attachRenderer(term);

    term.onData((d) => {
      if (state.ctrlArmed) {
        state.ctrlArmed = false;
        updateCtrlKey();
        d = ctrlify(d);
      }
      sendInput(d);
    });

    term.attachCustomKeyEventHandler((e) => {
      if (e.type !== 'keydown') return true;
      const mod = e.ctrlKey || e.metaKey;
      const key = (e.key || '').toLowerCase();
      if (mod && e.shiftKey && key === 'c') {
        if (term.hasSelection()) {
          e.preventDefault();
          copySelection();
        }
        return false;
      }
      // Ctrl+V / Cmd+V: return false so xterm does not turn it into ^V.
      // The browser's native paste event is caught at document level below.
      if (mod && key === 'v') return false;
      // Ctrl+C copies when a selection exists, otherwise falls through as ^C.
      if (mod && !e.shiftKey && !e.altKey && key === 'c') {
        if (term.hasSelection()) {
          e.preventDefault();
          copySelection();
          return false;
        }
        return true;
      }
      if (e.key === 'Tab' && !e.ctrlKey && !e.metaKey && !e.altKey) return true;
      return true;
    });

    term.onSelectionChange(() => {
      if (state.settings && state.settings.copyOnSelect && term.hasSelection()) {
        copySelection(true);
      }
    });

    state.term = term;
    state.fit = fit;

    const ro = new ResizeObserver(() => fitNow());
    ro.observe($('#termSurface'));

    term.element.addEventListener('contextmenu', (e) => {
      e.preventDefault();
      const hasSel = term.hasSelection();
      const items = [
        { label: '复制', icon: 'i-copy', disabled: !hasSel, onClick: () => copySelection() },
        { label: '粘贴', icon: 'i-upload', onClick: pasteToTerm },
      ];
      if (hasSel) {
        items.push({ label: 'AI 解释选中内容', icon: 'i-spark', onClick: () => explainSelection() });
      }
      items.push(
        { sep: true },
        { label: '全选并复制', icon: 'i-terminal', onClick: () => copyAll() },
        { label: '清屏', icon: 'i-refresh', onClick: () => { term.clear(); sendInput('\f'); } },
      );
      showMenu(e.clientX, e.clientY, items);
    });
  }

  function explainSelection() {
    const sel = state.term ? state.term.getSelection() : '';
    if (!sel.trim()) {
      toast('先在终端里选中一段内容', true);
      return;
    }
    const text = sel.length > 4000 ? `${sel.slice(0, 4000)}\n…（已截断）` : sel;
    openAIDrawer();
    submitAI(`解释下面这段终端内容：它在做什么，有没有异常或风险？如果报错，给出原因和修复命令。\n\n\`\`\`\n${text}\n\`\`\``);
  }

  function ctrlify(d) {
    if (!d) return d;
    const c = d.charCodeAt(0);
    if (c >= 97 && c <= 122) return String.fromCharCode(c - 96) + d.slice(1);
    if (c >= 65 && c <= 90) return String.fromCharCode(c - 64) + d.slice(1);
    return d;
  }

  function updateCtrlKey() {
    const b = $('#mobileKeys button[data-k="ctrl"]');
    if (b) b.classList.toggle('on', state.ctrlArmed);
  }

  function fitNow() {
    if (!state.fit) return;
    try { state.fit.fit(); } catch { /* hidden */ }
    if (state.term) {
      $('#slSize').textContent = `${state.term.cols}×${state.term.rows}`;
      if (state.ws && state.ws.readyState === 1) {
        state.ws.send(JSON.stringify({ t: 'resize', cols: state.term.cols, rows: state.term.rows }));
      }
    }
  }

  const fitDebounced = debounce(fitNow, 120);

  function sendInput(text) {
    if (!state.ws || state.ws.readyState !== 1) return;
    state.ws.send(new TextEncoder().encode(text));
  }

  async function copySelection(silent = false) {
    if (!state.term) return;
    const sel = state.term.getSelection();
    if (!sel) {
      if (!silent) toast('没有选中内容', true);
      return;
    }
    const ok = await copyText(sel);
    if (!silent) toast(ok ? '已复制选中内容' : '复制失败', !ok);
    if (state.term) state.term.focus();
  }

  function copyAll() {
    if (!state.term) return;
    const buf = state.term.buffer.active;
    const lines = [];
    for (let i = 0; i < buf.length; i++) {
      const line = buf.getLine(i);
      if (line) lines.push(line.translateToString(true));
    }
    while (lines.length && !lines[lines.length - 1].trim()) lines.pop();
    copyText(lines.join('\n')).then((ok) => toast(ok ? '已复制终端全部内容' : '复制失败', !ok));
  }

  function openPasteModal() {
    const area = $('#pasteArea');
    if (area) area.value = '';
    openModal('pasteModal');
    setTimeout(() => { if (area) area.focus(); }, 80);
  }

  function sendPasteModal() {
    const area = $('#pasteArea');
    const text = area ? area.value : '';
    closeModal('pasteModal');
    if (!text) { toast('没有内容可发送', true); return; }
    pasteIntoTerm(text);
    if (state.term) state.term.focus();
  }

  async function pasteToTerm() {
    if (clipboardCanRead()) {
      try {
        const t = await navigator.clipboard.readText();
        if (t) { pasteIntoTerm(t); return; }
        toast('剪贴板是空的');
        return;
      } catch { /* permission denied → use the paste box */ }
    }
    openPasteModal();
  }

  function connectWS(id) {
    closeWS();
    state.sessionClosed = false;
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const ws = new WebSocket(`${proto}://${location.host}/api/ws?id=${encodeURIComponent(id)}`);
    ws.binaryType = 'arraybuffer';
    state.ws = ws;
    setConnState('connecting');

    ws.onopen = () => {
      state.wsAttempts = 0;
      setConnState('live');
      setTimeout(fitNow, 30);
    };

    ws.onmessage = (ev) => {
      if (typeof ev.data === 'string') {
        let m;
        try { m = JSON.parse(ev.data); } catch { return; }
        handleCtrl(m);
      } else if (state.term) {
        state.term.write(new Uint8Array(ev.data));
      }
    };

    ws.onclose = () => {
      if (state.sessionClosed) return;
      if (state.ws !== ws) return;
      setConnState('reconnect');
      state.wsAttempts += 1;
      if (state.wsAttempts <= 5) {
        setTimeout(() => {
          if (state.current && !state.sessionClosed) connectWS(state.current.id);
        }, Math.min(400 * state.wsAttempts, 2000));
      } else {
        showOverlay('连接已中断', '重新连接');
      }
    };
  }

  function closeWS() {
    if (state.ws) {
      const ws = state.ws;
      state.ws = null;
      ws.onclose = null;
      try { ws.close(); } catch { /* ignore */ }
    }
  }

  function handleCtrl(m) {
    switch (m.t) {
      case 'reset':
        if (state.term) state.term.reset();
        break;
      case 'stats':
        state.stats = m.data;
        renderStats(m.data);
        break;
      case 'exit':
        state.sessionClosed = true;
        setConnState('closed');
        showOverlay(m.code === 0 ? '会话已结束' : `会话已断开 (exit ${m.code})`, '重新连接');
        break;
      case 'expired':
        state.sessionClosed = true;
        setConnState('closed');
        showOverlay('会话已超过保持时长，已在后台结束', '重新连接');
        break;
      case 'error':
        toast(m.message || '会话错误', true);
        break;
      default:
        break;
    }
  }

  const CONN_TEXT = {
    idle: '未连接', connecting: '连接中', live: '已连接', reconnect: '重连中', closed: '已断开',
  };

  function setConnState(s) {
    state.connState = s;
    const dot = $('#tbDot');
    const txt = $('#tbStatus');
    if (!dot || !txt) return;
    dot.className = `dot ${s === 'live' ? 'live' : s === 'connecting' || s === 'reconnect' ? 'busy' : 'off'}`;
    txt.textContent = CONN_TEXT[s] || s;
  }

  function showOverlay(text, action) {
    $('#overlayText').textContent = text;
    $('#overlayAction').textContent = action;
    $('#termOverlay').hidden = false;
  }

  /* ---------------- workspace ---------------- */

  async function connectTo(id) {
    try {
      toast('正在连接…', false, 1400);
      const r = await api('/api/sessions', { method: 'POST', body: { connectionId: id } });
      await openSession(r.session);
    } catch (e) {
      toast(e.message, true, 4200);
    }
  }

  async function openSession(info) {
    closeMenu();
    closeAllModals();
    state.current = info;
    state.stats = null;
    state.cpuHistory = [];
    state.files.root = null;
    state.files.selected = null;

    $('#homeView').hidden = true;
    $('#termView').hidden = false;
    document.title = `${info.name} · LS SSH`;
    $('#tbName').textContent = info.name;
    $('#tbHost').textContent = `${info.user}@${info.host}:${info.port}`;
    $('#slUser').textContent = `${info.user}@${info.host}`;
    $('#slTtl').textContent = `保持 ${fmtTtl(info.ttlSeconds)}`;
    $('#tbUptime').textContent = '';
    $('#termOverlay').hidden = true;

    if (window.innerWidth <= 820) $('#rail').classList.remove('open');

    ensureTerm();
    state.term.reset();
    setConnState('connecting');

    requestAnimationFrame(() => {
      fitNow();
      setTimeout(fitNow, 120);
      if (state.term) state.term.focus();
    });

    connectWS(info.id);
    loadFiles('');

    applyPanelState();
    renderRail();
    await refreshSessions();
    renderRail();
  }

  function goHome() {
    closeWS();
    state.current = null;
    state.sessionClosed = false;
    $('#termView').hidden = true;
    $('#homeView').hidden = false;
    document.title = 'LS SSH · SSH 工作台';
    $('#tbUptime').textContent = '';
    refreshSessions();
  }

  function startTick() {
    if (state.tick) clearInterval(state.tick);
    state.tick = setInterval(() => {
      if (!state.current) return;
      const created = new Date(state.current.createdAt).getTime();
      if (created && state.connState === 'live') {
        $('#tbUptime').textContent = fmtDur((Date.now() - created) / 1000);
      }
      const last = new Date(state.current.lastActiveAt || state.current.createdAt).getTime();
      const left = state.current.ttlSeconds - (Date.now() - last) / 1000;
      $('#slTtl').textContent = left > 0 ? `保持 ${fmtDur(left)}` : '即将结束';
    }, 1000);
  }

  /* ---------------- files ---------------- */

  async function loadFiles(path) {
    const sid = state.current && state.current.id;
    if (!sid) return;
    const q = path ? `&path=${encodeURIComponent(path)}` : '';
    try {
      const data = await api(`/api/files/list?session=${sid}${q}`);
      state.files.rootPath = data.path;
      state.files.home = data.home;
      state.files.roots = data.roots || [];
      state.files.root = { name: data.path, path: data.path, dir: true, open: true, children: data.entries || [] };
      state.files.selected = null;
      indexTree();
      $('#filesPath').textContent = data.path;
      $('#filesPath').title = data.path;
      renderTree();
    } catch (e) {
      toast(e.message, true);
    }
  }

  function indexTree() {
    const map = new Map();
    const walk = (n) => {
      map.set(n.path, n);
      if (n.children) n.children.forEach(walk);
    };
    if (state.files.root) walk(state.files.root);
    state.files.byPath = map;
  }

  function renderTree() {
    const tree = $('#filesTree');
    const rows = [];
    const walk = (node, depth) => {
      for (const c of node.children || []) {
        rows.push(fileRow(c, depth));
        if (c.dir && c.open && c.children) walk(c, depth + 1);
      }
    };
    if (state.files.root) walk(state.files.root, 0);
    tree.innerHTML = rows.length ? rows.join('') : '<div class="files-empty">空目录</div>';
    $('#filesEmpty').hidden = true;
    indexTree();
  }

  const BIN_EXT = /\.(png|jpe?g|gif|webp|bmp|ico|icns|pdf|zip|gz|tgz|bz2|xz|7z|rar|tar|exe|dll|so|dylib|bin|dat|db|sqlite|mp3|mp4|m4a|mov|avi|mkv|wav|ogg|woff2?|ttf|otf|eot|class|jar|wasm)$/i;

  function fileRow(e, depth) {
    const open = !!e.open;
    const canEdit = !e.dir && !BIN_EXT.test(e.name);
    const twist = e.dir
      ? `<span class="file-twist ${open ? 'open' : ''}" data-twist="1"><svg><use href="#i-chevron"/></svg></span>`
      : '<span class="file-twist empty"></span>';
    return `<div class="file-row ${e.dir ? 'is-dir' : ''} ${state.files.selected === e.path ? 'selected' : ''}"
      data-path="${esc(e.path)}" data-dir="${e.dir ? 1 : 0}" style="padding-left:${5 + depth * 13}px">
      ${twist}
      <svg class="file-ico"><use href="#${e.dir ? 'i-folder' : 'i-file'}"/></svg>
      <span class="file-name" title="${esc(e.name)}">${esc(e.name)}</span>
      ${e.dir ? '' : `<span class="file-size">${fmtBytes(e.size)}</span>`}
      <span class="file-actions">
        ${canEdit ? '<button data-act="edit" title="在线编辑"><svg><use href="#i-code"/></svg></button>' : ''}
        ${e.dir ? '' : '<button data-act="download" title="下载"><svg><use href="#i-download"/></svg></button>'}
        <button data-act="rename" title="重命名"><svg><use href="#i-edit"/></svg></button>
        <button data-act="delete" class="del" title="删除"><svg><use href="#i-trash"/></svg></button>
      </span>
    </div>`;
  }

  async function toggleDir(node) {
    if (node.open) {
      node.open = false;
      renderTree();
      return;
    }
    if (!node.children) {
      try {
        const data = await api(`/api/files/list?session=${state.current.id}&path=${encodeURIComponent(node.path)}`);
        node.children = data.entries || [];
      } catch (e) {
        toast(e.message, true);
        return;
      }
    }
    node.open = true;
    renderTree();
  }

  async function handleFileAction(act, node) {
    if (act === 'edit') {
      openEditor(node);
      return;
    }
    if (act === 'download') {
      window.location.href = `/api/files/download?session=${state.current.id}&path=${encodeURIComponent(node.path)}`;
      return;
    }
    if (act === 'rename') {
      const next = await promptDialog('重命名', node.name, node.path);
      if (!next || next === node.name) return;
      const dir = node.path.slice(0, node.path.lastIndexOf('/') + 1);
      try {
        await api('/api/files/rename', { method: 'POST', body: { session: state.current.id, from: node.path, to: dir + next } });
        toast('已重命名');
        await loadFiles(state.files.rootPath);
      } catch (e) { toast(e.message, true); }
      return;
    }
    if (act === 'delete') {
      const ok = await confirmDialog('删除', `确定删除 ${node.name}？${node.dir ? '目录及其内容将一并删除。' : ''}`, '删除');
      if (!ok) return;
      try {
        await api('/api/files/delete', { method: 'POST', body: { session: state.current.id, paths: [node.path] } });
        toast('已删除');
        await loadFiles(state.files.rootPath);
      } catch (e) { toast(e.message, true); }
    }
  }

  const CM_MODES = [
    [/\.jsonc?$/i, { name: 'javascript', json: true }],
    [/\.(m?js|cjs|jsx|ts|tsx)$/i, 'javascript'],
    [/\.css$/i, 'css'],
    [/\.(html?|vue|svelte|ejs|hbs)$/i, 'htmlmixed'],
    [/\.(xml|svg|plist)$/i, 'xml'],
    [/\.php\d?$/i, 'php'],
    [/\.sql$/i, 'sql'],
    [/\.(md|markdown|mdx)$/i, 'markdown'],
    [/\.(sh|bash|zsh|fish|ksh)$/i, 'shell'],
    [/\.ya?ml$/i, 'yaml'],
    [/\.py$/i, 'python'],
    [/\.go$/i, 'go'],
    [/\.(c|h|cc|hh|cpp|hpp|java|cs|rs|kt|kts|swift|scala)$/i, 'clike'],
    [/\.(ini|conf|cfg|env|properties|toml)$/i, 'properties'],
    [/\.(diff|patch)$/i, 'diff'],
  ];

  function cmModeFor(path) {
    const p = String(path || '');
    for (const [re, mode] of CM_MODES) {
      if (re.test(p)) return mode;
    }
    // Shell scripts often have no extension.
    if (/(^|\/)\.?(bashrc|zshrc|profile|bash_profile|bash_aliases)$/.test(p)) return 'shell';
    return 'text/plain';
  }

  function ensureCM() {
    if (state.cm) return state.cm;
    if (!window.CodeMirror) return null;
    const host = $('#editorArea');
    if (!host) return null;
    state.cm = window.CodeMirror.fromTextArea(host, {
      mode: 'text/plain',
      theme: 'ls-ssh',
      lineNumbers: true,
      lineWrapping: false,
      indentUnit: 2,
      tabSize: 2,
      viewportMargin: 24,
      matchBrackets: true,
      styleActiveLine: true,
      extraKeys: {
        'Ctrl-S': () => saveEditor(),
        'Cmd-S': () => saveEditor(),
        'Ctrl-F': 'findPersistent',
        'Cmd-F': 'findPersistent',
      },
    });
    return state.cm;
  }

  async function openEditor(node) {
    if (node.dir) return;
    try {
      const data = await api(`/api/files/read?session=${state.current.id}&path=${encodeURIComponent(node.path)}`);
      state.editor.path = node.path;
      $('#editorTitle').textContent = node.name;
      $('#editorMeta').textContent = `${fmtBytes(data.size)}${data.truncated ? ' · 已截断' : ''}`;
      $('#editorNote').hidden = !data.truncated;
      openModal('editorModal');
      const cm = ensureCM();
      if (cm) {
        cm.setOption('mode', cmModeFor(node.path));
        cm.setValue(data.content);
        cm.clearHistory();
        cm.setCursor({ line: 0, ch: 0 });
        setTimeout(() => {
          cm.refresh();
          cm.focus();
        }, 50);
      } else {
        $('#editorArea').value = data.content;
      }
    } catch (e) {
      toast(e.message, true);
    }
  }

  async function saveEditor() {
    if (!state.editor.path) return;
    const btn = $('#editorSave');
    btn.disabled = true;
    try {
      const content = state.cm ? state.cm.getValue() : $('#editorArea').value;
      await api('/api/files/write', {
        method: 'POST',
        body: { session: state.current.id, path: state.editor.path, content },
      });
      closeModal('editorModal');
      toast('已保存');
      if (state.current) loadFiles(state.files.rootPath).catch(() => {});
    } catch (e) {
      toast(e.message, true);
    } finally {
      btn.disabled = false;
    }
  }

  function uploadFiles(fileList, dir) {
    if (!fileList || !fileList.length) return;
    const fd = new FormData();
    for (const f of fileList) fd.append('file', f, f.name);
    const xhr = new XMLHttpRequest();
    xhr.open('POST', `/api/files/upload?session=${state.current.id}&path=${encodeURIComponent(dir)}`);
    xhr.setRequestHeader('X-LS-SSH', '1');
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) toast(`上传中 ${Math.round((e.loaded / e.total) * 100)}%`, false, 0);
    };
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        toast('上传完成');
        loadFiles(state.files.rootPath);
      } else {
        let msg = '上传失败';
        try { msg = JSON.parse(xhr.responseText).error || msg; } catch { /* ignore */ }
        toast(msg, true);
      }
    };
    xhr.onerror = () => toast('上传失败', true);
    xhr.send(fd);
  }

  /* ---------------- monitor ---------------- */

  function renderStats(s) {
    if (!s) return;
    const cpu = Math.round(s.cpu || 0);
    $('#cpuVal').textContent = `${cpu}%`;
    $('#cpuFoot').textContent = `${s.cpus || '—'} 核 · 负载 ${(s.load || []).map((n) => Number(n).toFixed(2)).join('  ')}`;
    $('#loadVal').textContent = (s.load && s.load[0] ? Number(s.load[0]).toFixed(2) : '—');
    $('#loadSub').textContent = s.load ? `${Number(s.load[1]).toFixed(2)} / ${Number(s.load[2]).toFixed(2)}` : '';

    const memPct = s.mem && s.mem.total ? Math.round((s.mem.used / s.mem.total) * 100) : 0;
    $('#memVal').textContent = `${memPct}%`;
    $('#memSub').textContent = s.mem && s.mem.total ? `${fmtBytes(s.mem.used)} / ${fmtBytes(s.mem.total)}` : '—';

    $('#rxVal').textContent = fmtRate(s.net ? s.net.rxBps : 0);
    $('#rxSub').textContent = s.net ? `累计 ${fmtBytes(s.net.rxTotal)}` : '';
    $('#txVal').textContent = fmtRate(s.net ? s.net.txBps : 0);
    $('#txSub').textContent = s.net ? `累计 ${fmtBytes(s.net.txTotal)}` : '';

    const disks = (s.disks || []).slice(0, 4);
    $('#diskCount').textContent = (s.disks || []).length;
    $('#diskList').innerHTML = disks.map((d) => {
      const cls = d.pct > 90 ? 'crit' : d.pct > 75 ? 'warn' : '';
      return `<div class="disk">
        <div class="disk-top"><span class="d-mount" title="${esc(d.fs)}">${esc(d.mount)}</span><span class="d-pct">${fmtBytes(d.used)} / ${fmtBytes(d.total)}</span></div>
        <div class="bar"><i class="${cls}" style="width:${Math.min(100, d.pct)}%"></i></div>
      </div>`;
    }).join('') || '<div class="disk"><div class="disk-top"><span class="d-mount">无可用磁盘信息</span></div></div>';

    if (typeof s.cpu === 'number') {
      state.cpuHistory.push(s.cpu);
      if (state.cpuHistory.length > 60) state.cpuHistory.shift();
      drawCPU();
    }

    const rows = [
      ['系统', s.os || '—'],
      ['内核', s.kernel || '—'],
      ['架构', s.arch || '—'],
      ['主机名', s.hostname || '—'],
      ['CPU', s.cpus ? `${s.cpus} 核` : '—'],
      ['进程', s.procs ? String(s.procs) : '—'],
      ['运行时长', s.uptime ? fmtDur(s.uptime) : '—'],
      ['内存', s.mem && s.mem.total ? fmtBytes(s.mem.total) : '—'],
      ['交换', s.mem && s.mem.swapTotal ? `${fmtBytes(s.mem.swapUsed)} / ${fmtBytes(s.mem.swapTotal)}` : '未启用'],
    ];
    $('#infoList').innerHTML = rows.map(([k, v]) => `<div class="info-row"><span class="k">${k}</span><span class="v" title="${esc(v)}">${esc(v)}</span></div>`).join('');
    $('#monitorTs').textContent = `采样 ${new Date(s.ts || Date.now()).toLocaleTimeString('zh-CN')}`;
  }

  function drawCPU() {
    const c = $('#cpuChart');
    if (!c) return;
    const w = c.clientWidth;
    if (!w) return;
    const h = 64;
    const dpr = window.devicePixelRatio || 1;
    c.width = Math.round(w * dpr);
    c.height = Math.round(h * dpr);
    const ctx = c.getContext('2d');
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);

    const accent = getComputedStyle(document.documentElement).getPropertyValue('--accent').trim() || '#e2a15f';
    const lineCol = getComputedStyle(document.documentElement).getPropertyValue('--line').trim() || 'rgba(255,255,255,.08)';

    ctx.strokeStyle = lineCol;
    ctx.lineWidth = 1;
    [0.25, 0.5, 0.75].forEach((p) => {
      ctx.beginPath();
      ctx.moveTo(0, Math.round(h * p) + 0.5);
      ctx.lineTo(w, Math.round(h * p) + 0.5);
      ctx.stroke();
    });

    const vals = state.cpuHistory;
    if (!vals.length) return;
    const n = Math.max(vals.length, 2);
    const x = (i) => (i / (n - 1)) * w;
    const y = (v) => h - 2 - (Math.min(100, Math.max(0, v)) / 100) * (h - 6);

    ctx.beginPath();
    ctx.moveTo(x(0), y(vals[0]));
    for (let i = 1; i < vals.length; i++) ctx.lineTo(x(i), y(vals[i]));
    const grad = ctx.createLinearGradient(0, 0, 0, h);
    grad.addColorStop(0, hexA(accent, 0.22));
    grad.addColorStop(1, hexA(accent, 0));
    ctx.lineTo(x(vals.length - 1), h);
    ctx.lineTo(x(0), h);
    ctx.closePath();
    ctx.fillStyle = grad;
    ctx.fill();

    ctx.beginPath();
    ctx.moveTo(x(0), y(vals[0]));
    for (let i = 1; i < vals.length; i++) ctx.lineTo(x(i), y(vals[i]));
    ctx.strokeStyle = accent;
    ctx.lineWidth = 1.5;
    ctx.lineJoin = 'round';
    ctx.lineCap = 'round';
    ctx.stroke();

    const lastX = x(vals.length - 1), lastY = y(vals[vals.length - 1]);
    ctx.beginPath();
    ctx.arc(lastX, lastY, 2.2, 0, Math.PI * 2);
    ctx.fillStyle = accent;
    ctx.fill();
  }

  function hexA(hex, a) {
    const h = hex.replace('#', '');
    if (h.length !== 6) return `rgba(226,161,95,${a})`;
    const n = parseInt(h, 16);
    return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${a})`;
  }

  /* ---------------- settings ---------------- */

  const PRESETS = {
    mist: 'radial-gradient(120% 100% at 0% 0%, #7c8f86, #2b3230 62%, #151917)',
    dusk: 'linear-gradient(160deg, #6e4a33, #2a211c 66%, #17130f)',
    forest: 'linear-gradient(150deg, #2f4a39, #16211a 62%, #0e1410)',
  };

  function bgValue(s) {
    const bg = s.background || '';
    const dim = s.backgroundDim ?? 0.6;
    if (bg.startsWith('preset:')) {
      const key = bg.slice(7);
      return { image: PRESETS[key] || 'none', dim };
    }
    if (bg.startsWith('image:')) {
      return { image: `url(/api/background/${encodeURIComponent(bg.slice(6))})`, dim };
    }
    return { image: 'none', dim: 0 };
  }

  function applySettings() {
    const s = state.settings;
    if (!s) return;
    document.documentElement.dataset.theme = s.theme || 'graphite';
    const root = document.documentElement.style;
    root.setProperty('--term-opacity', String(s.terminalOpacity ?? 0.86));
    root.setProperty('--term-blur', `${s.terminalBlur ?? 0}px`);
    const bg = bgValue(s);
    root.setProperty('--term-bg', bg.image);
    root.setProperty('--bg-dim', String(bg.dim));
    root.setProperty('--bg-blur', `${s.backgroundBlur ?? 16}px`);
    if (state.term) {
      state.term.options.fontSize = s.fontSize || 13;
      state.term.options.cursorStyle = s.cursorStyle || 'bar';
      state.term.options.cursorBlink = s.cursorBlink !== false;
      state.term.options.scrollback = s.scrollback || 5000;
      state.term.options.theme = termTheme();
      setTimeout(fitNow, 30);
    }
  }

  const saveSettingsDebounced = debounce(async () => {
    if (!state.settings) return;
    try {
      state.settings = await api('/api/settings', { method: 'PUT', body: state.settings });
      applySettings();
    } catch (e) {
      toast(e.message, true);
    }
  }, 260);

  function patchSettings(patch, immediate = false) {
    state.settings = Object.assign({}, state.settings, patch);
    applySettings();
    if (immediate) {
      api('/api/settings', { method: 'PUT', body: state.settings }).catch((e) => toast(e.message, true));
    } else {
      saveSettingsDebounced();
    }
  }

  function buildBgGrid() {
    const s = state.settings || {};
    const grid = $('#bgGrid');
    const items = [
      { key: '', label: '无', cls: 'none' },
      { key: 'preset:mist', label: '雾', cls: 'mist' },
      { key: 'preset:dusk', label: '暮', cls: 'dusk' },
      { key: 'preset:forest', label: '林', cls: 'forest' },
    ];
    let html = items.map((it) => `
      <button type="button" class="bg-swatch ${it.cls} ${s.background === it.key ? 'active' : ''}" data-bg="${it.key}">
        <span>${it.label}</span>
      </button>`).join('');
    if ((s.background || '').startsWith('image:')) {
      html += `<button type="button" class="bg-swatch image active" data-bg="${esc(s.background)}" style="background-image:url(/api/background/${encodeURIComponent(s.background.slice(6))})"><span>自定义</span></button>`;
    }
    grid.innerHTML = html;
  }

  function openSettings() {
    const s = state.settings || {};
    buildBgGrid();
    $$('#themeSeg .seg').forEach((b) => b.classList.toggle('active', b.dataset.theme === (s.theme || 'graphite')));
    $('#opacityRange').value = Math.round((s.terminalOpacity ?? 0.86) * 100);
    $('#opacityVal').textContent = `${Math.round((s.terminalOpacity ?? 0.86) * 100)}%`;
    $('#blurRange').value = s.backgroundBlur ?? 16;
    $('#blurVal').textContent = `${s.backgroundBlur ?? 16}px`;
    $('#dimRange').value = Math.round((s.backgroundDim ?? 0.6) * 100);
    $('#dimVal').textContent = `${Math.round((s.backgroundDim ?? 0.6) * 100)}%`;
    $('#fontVal').textContent = s.fontSize || 13;
    $('#rendererSel').value = s.renderer || 'auto';
    $('#cursorSel').value = s.cursorStyle || 'bar';
    $('#copyOnSelect').checked = !!s.copyOnSelect;
    $('#keepaliveSel').value = String(s.keepaliveSec || 30);
    $('#scrollbackSel').value = String(s.scrollback || 5000);

    const ttl = s.sessionTTLHours || 24;
    const known = ['1', '6', '12', '24', '72', '168', '720'];
    if (known.includes(String(Math.round(ttl)))) {
      $('#ttlSel').value = String(Math.round(ttl));
      $('#ttlCustomRow').hidden = true;
    } else {
      $('#ttlSel').value = 'custom';
      $('#ttlCustomRow').hidden = false;
      $('#ttlCustom').value = ttl;
    }
    $('#pwdError').textContent = '';
    $('#pwdCurrent').value = '';
    $('#pwdNext').value = '';
    const st = state.boot || {};
    $('#aboutVersion').textContent = st.version || '—';
    $('#aboutMode').textContent = st.mode || '—';
    if (state.ai) fillAIConfig(state.ai);
    renderUpdate();
    $('#aiSaveHint').textContent = '';
    openModal('settingsDrawer');
  }

  async function uploadBackground(file) {
    if (!file) return;
    try {
      toast('正在上传背景…', false, 0);
      const settings = await api('/api/settings/background', {
        method: 'POST',
        body: file,
        headers: { 'Content-Type': file.type || 'application/octet-stream' },
      });
      state.settings = settings;
      applySettings();
      buildBgGrid();
      toast('背景已更新');
    } catch (e) {
      toast(e.message, true);
    }
  }

  async function clearBackground() {
    try {
      state.settings = await api('/api/settings/background', { method: 'DELETE' });
      applySettings();
      buildBgGrid();
      toast('已移除背景');
    } catch (e) {
      toast(e.message, true);
    }
  }

  /* ---------------- events ---------------- */

  function bindApp() {
    if (state.bound) return;
    state.bound = true;
    bindExtras();

    // auth
    $('#authForm').addEventListener('submit', submitAuth);

    // nav
    $('#newSessionBtn').addEventListener('click', () => openConnModal(null));
    $('#addServerBtn').addEventListener('click', () => openConnModal(null));
    $('#railAdd').addEventListener('click', () => openConnModal(null));
    $('#remoteCard').addEventListener('click', () => openConnModal(null));
    $('#localCard').addEventListener('click', openLocalModal);
    $('#settingsBtn').addEventListener('click', openSettings);
    $('#lockBtn').addEventListener('click', async () => {
      await api('/api/auth/logout', { method: 'POST' });
      location.reload();
    });
    $('#backBtn').addEventListener('click', goHome);
    $('#panelBtn').addEventListener('click', () => setPanel(!panelIsOpen()));
    $('#panelClose').addEventListener('click', () => setPanel(false));
    $('#copyBtn').addEventListener('click', () => {
      const sel = state.term && state.term.getSelection();
      if (sel) copySelection(); else copyAll();
    });
    $('#clearBtn').addEventListener('click', () => {
      if (state.term) state.term.clear();
      sendInput('\f');
    });
    $('#closeSessionBtn').addEventListener('click', async () => {
      const ok = await confirmDialog('断开会话', '会话将在服务器端结束，终端内容不会保留。', '断开');
      if (!ok || !state.current) return;
      try { await api(`/api/sessions/${state.current.id}`, { method: 'DELETE' }); } catch { /* ignore */ }
      state.sessionClosed = true;
      goHome();
      toast('会话已断开');
    });
    $('#overlayAction').addEventListener('click', async () => {
      if (!state.current) return;
      if (state.sessionClosed) {
        const info = state.current;
        goHome();
        if (info.connectionId) await connectTo(info.connectionId);
        else openLocalModal();
        return;
      }
      connectWS(state.current.id);
      $('#termOverlay').hidden = true;
    });

    // rail delegation
    $('#liveList').addEventListener('click', (e) => {
      const more = e.target.closest('[data-session-menu]');
      if (more) {
        e.stopPropagation();
        const id = more.dataset.sessionMenu;
        const r = more.getBoundingClientRect();
        showMenu(r.right - 6, r.bottom + 4, [
          { label: '打开', icon: 'i-terminal', onClick: () => openSessionById(id) },
          { label: '复制地址', icon: 'i-copy', onClick: () => {
            const s = state.sessions.find((x) => x.id === id);
            if (s) copyText(`${s.user}@${s.host}`).then(() => toast('已复制'));
          } },
          { sep: true },
          { label: '结束会话', icon: 'i-power', danger: true, onClick: async () => {
            try { await api(`/api/sessions/${id}`, { method: 'DELETE' }); } catch { /* ignore */ }
            if (state.current && state.current.id === id) goHome();
            refreshSessions();
          } },
        ]);
        return;
      }
      const item = e.target.closest('[data-session]');
      if (item) openSessionById(item.dataset.session);
    });

    $('#liveList').addEventListener('keydown', (e) => {
      if (e.key !== 'Enter' && e.key !== ' ') return;
      const item = e.target.closest('[data-session]');
      if (item) { e.preventDefault(); openSessionById(item.dataset.session); }
    });

    const connMenu = (anchor, id) => {
      const r = anchor.getBoundingClientRect();
      const c = state.connections.find((x) => x.id === id);
      if (!c) return;
      showMenu(r.right - 12, r.bottom + 4, [
        { label: '连接', icon: 'i-terminal', onClick: () => connectTo(id) },
        { label: '测试连接', icon: 'i-check', onClick: async () => {
          toast('测试中…', false, 0);
          try {
            const res = await api(`/api/connections/${id}/test`, { method: 'POST' });
            toast(res.ok ? `连接成功 · ${res.ms} ms` : (res.message || '连接失败'), !res.ok, 3200);
          } catch (err) { toast(err.message, true); }
        } },
        { label: '编辑', icon: 'i-edit', onClick: () => openConnModal(c) },
        { sep: true },
        { label: '删除', icon: 'i-trash', danger: true, onClick: async () => {
          const ok = await confirmDialog('删除服务器', `确定删除「${c.name}」？已保存的凭据会一并移除。`, '删除');
          if (!ok) return;
          try { await api(`/api/connections/${id}`, { method: 'DELETE' }); await refreshConnections(); toast('已删除'); }
          catch (err) { toast(err.message, true); }
        } },
      ]);
    };

    $('#connList').addEventListener('click', (e) => {
      const more = e.target.closest('[data-conn-menu]');
      if (more) { e.stopPropagation(); connMenu(more, more.dataset.connMenu); return; }
      const item = e.target.closest('[data-conn]');
      if (item) connectTo(item.dataset.conn);
    });
    $('#connList').addEventListener('keydown', (e) => {
      if (e.key !== 'Enter') return;
      const item = e.target.closest('[data-conn]');
      if (item) connectTo(item.dataset.conn);
    });
    $('#serverGrid').addEventListener('click', (e) => {
      const more = e.target.closest('[data-conn-menu]');
      if (more) { e.stopPropagation(); connMenu(more, more.dataset.connMenu); return; }
      const card = e.target.closest('[data-conn]');
      if (card) connectTo(card.dataset.conn);
    });
    $('#serverGrid').addEventListener('keydown', (e) => {
      if (e.key !== 'Enter') return;
      const card = e.target.closest('[data-conn]');
      if (card) connectTo(card.dataset.conn);
    });

    // conn modal
    $('#authSegment').addEventListener('click', (e) => {
      const b = e.target.closest('.seg');
      if (b) setAuthTab(b.dataset.auth);
    });
    $('#testBtn').addEventListener('click', testConn);
    $('#connForm').addEventListener('submit', (e) => {
      e.preventDefault();
      const mode = (e.submitter && e.submitter.dataset.mode) || 'connect';
      saveConn(mode);
    });
    $('#localForm').addEventListener('submit', submitLocal);

    // settings
    $$('#themeSeg .seg').forEach((b) => b.addEventListener('click', () => {
      $$('#themeSeg .seg').forEach((x) => x.classList.toggle('active', x === b));
      patchSettings({ theme: b.dataset.theme }, true);
    }));
    $('#bgGrid').addEventListener('click', (e) => {
      const b = e.target.closest('[data-bg]');
      if (!b) return;
      patchSettings({ background: b.dataset.bg }, true);
      buildBgGrid();
    });
    $('#bgUploadBtn').addEventListener('click', () => $('#bgInput').click());
    $('#bgClearBtn').addEventListener('click', clearBackground);
    $('#bgInput').addEventListener('change', (e) => {
      uploadBackground(e.target.files[0]);
      e.target.value = '';
    });
    $('#opacityRange').addEventListener('input', (e) => {
      const v = Number(e.target.value) / 100;
      $('#opacityVal').textContent = `${e.target.value}%`;
      patchSettings({ terminalOpacity: v });
    });
    $('#blurRange').addEventListener('input', (e) => {
      $('#blurVal').textContent = `${e.target.value}px`;
      patchSettings({ backgroundBlur: Number(e.target.value) });
    });
    $('#dimRange').addEventListener('input', (e) => {
      $('#dimVal').textContent = `${e.target.value}%`;
      patchSettings({ backgroundDim: Number(e.target.value) / 100 });
    });
    $$('.stepper button').forEach((b) => b.addEventListener('click', () => {
      const next = Math.min(22, Math.max(10, (state.settings.fontSize || 13) + Number(b.dataset.step)));
      $('#fontVal').textContent = next;
      patchSettings({ fontSize: next });
    }));
    $('#cursorSel').addEventListener('change', (e) => patchSettings({ cursorStyle: e.target.value }));
    $('#copyOnSelect').addEventListener('change', (e) => patchSettings({ copyOnSelect: e.target.checked }, true));
    $('#rendererSel').addEventListener('change', (e) => {
      patchSettings({ renderer: e.target.value }, true);
      toast('渲染方式会在下次打开会话时生效');
    });
    $('#keepaliveSel').addEventListener('change', (e) => patchSettings({ keepaliveSec: Number(e.target.value) }, true));
    $('#scrollbackSel').addEventListener('change', (e) => patchSettings({ scrollback: Number(e.target.value) }));
    $('#ttlSel').addEventListener('change', (e) => {
      if (e.target.value === 'custom') { $('#ttlCustomRow').hidden = false; $('#ttlCustom').focus(); return; }
      $('#ttlCustomRow').hidden = true;
      patchSettings({ sessionTTLHours: Number(e.target.value) }, true);
    });
    $('#ttlCustom').addEventListener('change', (e) => {
      const v = Math.min(8760, Math.max(1, Number(e.target.value) || 24));
      e.target.value = v;
      patchSettings({ sessionTTLHours: v }, true);
    });
    $('#pwdForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const err = $('#pwdError');
      err.textContent = '';
      try {
        await api('/api/auth/password', { method: 'POST', body: { current: $('#pwdCurrent').value, next: $('#pwdNext').value } });
        $('#pwdCurrent').value = '';
        $('#pwdNext').value = '';
        toast('密码已更新');
      } catch (ex) { err.textContent = ex.message; }
    });

    // files
    $('#filesTree').addEventListener('click', (e) => {
      const row = e.target.closest('.file-row');
      if (!row) return;
      const node = state.files.byPath.get(row.dataset.path);
      if (!node) return;
      const act = e.target.closest('[data-act]');
      if (act) { e.stopPropagation(); handleFileAction(act.dataset.act, node); return; }
      state.files.selected = node.path;
      if (node.dir) { toggleDir(node); return; }
      renderTree();
    });
    $('#filesTree').addEventListener('dblclick', (e) => {
      const row = e.target.closest('.file-row');
      if (!row) return;
      const node = state.files.byPath.get(row.dataset.path);
      if (node && !node.dir) openEditor(node);
    });
    $('#filesUp').addEventListener('click', () => {
      const p = state.files.rootPath;
      if (!p || p === '/') return;
      loadFiles(p.slice(0, p.lastIndexOf('/')) || '/');
    });
    $('#filesRefresh').addEventListener('click', () => loadFiles(state.files.rootPath));
    $('#filesUpload').addEventListener('click', () => $('#uploadInput').click());
    $('#uploadInput').addEventListener('change', (e) => {
      uploadFiles(e.target.files, state.files.rootPath || '/');
      e.target.value = '';
    });
    $('#filesMkdir').addEventListener('click', async () => {
      const name = await promptDialog('新建文件夹', '', state.files.rootPath);
      if (!name) return;
      const p = `${state.files.rootPath.replace(/\/$/, '')}/${name}`;
      try {
        await api('/api/files/mkdir', { method: 'POST', body: { session: state.current.id, path: p } });
        toast('已创建');
        loadFiles(state.files.rootPath);
      } catch (e) { toast(e.message, true); }
    });
    $('#filesPath').addEventListener('click', (e) => {
      const r = e.currentTarget.getBoundingClientRect();
      const roots = state.files.roots || [];
      showMenu(r.left, r.bottom + 4, roots.map((p) => ({
        label: p === state.files.home ? `${p}（家目录）` : p,
        icon: p === state.files.home ? 'i-laptop' : 'i-folder',
        onClick: () => loadFiles(p),
      })));
    });

    // drag & drop upload
    const pane = $('.panel-pane[data-pane="files"]');
    let dragDepth = 0;
    pane.addEventListener('dragenter', (e) => { e.preventDefault(); dragDepth++; $('#filesDrop').classList.add('show'); });
    pane.addEventListener('dragover', (e) => e.preventDefault());
    pane.addEventListener('dragleave', (e) => { e.preventDefault(); if (--dragDepth <= 0) { dragDepth = 0; $('#filesDrop').classList.remove('show'); } });
    pane.addEventListener('drop', (e) => {
      e.preventDefault();
      dragDepth = 0;
      $('#filesDrop').classList.remove('show');
      if (e.dataTransfer.files.length) uploadFiles(e.dataTransfer.files, state.files.rootPath || '/');
    });

    // panel tabs
    $$('.ptab').forEach((t) => t.addEventListener('click', () => {
      $$('.ptab').forEach((x) => x.classList.toggle('active', x === t));
      $$('.panel-pane').forEach((p) => { p.hidden = p.dataset.pane !== t.dataset.tab; });
      if (t.dataset.tab === 'monitor') setTimeout(drawCPU, 40);
    }));

    // editor
    $('#editorSave').addEventListener('click', saveEditor);

    // mobile keys
    $('#mobileKeys').addEventListener('click', (e) => {
      const b = e.target.closest('button[data-k]');
      if (!b) return;
      const k = b.dataset.k;
      if (k === 'ctrl') { state.ctrlArmed = !state.ctrlArmed; updateCtrlKey(); return; }
      const map = {
        esc: '\x1b', tab: '\t', left: '\x1b[D', right: '\x1b[C', up: '\x1b[A', down: '\x1b[B',
        pipe: '|', tilde: '~', slash: '/', dash: '-', c: '\x03',
      };
      if (state.ctrlArmed && k !== 'c') { state.ctrlArmed = false; updateCtrlKey(); }
      sendInput(map[k] || '');
      if (state.term) state.term.focus();
    });

    // rail (mobile drawer / desktop collapse)
    const openRail = () => {
      if (window.innerWidth <= 820) { $('#rail').classList.add('open'); return; }
      setRail(true);
    };
    $$('[data-rail-toggle]').forEach((b) => b.addEventListener('click', openRail));
    $('#railClose').addEventListener('click', () => {
      if (window.innerWidth <= 820) $('#rail').classList.remove('open');
      else setRail(false);
    });
    $('#stage').addEventListener('click', (e) => {
      if (window.innerWidth > 820 || !$('#rail').classList.contains('open')) return;
      // The toggle lives inside #stage, so without this the same click that
      // opened the rail would immediately close it again.
      if (e.target.closest('#rail') || e.target.closest('[data-rail-toggle]')) return;
      $('#rail').classList.remove('open');
    });

    // editor / paste box
    $('#pasteSend').addEventListener('click', sendPasteModal);
    $('#pasteArea').addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        sendPasteModal();
      }
    });

    // Clipboard paste anywhere in the terminal view (Ctrl+V, Shift+Insert,
    // browser menu). xterm's hidden textarea is the only editable target, so
    // the native paste event still fires on plain HTTP where the async
    // clipboard API is unavailable.
    document.addEventListener('paste', (e) => {
      if (!state.current || $('#termView').hidden || modalStack.length) return;
      const t = e.target;
      if (t && t !== document.body) {
        if (t.closest && t.closest('#aiDrawer')) return;
        if (/^(INPUT|SELECT)$/.test(t.tagName)) return;
        if (t.tagName === 'TEXTAREA' && !t.classList.contains('xterm-helper-textarea')) return;
        if (t.isContentEditable) return;
      }
      const text = e.clipboardData && e.clipboardData.getData('text/plain');
      if (!text) return;
      e.preventDefault();
      e.stopPropagation();
      pasteIntoTerm(text);
    }, true);

    // global
    $('#scrim').addEventListener('click', () => closeAllModals());
    document.addEventListener('click', (e) => {
      const c = e.target.closest('[data-close]');
      if (c) closeModal(c.dataset.close);
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        if (!$('#ctxMenu').hidden) { closeMenu(); return; }
        if (modalStack.length) { closeModal(modalStack[modalStack.length - 1]); return; }
        if ($('#rail').classList.contains('open')) $('#rail').classList.remove('open');
        return;
      }
      const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName) || document.activeElement.isContentEditable;
      if (!typing && !modalStack.length && (e.key === 'n' || e.key === 'N') && !e.metaKey && !e.ctrlKey) {
        e.preventDefault();
        openConnModal(null);
      }
    });
    window.addEventListener('resize', () => {
      fitDebounced();
      applyRailState();
    });
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible' && state.current && !state.sessionClosed && (!state.ws || state.ws.readyState > 1)) {
        connectWS(state.current.id);
      }
    });
    window.addEventListener('beforeunload', () => { closeWS(); });
  }

  async function openSessionById(id) {
    const info = state.sessions.find((s) => s.id === id);
    if (info) { await openSession(info); return; }
    await refreshSessions();
    const again = state.sessions.find((s) => s.id === id);
    if (again) await openSession(again);
    else toast('会话已结束', true);
  }

  /* ---------------- boot ---------------- */

  /* ---------------- command library ---------------- */

  async function loadSnippets() {
    const d = await api('/api/snippets');
    state.snippets = d.snippets || [];
    renderSnippets();
  }

  function renderSnippets() {
    const q = ($('#cmdSearch')?.value || '').trim().toLowerCase();
    const list = state.snippets.filter((s) => {
      if (!q) return true;
      return `${s.name} ${s.command} ${s.group || ''}`.toLowerCase().includes(q);
    });
    const groups = new Map();
    for (const s of list) {
      const g = s.group || '我的';
      if (!groups.has(g)) groups.set(g, []);
      groups.get(g).push(s);
    }
    let html = '';
    for (const [g, items] of groups) {
      html += `<div class="cmd-group">${esc(g)}</div>`;
      html += items.map((s) => `
        <div class="cmd-item" data-snippet="${esc(s.id)}" role="button" tabindex="0" title="${esc(s.note || s.command)}">
          <div class="cmd-main">
            <span class="cmd-name">${esc(s.name)}</span>
            <code class="cmd-code">${esc(s.command)}</code>
          </div>
          <div class="rc-more" data-snippet-menu="${esc(s.id)}"><svg><use href="#i-more"/></svg></div>
        </div>`).join('');
    }
    $('#cmdList').innerHTML = html;
    $('#cmdEmpty').hidden = list.length > 0;
  }

  function insertCommand(cmd) {
    if (!state.current) {
      toast('先打开一个会话', true);
      return;
    }
    sendInput(cmd);
    if (state.term) state.term.focus();
    if (window.innerWidth <= 820) $('#panel').classList.remove('open');
  }

  function openSnippetEditor(sp) {
    $('#snippetTitle').textContent = sp ? '编辑命令' : '新增命令';
    $('#snId').value = sp ? sp.id : '';
    $('#snName').value = sp ? sp.name : '';
    $('#snCommand').value = sp ? sp.command : '';
    $('#snGroup').value = sp && sp.group ? sp.group : '';
    openModal('snippetModal');
  }

  async function submitSnippet(e) {
    e.preventDefault();
    const id = $('#snId').value;
    const body = {
      name: $('#snName').value.trim(),
      command: $('#snCommand').value.trim(),
      group: $('#snGroup').value.trim() || '我的',
    };
    if (!body.name || !body.command) {
      toast('名称和命令都不能为空', true);
      return;
    }
    try {
      if (id) await api(`/api/snippets/${encodeURIComponent(id)}`, { method: 'PUT', body });
      else await api('/api/snippets', { method: 'POST', body });
      closeModal('snippetModal');
      await loadSnippets();
      toast('已保存');
    } catch (err) {
      toast(err.message, true);
    }
  }

  async function removeSnippet(id) {
    const sp = state.snippets.find((x) => x.id === id);
    if (!sp) return;
    const ok = await confirmDialog('删除命令', `删除「${sp.name}」？`, '删除');
    if (!ok) return;
    try {
      await api(`/api/snippets/${encodeURIComponent(id)}`, { method: 'DELETE' });
      await loadSnippets();
      toast('已删除');
    } catch (e) {
      toast(e.message, true);
    }
  }

  /* ---------------- update ---------------- */

  async function loadUpdate() {
    state.update = await api('/api/update');
    renderUpdate();
  }

  function renderUpdate() {
    const u = state.update;
    if (!u) return;
    const show = u.available && !state.updateDismissed;
    const bar = $('#updateBar');
    if (bar) {
      bar.hidden = !show;
      if (show) {
        $('#ubTitle').textContent = `有新版本 ${u.latest}`;
        $('#ubNote').textContent = u.mode === 'fnos'
          ? '请到应用中心升级'
          : `当前 ${u.version}，更新会重启服务`;
      }
    }
    if ($('#updCurrent')) $('#updCurrent').textContent = u.version || '—';
    if ($('#updLatest')) $('#updLatest').textContent = u.latest || '—';
    if ($('#updAuto')) $('#updAuto').checked = !!u.autoCheck;
    if ($('#updApplyBtn')) $('#updApplyBtn').hidden = !u.available || !u.canApply;
    if ($('#updHint')) {
      $('#updHint').textContent = u.checkedAt
        ? `上次检查：${timeAgo(new Date(u.checkedAt * 1000).toISOString())}`
        : '还没有检查过';
    }
  }

  async function applyUpdate() {
    const u = state.update;
    if (!u || !u.available) return;
    const ok = await confirmDialog(
      '更新到 ' + u.latest,
      '会下载新版本并重启服务，当前所有 SSH 会话将断开。确定继续？',
      '更新'
    );
    if (!ok) return;
    toast('正在下载新版本…', false, 0);
    try {
      await api('/api/update/apply', { method: 'POST', body: {} });
      toast('更新已就绪，服务重启中…', false, 0);
      const started = Date.now();
      const probe = setInterval(async () => {
        try {
          const st = await api('/api/state');
          if (st && st.version) {
            clearInterval(probe);
            if (st.version === u.latest) {
              toast(`已更新到 ${st.version}`, false, 2000);
              setTimeout(() => location.reload(), 800);
            } else {
              toast('服务已重启，但版本未变化，请手动重启容器', true, 4000);
            }
          }
        } catch {
          if (Date.now() - started > 60000) {
            clearInterval(probe);
            toast('等待服务重启超时，请手动刷新', true, 4000);
          }
        }
      }, 1500);
    } catch (e) {
      toast(e.message, true, 4000);
    }
  }

  async function skipVersion() {
    const u = state.update;
    if (!u || !u.latest) return;
    try {
      state.update = await api('/api/update/skip', { method: 'POST', body: { version: u.latest } });
      state.updateDismissed = true;
      renderUpdate();
      toast('已跳过这个版本');
    } catch (e) {
      toast(e.message, true);
    }
  }

  async function checkUpdate(manual) {
    if (manual) toast('正在检查…', false, 0);
    try {
      state.update = await api('/api/update/check', { method: 'POST', body: {} });
      renderUpdate();
      if (manual) {
        toast(state.update.available ? `发现新版本 ${state.update.latest}` : '已是最新版本');
      }
    } catch (e) {
      if (manual) toast(e.message, true, 4000);
    }
  }

  /* ---------------- transfer ---------------- */

  function exportData() {
    toast('正在打包…', false, 0);
    const a = document.createElement('a');
    a.href = '/api/export';
    a.download = '';
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => toast('导出已开始'), 900);
  }

  async function importData(file) {
    if (!file) return;
    const ok = await confirmDialog(
      '导入备份',
      '会覆盖当前的服务器、设置与密码，并重启服务。确定继续？',
      '导入'
    );
    if (!ok) return;
    const fd = new FormData();
    fd.append('file', file, file.name);
    try {
      toast('正在导入…', false, 0);
      const r = await api('/api/import', { method: 'POST', body: fd });
      toast(r.message || '导入完成', false, 3000);
      setTimeout(() => location.reload(), 3500);
    } catch (e) {
      toast(e.message, true, 4000);
    }
  }

  async function resetSnippets() {
    const ok = await confirmDialog('恢复预设', '会丢弃你自定义的命令，并恢复内置预设。确定？', '恢复');
    if (!ok) return;
    try {
      const d = await api('/api/snippets/reset', { method: 'POST', body: {} });
      state.snippets = d.snippets || [];
      renderSnippets();
      toast('已恢复预设');
    } catch (e) {
      toast(e.message, true);
    }
  }

  /* ---------------- AI ---------------- */

  const AI_TOOLS = [
    {
      type: 'function',
      function: {
        name: 'run_command',
        description: '在远程主机的 shell 中执行一条命令，返回 stdout/stderr 与退出码。用于查看状态、读取日志、排查问题。',
        parameters: {
          type: 'object',
          properties: {
            command: { type: 'string', description: '要执行的完整 shell 命令' },
            timeout: { type: 'integer', description: '超时秒数，默认 30，最大 120' },
          },
          required: ['command'],
        },
      },
    },
    {
      type: 'function',
      function: {
        name: 'read_file',
        description: '读取远程主机上的文本文件内容。',
        parameters: {
          type: 'object',
          properties: {
            path: { type: 'string', description: '绝对路径' },
          },
          required: ['path'],
        },
      },
    },
    {
      type: 'function',
      function: {
        name: 'list_dir',
        description: '列出远程主机上某个目录的文件。',
        parameters: {
          type: 'object',
          properties: {
            path: { type: 'string', description: '绝对路径，默认当前目录' },
          },
        },
      },
    },
  ];

  const SAFE_WORDS = new Set([
    'ls', 'll', 'cat', 'head', 'tail', 'wc', 'grep', 'egrep', 'fgrep', 'rg', 'find', 'df', 'du',
    'free', 'uptime', 'uname', 'whoami', 'id', 'pwd', 'ps', 'ss', 'netstat', 'ip', 'date',
    'hostname', 'nproc', 'lscpu', 'lsblk', 'mount', 'env', 'echo', 'which', 'stat', 'file',
    'md5sum', 'sha256sum', 'sort', 'uniq', 'cut', 'awk', 'tr', 'tree', 'lsof', 'dmesg',
    'timedatectl', 'vmstat', 'iostat', 'mpstat', 'sar', 'journalctl', 'systemctl', 'docker',
    'podman', 'df', 'lsns', 'getent', 'printenv', 'dirname', 'basename', 'realpath',
  ]);
  const DANGER_TEST = /\brm\s+-[a-z]*[rf]|\bmkfs[.\w]*|\bdd\s+if=|\bshutdown\b|\breboot\b|\bpoweroff\b|\bhalt\b|systemctl\s+(?:stop|disable|mask)|\bdocker\s+(?:rm|rmi|prune)|\bkill\s+-9\b|\bchmod\s+777\s+\/|\bchown\s+-R\b|\bwipefs\b|\bfdisk\b|\bparted\b|\buserdel\b|\bpasswd\b|\bsed\s+-i|\btee\b|\btruncate\b|\bapt\b|\byum\b|\bdnf\b|\bpacman\b/i;
  const DANGER_MARK = /\brm\s+-[a-z]*[rf]|\bmkfs[.\w]*|\bdd\s+if=|\bshutdown\b|\breboot\b|\bpoweroff\b|\bhalt\b|systemctl\s+(?:stop|disable|mask)|\bdocker\s+(?:rm|rmi|prune)|\bkill\s+-9\b|\bchmod\s+777\s+\/|\bchown\s+-R\b|\bwipefs\b|\bfdisk\b|\bparted\b|\buserdel\b|\bpasswd\b|\bsed\s+-i|\btee\b|\btruncate\b|\bapt\b|\byum\b|\bdnf\b|\bpacman\b/gi;

  function isReadOnly(cmd) {
    const s = String(cmd || '').trim();
    if (!s) return true;
    if (DANGER_TEST.test(s)) return false;
    const parts = s.split(/[|;]|&&|\|\|/).map((x) => x.trim()).filter(Boolean);
    if (!parts.length) return false;
    return parts.every((p) => {
      const words = p.split(/\s+/);
      let i = 0;
      if (words[0] === 'sudo') i = 1;
      const w = (words[i] || '').replace(/^.*\//, '');
      return SAFE_WORDS.has(w);
    });
  }

  function markDanger(cmd) {
    return esc(cmd).replace(DANGER_MARK, '<span class="cmd-danger">$&</span>');
  }

  function aiPermission() {
    return state.ai && state.ai.permission === 'full' ? 'full' : 'readonly';
  }

  function fillAIConfig(cfg) {
    if (!$('#aiEnabled')) return;
    $('#aiEnabled').checked = !!cfg.enabled;
    $('#aiBaseUrl').value = cfg.baseUrl || '';
    $('#aiModel').value = cfg.model || '';
    $('#aiTemp').value = cfg.temperature ?? 0.2;
    $('#aiPerm').value = cfg.permission || 'readonly';
    $('#aiKey').value = '';
    $('#aiKey').placeholder = cfg.hasKey ? '已保存，留空则不修改' : 'sk-…';
    const badge = $('#aiPermBadge');
    if (badge) {
      const full = aiPermission() === 'full';
      badge.textContent = full ? '完全权限' : '只读';
      badge.classList.toggle('full', full);
    }
  }

  async function loadAI() {
    state.ai = await api('/api/ai/config');
    fillAIConfig(state.ai);
  }

  async function saveAIConfig(quiet) {
    const body = {
      enabled: $('#aiEnabled').checked,
      baseUrl: $('#aiBaseUrl').value.trim(),
      model: $('#aiModel').value.trim(),
      temperature: Number($('#aiTemp').value) || 0.2,
      permission: $('#aiPerm').value,
      key: $('#aiKey').value.trim(),
    };
    if (!/^https?:\/\//.test(body.baseUrl)) throw new Error('接口地址需要以 http:// 或 https:// 开头');
    state.ai = await api('/api/ai/config', { method: 'PUT', body });
    fillAIConfig(state.ai);
    if (!quiet) $('#aiSaveHint').textContent = '已保存 · ' + new Date().toLocaleTimeString('zh-CN');
    return state.ai;
  }

  function renderMD(text) {
    const parts = String(text || '').split('```');
    return parts.map((p, i) => {
      if (i % 2 === 1) {
        const body = p.replace(/^[a-zA-Z0-9+#-]*\n/, '');
        return `<pre><code>${esc(body)}</code></pre>`;
      }
      return esc(p).replace(/`([^`\n]+)`/g, '<code>$1</code>');
    }).join('');
  }

  function toolResultFor(id) {
    const m = state.aiMsgs.find((x) => x.role === 'tool' && x.tool_call_id === id);
    return m ? m.content : '';
  }

  function toolCardHTML(call) {
    const rec = state.aiTools.get(call.id) || {};
    const name = rec.name || call.function?.name || '';
    const cmd = rec.cmd || '';
    const status = rec.status || 'pending';
    let label = '准备执行';
    if (status === 'running') label = '执行中…';
    else if (status === 'done') label = '已完成';
    else if (status === 'error') label = '执行失败';
    else if (status === 'denied') label = '已取消';
    else if (status === 'pending') label = '需要确认';

    const out = toolResultFor(call.id);
    let foot = '';
    if (status === 'pending') {
      foot = `<div class="ai-tool-foot">
        <span class="hint">只读模式下，改动类命令需要你确认</span>
        <button class="btn ghost sm" data-tool-no="${esc(call.id)}" type="button">取消</button>
        <button class="btn sm primary" data-tool-ok="${esc(call.id)}" type="button">执行</button>
      </div>`;
    } else if (status === 'done' || status === 'error') {
      foot = `<div class="ai-tool-foot">
        <span class="hint"></span>
        <button class="text-btn" data-tool-copy="${esc(call.id)}" type="button">复制命令</button>
      </div>`;
    }

    return `<div class="ai-tool">
      <div class="ai-tool-head">
        <svg class="ic" style="width:13px;height:13px"><use href="#i-terminal"/></svg>
        <span>${esc(name)}</span>
        <span class="mono">${esc(label)}</span>
      </div>
      <div class="ai-tool-cmd">${name === 'run_command' ? markDanger(cmd) : esc(cmd)}</div>
      ${out ? `<div class="ai-tool-out">${esc(out)}</div>` : ''}
      ${foot}
    </div>`;
  }

  function renderAIMsgs() {
    const box = $('#aiMsgs');
    if (!box) return;
    let html = '';
    for (const m of state.aiMsgs) {
      if (m.role === 'user') {
        html += `<div class="ai-msg user">${esc(m.content)}</div>`;
      } else if (m.role === 'assistant') {
        if (m.error) html += `<div class="ai-msg assistant error">${esc(m.content)}</div>`;
        else if (m.content) html += `<div class="ai-msg assistant">${renderMD(m.content)}</div>`;
        if (Array.isArray(m.tool_calls)) {
          for (const c of m.tool_calls) html += toolCardHTML(c);
        }
      }
    }
    if (state.aiDraft) {
      html += `<div class="ai-msg assistant ai-caret">${renderMD(state.aiDraft)}</div>`;
    }
    box.innerHTML = html;
    const empty = $('#aiEmpty');
    if (empty) empty.hidden = state.aiMsgs.length > 0 || !!state.aiDraft;
    const body = $('#aiBody');
    if (body) body.scrollTop = body.scrollHeight;
  }

  function aiSystemPrompt() {
    const c = state.current || {};
    const t = c.target || c;
    return [
      '你是 LS SSH 内置的服务器助手，通过 SSH 登录在一台 Linux 主机上。',
      `当前会话：${t.user || c.user || 'user'}@${t.host || c.host || 'host'}。`,
      '回答用简体中文，直接、简洁，不要客套。',
      '需要了解服务器状态时优先调用工具，而不是让用户自己跑命令。',
      '执行有破坏性的命令前，先用一句话说明后果。',
      '命令输出可能被截断，需要更多内容时用 head/tail 分段读取。',
    ].join('\n');
  }

  async function aiStream(body, onDelta) {
    const res = await fetch('/api/ai/chat', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-LS-SSH': '1' },
      body: JSON.stringify(body),
      credentials: 'same-origin',
      cache: 'no-store',
    });
    if (!res.ok) {
      const ct = res.headers.get('content-type') || '';
      let msg = `请求失败 (${res.status})`;
      try {
        const d = ct.includes('json') ? await res.json() : null;
        if (d && d.error) msg = d.error;
      } catch { /* ignore */ }
      throw new Error(msg);
    }
    if (!res.body) throw new Error('当前浏览器不支持流式响应');
    const reader = res.body.getReader();
    const dec = new TextDecoder();
    let buf = '';
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      let idx;
      while ((idx = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, idx).replace(/\r$/, '');
        buf = buf.slice(idx + 1);
        if (!line.startsWith('data:')) continue;
        const data = line.slice(5).trim();
        if (!data || data === '[DONE]') continue;
        try {
          onDelta(JSON.parse(data));
        } catch { /* partial frame */ }
      }
    }
  }

  function mergeToolDelta(calls, deltas) {
    for (const d of deltas) {
      const i = d.index ?? 0;
      if (!calls[i]) {
        calls[i] = { id: '', type: 'function', function: { name: '', arguments: '' } };
      }
      const c = calls[i];
      if (d.id) c.id = d.id;
      if (d.function?.name) c.function.name += d.function.name;
      if (d.function?.arguments) c.function.arguments += d.function.arguments;
    }
  }

  function waitTool(id) {
    return new Promise((resolve) => state.aiWaits.set(id, resolve));
  }

  function resolveTool(id, ok) {
    const fn = state.aiWaits.get(id);
    if (!fn) return;
    state.aiWaits.delete(id);
    fn(ok);
  }

  async function execToolCall(call) {
    const name = call.function?.name || '';
    let args = {};
    try {
      args = JSON.parse(call.function?.arguments || '{}');
    } catch {
      return '工具参数不是合法 JSON，请重试。';
    }
    const rec = state.aiTools.get(call.id) || {};
    rec.name = name;
    rec.cmd = args.command || args.path || '';
    state.aiTools.set(call.id, rec);

    if (name === 'run_command') {
      const cmd = String(args.command || '').trim();
      rec.cmd = cmd;
      if (!cmd) return '命令为空。';
      const danger = DANGER_TEST.test(cmd);
      rec.danger = danger;
      if (aiPermission() === 'readonly' && (danger || !isReadOnly(cmd))) {
        rec.status = 'pending';
        renderAIMsgs();
        const ok = await waitTool(call.id);
        if (!ok) {
          rec.status = 'denied';
          renderAIMsgs();
          return '用户取消了这条命令，没有执行。';
        }
      }
      rec.status = 'running';
      renderAIMsgs();
      try {
        const r = await api('/api/exec', {
          method: 'POST',
          body: { session: state.current.id, command: cmd, timeout: Number(args.timeout) || 30 },
        });
        rec.status = 'done';
        const out = [
          r.stdout || '',
          r.stderr ? `[stderr]\n${r.stderr}` : '',
          r.truncated ? '[输出已截断]' : '',
        ].filter(Boolean).join('\n').trim();
        return `exit=${r.code}\n${out || '(无输出)'}`;
      } catch (e) {
        rec.status = 'error';
        return `执行失败：${e.message}`;
      } finally {
        renderAIMsgs();
      }
    }

    if (name === 'read_file') {
      const p = String(args.path || '').trim();
      if (!p) return '缺少路径。';
      rec.cmd = p;
      rec.status = 'running';
      renderAIMsgs();
      try {
        const d = await api(`/api/files/read?session=${state.current.id}&path=${encodeURIComponent(p)}`);
        rec.status = 'done';
        return d.truncated ? `${d.content}\n[文件过大，已截断]` : d.content;
      } catch (e) {
        rec.status = 'error';
        return `读取失败：${e.message}`;
      } finally {
        renderAIMsgs();
      }
    }

    if (name === 'list_dir') {
      const p = String(args.path || '').trim();
      rec.cmd = p || '.';
      rec.status = 'running';
      renderAIMsgs();
      try {
        const d = await api(`/api/files/list?session=${state.current.id}&path=${encodeURIComponent(p)}`);
        const lines = (d.entries || []).map((n) => `${n.dir ? 'd' : '-'} ${n.mode || ''} ${String(n.size).padStart(10)} ${n.name}`);
        rec.status = 'done';
        return `${d.path}\n${lines.join('\n') || '(空目录)'}`;
      } catch (e) {
        rec.status = 'error';
        return `列目录失败：${e.message}`;
      } finally {
        renderAIMsgs();
      }
    }

    return `未知工具 ${name}`;
  }

  async function aiRun() {
    state.aiBusy = true;
    setAIStatus(true);
    try {
      for (let round = 0; round < 5; round++) {
        const messages = [{ role: 'system', content: aiSystemPrompt() }, ...state.aiMsgs.map(({ error, ...m }) => m)];
        const calls = [];
        let text = '';
        state.aiDraft = '';
        renderAIMsgs();

        await aiStream({ messages, tools: AI_TOOLS, toolChoice: 'auto' }, (ev) => {
          const delta = ev.choices && ev.choices[0] && ev.choices[0].delta;
          if (!delta) return;
          if (delta.content) {
            text += delta.content;
            state.aiDraft = text;
            renderAIMsgs();
          }
          if (delta.tool_calls) {
            mergeToolDelta(calls, delta.tool_calls);
          }
        });

        state.aiDraft = '';
        const pendingCalls = calls.filter((c) => c && c.function && c.function.name);
        if (!pendingCalls.length) {
          state.aiMsgs.push({ role: 'assistant', content: text || '（模型没有返回内容）' });
          renderAIMsgs();
          break;
        }
        state.aiMsgs.push({
          role: 'assistant',
          content: text || null,
          tool_calls: pendingCalls.map((c, i) => ({
            id: c.id || `call_${Date.now()}_${i}`,
            type: 'function',
            function: { name: c.function.name, arguments: c.function.arguments || '{}' },
          })),
        });
        renderAIMsgs();

        const assistantMsg = state.aiMsgs[state.aiMsgs.length - 1];
        for (const call of assistantMsg.tool_calls) {
          const result = await execToolCall(call);
          state.aiMsgs.push({ role: 'tool', tool_call_id: call.id, content: String(result).slice(0, 24000) });
        }
        renderAIMsgs();
      }
    } catch (e) {
      state.aiDraft = '';
      state.aiMsgs.push({ role: 'assistant', content: e.message, error: true });
    } finally {
      state.aiBusy = false;
      setAIStatus(false);
      renderAIMsgs();
    }
  }

  function setAIStatus(busy) {
    const b = $('#aiSend');
    if (b) {
      b.disabled = busy;
      b.textContent = busy ? '…' : '发送';
    }
  }

  async function submitAI(seed) {
    if (state.aiBusy) return;
    if (!state.ai || !state.ai.enabled) {
      toast('先在设置里启用 AI 并填写接口', true, 3600);
      return;
    }
    if (!state.ai.hasKey) {
      toast('还没有填写 API Key', true, 3600);
      return;
    }
    if (!state.current) {
      toast('先打开一个会话', true);
      return;
    }
    const input = $('#aiInput');
    const text = (seed !== undefined ? seed : input.value).trim();
    if (!text) return;
    if (seed === undefined) input.value = '';
    const ta = input;
    ta.style.height = '';
    state.aiMsgs.push({ role: 'user', content: text });
    renderAIMsgs();
    await aiRun();
  }

  function openAIDrawer(seed) {
    state.aiOpen = true;
    openModal('aiDrawer');
    if (seed) {
      $('#aiInput').value = seed;
    }
    setTimeout(() => {
      $('#aiInput').focus();
      const body = $('#aiBody');
      body.scrollTop = body.scrollHeight;
    }, 80);
  }

  async function testAIConnection() {
    const hint = $('#aiSaveHint');
    try {
      hint.textContent = '正在测试…';
      await saveAIConfig(true);
      let first = '';
      await aiStream({ messages: [{ role: 'user', content: '回复 ok' }], toolChoice: null }, (ev) => {
        const d = ev.choices && ev.choices[0] && ev.choices[0].delta;
        if (d && d.content) first += d.content;
      });
      hint.textContent = first ? `连接正常（${state.ai.model}）` : '已连通，但模型没有返回内容';
    } catch (e) {
      hint.textContent = '测试失败：' + e.message;
    }
  }

  function bindExtras() {
    if (state.extrasBound) return;
    state.extrasBound = true;

    /* command library */
    $('#cmdSearch').addEventListener('input', debounce(renderSnippets, 120));
    $('#cmdAdd').addEventListener('click', () => openSnippetEditor(null));
    $('#snippetForm').addEventListener('submit', submitSnippet);
    $('#cmdList').addEventListener('click', (e) => {
      const more = e.target.closest('[data-snippet-menu]');
      if (more) {
        const id = more.dataset.snippetMenu;
        const sp = state.snippets.find((x) => x.id === id);
        if (!sp) return;
        const r = more.getBoundingClientRect();
        showMenu(r.left - 120, r.bottom + 4, [
          { label: '编辑', icon: 'i-edit', onClick: () => openSnippetEditor(sp) },
          { label: '复制命令', icon: 'i-copy', onClick: () => copyText(sp.command) },
          { sep: true },
          { label: '删除', icon: 'i-trash', danger: true, onClick: () => removeSnippet(sp.id) },
        ]);
        return;
      }
      const item = e.target.closest('[data-snippet]');
      if (!item) return;
      const sp = state.snippets.find((x) => x.id === item.dataset.snippet);
      if (sp) insertCommand(sp.command);
    });

    /* AI */
    $('#aiBtn').addEventListener('click', () => openAIDrawer());
    $('#aiForm').addEventListener('submit', (e) => {
      e.preventDefault();
      submitAI();
    });
    $('#aiInput').addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        submitAI();
      }
    });
    $('#aiInput').addEventListener('input', (e) => {
      const el = e.target;
      el.style.height = 'auto';
      el.style.height = `${Math.min(el.scrollHeight, 140)}px`;
    });
    $('#aiClearBtn').addEventListener('click', () => {
      state.aiMsgs = [];
      state.aiTools.clear();
      state.aiDraft = '';
      renderAIMsgs();
    });
    $('#aiMsgs').addEventListener('click', (e) => {
      const ok = e.target.closest('[data-tool-ok]');
      if (ok) {
        resolveTool(ok.dataset.toolOk, true);
        return;
      }
      const no = e.target.closest('[data-tool-no]');
      if (no) {
        resolveTool(no.dataset.toolNo, false);
        return;
      }
      const copy = e.target.closest('[data-tool-copy]');
      if (copy) {
        const rec = state.aiTools.get(copy.dataset.toolCopy);
        if (rec && rec.cmd) copyText(rec.cmd);
      }
    });
    $('#aiSaveBtn').addEventListener('click', async () => {
      try {
        await saveAIConfig(false);
        toast('AI 设置已保存');
      } catch (e) {
        $('#aiSaveHint').textContent = e.message;
      }
    });
    $('#aiTestBtn').addEventListener('click', testAIConnection);
    $('#aiPerm').addEventListener('change', (e) => {
      const badge = $('#aiPermBadge');
      const full = e.target.value === 'full';
      if (badge) {
        badge.textContent = full ? '完全权限' : '只读';
        badge.classList.toggle('full', full);
      }
    });

    /* update */
    $('#ubApply').addEventListener('click', applyUpdate);
    $('#ubLater').addEventListener('click', () => {
      state.updateDismissed = true;
      renderUpdate();
    });
    $('#ubSkip').addEventListener('click', skipVersion);
    $('#updCheckBtn').addEventListener('click', () => checkUpdate(true));
    $('#updApplyBtn').addEventListener('click', applyUpdate);
    $('#updAuto').addEventListener('change', async (e) => {
      try {
        state.update = await api('/api/update', { method: 'PUT', body: { autoCheck: e.target.checked } });
        renderUpdate();
      } catch (err) {
        toast(err.message, true);
      }
    });

    /* transfer */
    $('#exportBtn').addEventListener('click', exportData);
    $('#importBtn').addEventListener('click', () => $('#importInput').click());
    $('#importInput').addEventListener('change', (e) => {
      const f = e.target.files && e.target.files[0];
      e.target.value = '';
      if (f) importData(f);
    });
    $('#snippetResetBtn').addEventListener('click', resetSnippets);
  }

  async function init() {
    bindApp();
    try {
      const st = await api('/api/state');
      state.boot = st;
      $('#homeVersion').textContent = `LS SSH ${st.version}`;
      $('#homeHost').textContent = `${st.hostname} · ${st.mode}`;
      $('#railHost').textContent = `${st.hostname} · ${st.mode}`;
      $('#aboutVersion').textContent = st.version;
      $('#aboutMode').textContent = st.mode;
      if (st.needsSetup) showAuth('setup');
      else if (st.authed) await enterApp();
      else showAuth('login');
      setTimeout(() => $('#boot').classList.add('hide'), 120);
    } catch (e) {
      $('#boot').innerHTML = `<div style="color:var(--text-3);font-size:12px;text-align:center;padding:24px">无法连接到 LS SSH 服务<br><span class="mono" style="font-size:10px;opacity:.7">${esc(e.message)}</span></div>`;
    }
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
