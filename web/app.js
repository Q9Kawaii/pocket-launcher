import { b64uEncode, b64uDecode, randomBytes, deriveKeys, encryptEnvelope, decryptEnvelope } from "./crypto.js";

const STORE_KEY = "pl-pairing-v1";
const IDLE_MS = 10 * 60 * 1000;
const DOUBLE_MS = 280;
const ACK_TIMEOUT_MS = 4000;
const SEEN_TTL_MS = 10 * 60 * 1000;
const PING_MS = 30000;
const PONG_MS = 10000;

const $ = (id) => document.getElementById(id);

// ---------- icons (generic glyphs, 24x24 viewBox) ----------
const ICONS = {
  youtube: '<rect x="3" y="5.500" width="18" height="13" rx="4"/><path d="M10.500 9.500v5l4-2.500z"/>',
  discord: '<path d="M5 5.500h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-7l-4 3v-3H5a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2z"/><path d="M8.500 11h.01M15.500 11h.01"/>',
  riot: '<path d="M12 3c.6 3-2.200 4.500-2.200 7.200 0 1.200.8 2 2.200 2.300 1.400-.3 2.200-1.100 2.200-2.300 0-.800-.2-1.400-.5-2 2.600 1.600 4.300 3.800 4.300 6.500A6 6 0 0 1 12 21a6 6 0 0 1-6-6c0-3.600 2.600-5.400 3.800-7.600"/>',
  steam: '<path d="M7 8h10a4.500 4.500 0 0 1 4.400 5.400l-.7 3a2.500 2.500 0 0 1-4.300 1L15 15.500H9L7.600 17.400a2.500 2.500 0 0 1-4.300-1l-.7-3A4.500 4.500 0 0 1 7 8z"/><path d="M8 10.500v3M6.500 12h3M16 11h.01M18 13h.01"/>',
  web: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.500 2.600 3.800 5.600 3.800 9s-1.300 6.400-3.800 9c-2.500-2.600-3.800-5.600-3.800-9S9.500 5.600 12 3z"/>',
  app: '<rect x="4" y="4" width="6.500" height="6.500" rx="1.800"/><rect x="13.500" y="4" width="6.500" height="6.500" rx="1.800"/><rect x="4" y="13.500" width="6.500" height="6.500" rx="1.800"/><rect x="13.500" y="13.500" width="6.500" height="6.500" rx="1.800"/>'
};

function iconSvg(name) {
  const body = ICONS[name] || ICONS.app;
  return '<svg viewBox="0 0 24 24" aria-hidden="true">' + body + "</svg>";
}

// ---------- pairing storage ----------
function loadPairing() {
  try {
    const p = JSON.parse(localStorage.getItem(STORE_KEY) || "null");
    if (p && validPairing(p.k, p.r)) return p;
  } catch (_) { /* ignore */ }
  return null;
}

function validPairing(k, r) {
  if (typeof k !== "string" || typeof r !== "string") return false;
  try {
    if (b64uDecode(k).length !== 32) return false;
  } catch (_) {
    return false;
  }
  return r.startsWith("wss://") || r.startsWith("ws://");
}

// Parse "k=..&r=.." from a hash string or a full link. Returns {k,r} or null.
function parseLink(text) {
  const i = text.indexOf("#");
  const frag = i >= 0 ? text.slice(i + 1) : text;
  const params = new URLSearchParams(frag.trim());
  const k = params.get("k");
  const r = params.get("r");
  return validPairing(k, r) ? { k, r: r.replace(/\/+$/, "") } : null;
}

// ---------- state ----------
let pairing = null;
let keys = null; // { deviceId, encKey }
let ws = null;
let wantConnected = false;
let pcOnline = null; // null unknown, true, false
let status = "off";
let reconnectDelay = 1000;
let reconnectTimer = null;
let pingTimer = null;
let pongTimer = null;
let idleTimer = null;
let buttons = [];
let sid = ""; // session id from the PC; sent with every press
const seen = new Map(); // mid -> ts seen
const pendingAcks = new Map(); // press mid -> { b, timer }
const dblTimers = new Map(); // button id -> timer

// ---------- UI ----------
const STATUS_TEXT = { off: "Disconnected", wait: "Connecting...", pcoff: "PC offline", on: "Connected" };

function setStatus(s) {
  status = s;
  const el = $("status");
  el.textContent = STATUS_TEXT[s];
  el.className = "pill " + (s === "on" ? "on" : s === "wait" ? "wait" : s === "pcoff" ? "pcoff" : "off");
  const btn = $("connect-btn");
  btn.textContent = wantConnected ? "Disconnect" : "Connect";
  btn.classList.toggle("active", wantConnected);
  $("empty").textContent = wantConnected
    ? (pcOnline === false ? "Your PC is offline. Start PocketLauncher on it." : "Waiting for your buttons...")
    : "Tap Connect to load your buttons.";
}

