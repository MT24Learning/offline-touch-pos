/* Touch POS, browser demo. MT24–O.5.5
 *
 * Stands in for the Windows companion program so the real till page runs on a website:
 * data files live in this browser's localStorage, receipts are decoded from the same ESC/POS
 * bytes the printer would receive and shown on screen, and PDF reports open in a new tab.
 * Loaded only by demo/till.html, which tools/build-demo.py generates from app/index.html.
 */
(function () {
  'use strict';
  const KEY = 'touchpos-demo:';
  const SEED = '../seed/';
  const memory = {};
  const store = {
    get(k) { try { return localStorage.getItem(KEY + k); } catch (e) { return k in memory ? memory[k] : null; } },
    set(k, v) { try { localStorage.setItem(KEY + k, v); } catch (e) { memory[k] = v; } }
  };
  const realFetch = window.fetch.bind(window);
  const reports = [];
  const json = (obj, status) => new Response(JSON.stringify(obj), { status: status || 200, headers: { 'Content-Type': 'application/json; charset=utf-8' } });
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  const embedded = window.parent !== window;

  window.POS_IMAGE_URL = (name) => store.get('img:' + name) || SEED + 'images/' + encodeURIComponent(name);

  function send(msg) {
    if (embedded) window.parent.postMessage(Object.assign({ source: 'touchpos-demo' }, msg), location.origin);
    else if (msg.type === 'print') showStandalone(msg.pieces);
  }

  /* ---------- ESC/POS bytes back to receipt lines ---------- */
  const FROM850 = {};
  Object.entries({ 'Ç': 0x80, 'ü': 0x81, 'é': 0x82, 'â': 0x83, 'ä': 0x84, 'à': 0x85, 'ç': 0x87, 'ê': 0x88, 'ë': 0x89, 'è': 0x8A, 'ï': 0x8B, 'î': 0x8C, 'Ä': 0x8E, 'É': 0x90, 'ô': 0x93, 'ö': 0x94, 'û': 0x96, 'ù': 0x97, 'Ö': 0x99, 'Ü': 0x9A, 'ñ': 0xA4, 'Ñ': 0xA5, 'À': 0xB7, 'Ê': 0xD2, 'È': 0xD4, 'Î': 0xD7, 'Ô': 0xE2, '°': 0xF8 })
    .forEach(([ch, b]) => { FROM850[b] = ch; });

  function decodeEscPos(bytes) {
    const pieces = [];
    let lines = [], text = '', st;
    const reset = () => { st = { center: false, bold: false, w: 1, h: 1, cp: 0 }; };
    const char = (b) => {
      if (b < 128) return String.fromCharCode(b);
      if (st.cp === 2 || st.cp === 19) return FROM850[b] || '?';
      if (st.cp === 16) return String.fromCharCode(b);
      return '?';
    };
    const endLine = () => { lines.push({ text, center: st.center, bold: st.bold, w: st.w, h: st.h }); text = ''; };
    reset();
    for (let i = 0; i < bytes.length; i++) {
      const b = bytes[i];
      if (b === 0x1B) {
        const c = bytes[i + 1];
        if (c === 0x40) { reset(); i += 1; }
        else if (c === 0x74) { st.cp = bytes[i + 2]; i += 2; }
        else if (c === 0x61) { st.center = bytes[i + 2] === 1; i += 2; }
        else if (c === 0x45) { st.bold = bytes[i + 2] === 1; i += 2; }
        else if (c === 0x64) { if (text) endLine(); for (let n = 0; n < bytes[i + 2]; n++) endLine(); i += 2; }
        else i += 1;
      } else if (b === 0x1D) {
        const c = bytes[i + 1];
        if (c === 0x21) { const n = bytes[i + 2]; st.w = (n >> 4) + 1; st.h = (n & 15) + 1; i += 2; }
        else if (c === 0x56) {
          const m = bytes[i + 2]; i += (m === 65 || m === 66) ? 3 : 2;
          if (text) endLine();
          while (lines.length && !lines[lines.length - 1].text) lines.pop();
          if (lines.length) pieces.push(lines);
          lines = [];
        } else i += 1;
      } else if (b === 0x0A) endLine();
      else text += char(b);
    }
    if (text) endLine();
    while (lines.length && !lines[lines.length - 1].text) lines.pop();
    if (lines.length) pieces.push(lines);
    return pieces;
  }
  window.TouchPOSDecode = decodeEscPos;

  /* ---------- the companion program's API, in the browser ---------- */
  async function bodyBytes(body) {
    if (body instanceof Uint8Array) return body;
    if (body instanceof ArrayBuffer) return new Uint8Array(body);
    if (body instanceof Blob) return new Uint8Array(await body.arrayBuffer());
    return new TextEncoder().encode(String(body || ''));
  }
  const toDataURL = (blob) => new Promise((res, rej) => { const r = new FileReader(); r.onload = () => res(r.result); r.onerror = rej; r.readAsDataURL(blob); });

  async function handle(url, init) {
    const path = url.pathname.slice(url.pathname.indexOf('/api/') + 5);
    const method = (init.method || 'GET').toUpperCase();
    if (path === 'ping') return json({ ok: true, version: 'demo', demo: true });
    if (path.startsWith('data/')) {
      const name = path.slice(5).replace(/\.json$/, '');
      if (method === 'PUT') { store.set('data:' + name, String(init.body)); return json({ ok: true }); }
      let text = store.get('data:' + name);
      if (text == null && (name === 'menu' || name === 'settings')) {
        const r = await realFetch(SEED + name + '.json', { cache: 'no-store' });
        if (r.ok) { text = await r.text(); store.set('data:' + name, text); }
      }
      return text == null ? json({ ok: false, error: 'not found' }, 404) : new Response(text, { headers: { 'Content-Type': 'application/json; charset=utf-8' } });
    }
    if (path.startsWith('print')) {
      const pieces = decodeEscPos(await bodyBytes(init.body));
      await wait(350);
      send({ type: 'print', pieces });
      return json({ ok: true });
    }
    if (path === 'printers') return json({ ok: true, printers: ['Imprimante tickets 80 mm'], default: 'Imprimante tickets 80 mm' });
    if (path.startsWith('file/')) {
      const [kind, name] = path.slice(5).split('/');
      const bytes = await bodyBytes(init.body);
      if (kind === 'images') { store.set('img:' + name, await toDataURL(new Blob([bytes], { type: 'image/webp' }))); return json({ ok: true }); }
      const fileURL = URL.createObjectURL(new Blob([bytes], { type: 'application/pdf' }));
      reports.push({ name, url: fileURL });
      send({ type: 'file', name, bytes: bytes.slice().buffer }); // the page makes its own link: this one ends with a reload
      return json({ ok: true, path: 'Rapports Touch POS\\' + name });
    }
    if (path === 'drives') return json({ ok: true, drives: [{ root: 'E:\\', label: 'CLE USB' }] });
    if (path.startsWith('backup')) { await wait(500); return json({ ok: true, path: 'demo' }); }
    if (path.startsWith('open')) {
      const last = reports[reports.length - 1];
      if (url.searchParams.get('what') === 'reports' && last) window.open(last.url, '_blank', 'noopener');
      send({ type: 'open', what: url.searchParams.get('what') || 'data' });
      return json({ ok: true });
    }
    if (path === 'quit') { send({ type: 'quit' }); setTimeout(() => location.reload(), 1400); return json({ ok: true }); }
    return json({ ok: false, error: 'unknown' }, 404);
  }

  window.fetch = function (input, init) {
    const url = new URL(typeof input === 'string' ? input : input.url, location.href);
    if (url.origin === location.origin && url.pathname.includes('/api/')) return handle(url, init || {});
    return realFetch(input, init);
  };

  /* ---------- receipts shown on the page itself, when not embedded ---------- */
  let box = null, hideTimer = null;
  function receiptHTML(lines) {
    const esc = (s) => s.replace(/[&<>]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' }[c]));
    return lines.map((l) => {
      const cls = ['l', l.center ? 'c' : '', l.bold ? 'b' : '', l.w > 1 ? 'w' : '', l.w === 1 && l.h > 1 ? 'h' : ''].join(' ');
      return '<div class="' + cls + '">' + (esc(l.text) || '&nbsp;') + '</div>';
    }).join('');
  }
  function showStandalone(pieces) {
    if (!box) {
      const css = document.createElement('style');
      css.textContent = '.tp-roll{position:fixed;right:16px;top:16px;bottom:16px;width:352px;overflow:auto;z-index:100;display:flex;flex-direction:column;gap:12px;pointer-events:none}'
        + '.tp-paper{pointer-events:auto;background:#fffdf8;color:#222;padding:14px 14px 18px;font:12px/1.35 ui-monospace,Consolas,monospace;box-shadow:0 10px 30px rgba(0,0,0,.35);white-space:pre;border-radius:2px}'
        + '.tp-paper .c{text-align:center}.tp-paper .b{font-weight:700}.tp-paper .w{font-size:24px;line-height:1.2}.tp-paper .h{transform:scaleY(2);transform-origin:top;margin-bottom:1.35em}';
      document.head.appendChild(css);
      box = document.createElement('div'); box.className = 'tp-roll'; box.setAttribute('aria-live', 'polite');
      document.body.appendChild(box);
    }
    box.innerHTML = pieces.map((p) => '<div class="tp-paper">' + receiptHTML(p) + '</div>').join('');
    clearTimeout(hideTimer); hideTimer = setTimeout(() => { box.innerHTML = ''; }, 7000);
  }
})();