let toastTimer = null;
function toast(msg, kind) {
  const t = $("toast");
  t.textContent = msg;
  t.className = "toast " + (kind || "");
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, 2200);
}

function renderButtons() {
  const grid = $("grid");
  grid.textContent = "";
  $("empty").hidden = buttons.length > 0;
  buttons.forEach((b, i) => {
    const el = document.createElement("button");
    el.type = "button";
    el.className = "tile";
    el.dataset.id = b.id;
    el.style.setProperty("--i", String(Math.min(i, 12)));
    const ico = document.createElement("span");
    ico.className = "ico";
    ico.innerHTML = iconSvg(b.icon);
    el.appendChild(ico);
    const lbl = document.createElement("span");
    lbl.className = "lbl";
    lbl.textContent = b.label;
    el.appendChild(lbl);
    if (b.double) {
      const d = document.createElement("span");
      d.className = "dbl";
      d.textContent = "2x";
      el.appendChild(d);
    }
    el.addEventListener("click", () => onTap(b));
    grid.appendChild(el);
  });
}

function tileFor(id) {
  for (const el of $("grid").children) if (el.dataset && el.dataset.id === id) return el;
  return null;
}

function showView() {
  const paired = !!pairing;
  $("view-unpaired").hidden = paired;
  $("view-main").hidden = !paired;
  if (paired) {
    setStatus(status);
    renderButtons();
  }
  $("unpair-btn").hidden = !paired;
  updateInstallUi();
}

// ---------- install (UI only) ----------
let installEvent = null;
let installed = false;

function isStandalone() {
  return window.matchMedia("(display-mode: standalone)").matches || navigator.standalone === true;
}

function updateInstallUi() {
  $("install-btn").hidden = installed || isStandalone();
}

window.addEventListener("beforeinstallprompt", (e) => {
  e.preventDefault();
  installEvent = e;
  updateInstallUi();
});
window.addEventListener("appinstalled", () => {
  installed = true;
  installEvent = null;
  closeSheet();
  updateInstallUi();
});

const SHARE_SVG = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 15V4M8.500 7.500 12 4l3.500 3.500M6 11H5.500A1.500 1.500 0 0 0 4 12.500v6A1.500 1.500 0 0 0 5.500 20h13a1.500 1.500 0 0 0 1.500-1.500v-6a1.500 1.500 0 0 0-1.500-1.500H18"/></svg>';

function installGuide() {
  const ua = navigator.userAgent || "";
  const ios = /iPhone|iPad|iPod/.test(ua) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  if (ios) {
    if (/CriOS|FxiOS|EdgiOS|OPiOS|GSA|DuckDuckGo/.test(ua)) {
      return { text: "Open this page in Safari to install." };
    }
    return {
      html: "Tap the Share button " + SHARE_SVG + ", then Add to Home Screen.",
      extra: "If you do not see it, scroll down in the Share menu."
    };
  }
  if (/Android/.test(ua) && /Firefox/.test(ua)) {
    return { text: "Open the menu, then Install." };
  }
  return { text: "Use your browser menu and choose Install app or Add to Home screen." };
}

function openSheet() {
  const g = installGuide();
  const t = $("sheet-text");
  if (g.html) t.innerHTML = g.html; else t.textContent = g.text;
  const x = $("sheet-extra");
  x.textContent = g.extra || "";
  x.hidden = !g.extra;
  $("sheet").hidden = false;
  $("sheet-close").focus();
}

function closeSheet() {
  $("sheet").hidden = true;
}

async function onInstallClick() {
  if (installEvent) {
    const ev = installEvent;
    installEvent = null;
    try {
      ev.prompt();
      await ev.userChoice;
    } catch (_) { /* ignore */ }
    return;
  }
  openSheet();
}

// ---------- connection ----------
function setPcOnline(v) {
  pcOnline = v;
  if (!wantConnected) return;
  setStatus(v === false ? "pcoff" : v === true ? "on" : "wait");
}

function connect() {
  if (!keys || !pairing) return;
  wantConnected = true;
  resetIdle();
  openSocket();
}

function disconnect() {
  wantConnected = false;
  clearTimeout(reconnectTimer);
  clearTimeout(idleTimer);
  stopHeartbeat();
  clearPending();
  if (ws) {
    const s = ws;
    ws = null;
    s.onopen = s.onmessage = s.onclose = s.onerror = null;
    try { s.close(1000, "bye"); } catch (_) { /* ignore */ }
  }
  pcOnline = null;
  setStatus("off");
}

function openSocket() {
  if (!wantConnected) return;
  if (ws) {
    const old = ws;
    ws = null;
    old.onopen = old.onmessage = old.onclose = old.onerror = null;
    try { old.close(); } catch (_) { /* ignore */ }
  }
  pcOnline = null;
  setStatus("wait");
  let sock;
  try {
    sock = new WebSocket(pairing.r + "/ws?id=" + encodeURIComponent(keys.deviceId) + "&role=phone");
  } catch (e) {
    scheduleReconnect();
    return;
  }
  ws = sock;
  sock.onopen = () => {
    if (ws !== sock) return;
    reconnectDelay = 1000;
    startHeartbeat();
    sendApp({ t: "hello" });
  };
  sock.onmessage = (ev) => { if (ws === sock) onFrame(ev.data); };
  sock.onclose = () => { if (ws === sock) { ws = null; stopHeartbeat(); onLost(); } };
  sock.onerror = () => { /* onclose follows */ };
}

function onLost() {
  if (!wantConnected) return;
  pcOnline = null;
  setStatus("wait");
  scheduleReconnect();
}

function scheduleReconnect() {
  clearTimeout(reconnectTimer);
  const jitter = Math.random() * 400;
  reconnectTimer = setTimeout(openSocket, reconnectDelay + jitter);
  reconnectDelay = Math.min(reconnectDelay * 2, 30000);
}

function startHeartbeat() {
  stopHeartbeat();
  pingTimer = setInterval(() => {
    if (!ws || ws.readyState !== 1) return;
    try { ws.send("ping"); } catch (_) { return; }
    clearTimeout(pongTimer);
    pongTimer = setTimeout(() => {
      // No pong: treat the socket as dead and reconnect.
      if (!ws) return;
      const s = ws;
      ws = null;
      s.onopen = s.onmessage = s.onclose = s.onerror = null;
      try { s.close(); } catch (_) { /* ignore */ }
      onLost();
    }, PONG_MS);
  }, PING_MS);
}

function stopHeartbeat() {
  clearInterval(pingTimer);
  clearTimeout(pongTimer);
}

function resetIdle() {
  clearTimeout(idleTimer);
  if (!wantConnected) return;
  idleTimer = setTimeout(() => {
    disconnect();
    toast("Disconnected (idle)");
  }, IDLE_MS);
}

// ---------- messaging ----------
async function sendApp(obj) {
  if (!ws || ws.readyState !== 1 || !keys) return null;
  const msg = Object.assign({}, obj, {
    ts: Date.now(),
    mid: b64uEncode(randomBytes(16)),
    from: "phone"
  });
  try {
    const frame = await encryptEnvelope(keys.encKey, keys.deviceId, JSON.stringify(msg));
    if (ws && ws.readyState === 1) ws.send(frame);
    return msg.mid;
  } catch (e) {
    console.warn("send failed", e);
    return null;
  }
}

async function onFrame(data) {
  if (typeof data !== "string") return;
  if (data === "pong") { clearTimeout(pongTimer); return; }
  let obj;
  try { obj = JSON.parse(data); } catch (_) { return; }
  if (obj && typeof obj.sys === "string") {
    if (obj.sys === "pc_online") { setPcOnline(true); sendApp({ t: "hello" }); }
    else if (obj.sys === "pc_offline") { setPcOnline(false); }
    return;
  }
  let msg;
  try {
    msg = JSON.parse(await decryptEnvelope(keys.encKey, keys.deviceId, obj));
  } catch (e) {
    console.warn("dropped frame: decrypt failed");
    return;
  }
  if (!msg || msg.from !== "pc") { console.warn("dropped frame: bad sender"); return; }
  const now = Date.now();
  if (typeof msg.mid !== "string") return;
  for (const [m, t] of seen) if (now - t > SEEN_TTL_MS) seen.delete(m);
  if (seen.has(msg.mid)) { console.warn("dropped frame: replay"); return; }
  seen.set(msg.mid, now);
  handleMessage(msg);
}

function handleMessage(msg) {
  if (msg.t === "buttons" && Array.isArray(msg.list)) {
    buttons = msg.list
      .filter((b) => b && typeof b.id === "string" && typeof b.label === "string")
      .map((b) => ({ id: b.id, label: b.label, icon: typeof b.icon === "string" ? b.icon : "app", double: b.double === true }));
    if (typeof msg.sid === "string") sid = msg.sid;
    setPcOnline(true);
    renderButtons();
  } else if (msg.t === "ack") {
    const p = pendingAcks.get(msg.re);
    if (p) {
      clearTimeout(p.timer);
      pendingAcks.delete(msg.re);
      markPending(p.b, false);
      // The PC started a new session: it already sent the new id, so retry once.
      if (msg.retry === true && typeof msg.sid === "string") sid = msg.sid;
      if (msg.retry === true && !p.retried) { press(p.b, p.m, true); return; }
    }
    if (p) flash(p.b, msg.ok === true ? "ok" : "bad");
    if (msg.ok === true) toast("Done", "ok");
    else toast(typeof msg.err === "string" && msg.err ? msg.err : "Failed", "bad");
  }
}

// ---------- taps ----------
function markPending(id, on) {
  const el = tileFor(id);
  if (el) el.classList.toggle("pending", on);
}

const flashTimers = new Map();
function flash(id, cls) {
  const el = tileFor(id);
  if (!el) return;
  clearTimeout(flashTimers.get(id));
  el.classList.remove("ok", "bad");
  void el.offsetWidth;
  el.classList.add(cls);
  flashTimers.set(id, setTimeout(() => el.classList.remove("ok", "bad"), 1400));
}

function onTap(b) {
  if (navigator.vibrate) { try { navigator.vibrate(15); } catch (_) { /* ignore */ } }
  resetIdle();
  if (!wantConnected || status === "off") { toast("Tap Connect first"); return; }
  if (!b.double) { press(b.id, "single"); return; }
  if (dblTimers.has(b.id)) {
    clearTimeout(dblTimers.get(b.id));
    dblTimers.delete(b.id);
    press(b.id, "double");
  } else {
    markPending(b.id, true);
    dblTimers.set(b.id, setTimeout(() => {
      dblTimers.delete(b.id);
      press(b.id, "single");
    }, DOUBLE_MS));
  }
}

async function press(id, mode, retried) {
  markPending(id, true);
  const mid = await sendApp({ t: "press", b: id, m: mode, sid: sid });
  if (!mid) {
    markPending(id, false);
    toast("Not connected", "bad");
    return;
  }
  const timer = setTimeout(() => {
    pendingAcks.delete(mid);
    markPending(id, false);
    flash(id, "bad");
    toast("No response", "bad");
  }, ACK_TIMEOUT_MS);
  pendingAcks.set(mid, { b: id, m: mode, retried: !!retried, timer });
}

function clearPending() {
  for (const p of pendingAcks.values()) clearTimeout(p.timer);
  pendingAcks.clear();
  for (const t of dblTimers.values()) clearTimeout(t);
  dblTimers.clear();
  for (const el of $("grid").children) el.classList.remove("pending");
}

// ---------- init ----------
async function setPairing(p) {
  const K = b64uDecode(p.k);
  const d = await deriveKeys(K);
  keys = { deviceId: d.deviceId, encKey: d.encKey };
  pairing = p;
}

async function init() {
  // Pairing via URL fragment
  if (location.hash.length > 1) {
    const p = parseLink(location.hash);
    if (p) {
      localStorage.setItem(STORE_KEY, JSON.stringify(p));
      toast("Paired", "ok");
      $("paired-note").hidden = false;
    }
    history.replaceState(null, "", location.pathname + location.search);
  }

  pairing = loadPairing();
  if (pairing) {
    try { await setPairing(pairing); } catch (e) { pairing = null; localStorage.removeItem(STORE_KEY); }
  }
  showView();

  $("pair-btn").addEventListener("click", async () => {
    const err = $("pair-error");
    const p = parseLink($("pair-input").value);
    if (!p) { err.textContent = "That doesn't look like a valid pairing link."; err.hidden = false; return; }
    err.hidden = true;
    localStorage.setItem(STORE_KEY, JSON.stringify(p));
    try { await setPairing(p); } catch (_) { err.textContent = "Could not use that key."; err.hidden = false; return; }
    $("paired-note").hidden = false;
    showView();
    toast("Paired", "ok");
  });

  $("connect-btn").addEventListener("click", () => {
    if (wantConnected) disconnect(); else connect();
  });

  $("unpair-btn").addEventListener("click", () => {
    if (!confirm("Unpair this phone from your PC?")) return;
    disconnect();
    localStorage.removeItem(STORE_KEY);
    pairing = null;
    keys = null;
    buttons = [];
    $("paired-note").hidden = true;
    showView();
  });

  $("install-btn").addEventListener("click", onInstallClick);
  $("sheet-close").addEventListener("click", closeSheet);
  $("sheet").addEventListener("click", (e) => { if (e.target.dataset && e.target.dataset.close) closeSheet(); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") closeSheet(); });

  // Reconnect quickly when the page comes back to the foreground.
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible" && wantConnected && (!ws || ws.readyState > 1)) {
      clearTimeout(reconnectTimer);
      reconnectDelay = 1000;
      openSocket();
    }
  });

  if ("serviceWorker" in navigator) {
    navigator.serviceWorker.register("sw.js", { scope: "./" }).catch(() => {});
  }
}

init();
