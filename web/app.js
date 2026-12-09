import { b64uEncode, b64uDecode, randomBytes, deriveKeys, encryptEnvelope, decryptEnvelope } from "./crypto.js";

const STORE_KEY = "pl-pairing-v1";
const HINT_KEY = "pl-a2hs-dismissed";
const IDLE_MS = 10 * 60 * 1000;
const DOUBLE_MS = 280;
const ACK_TIMEOUT_MS = 4000;
const SEEN_TTL_MS = 10 * 60 * 1000;
const PING_MS = 30000;
const PONG_MS = 10000;

const $ = (id) => document.getElementById(id);

// ---------- icons (generic glyphs, 24x24 viewBox) ----------
const ICONS = {
  youtube: '<path d="M8 5.5v13l11-6.5z" fill="currentColor"/>',
  discord: '<path d="M5 5h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-7l-4 3.5V17H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2z" fill="currentColor"/><circle cx="9" cy="11" r="1.3" fill="#0b0d12"/><circle cx="15" cy="11" r="1.3" fill="#0b0d12"/>',
  riot: '<path d="M12 2.5c1 3-1.5 4.5-1.5 7 0 1 .6 1.8 1.5 2 .2-1.6 1.2-2.4 2.2-3.5 2.6 2 4.3 4.3 4.3 7.2A5 5 0 0 1 13.5 20h-3A5 5 0 0 1 5.5 15c0-2.4 1.2-4 2.6-5.6.2 1.2.7 1.9 1.4 2.2C8.800 8 10.500 5 12 2.500z" fill="currentColor"/>',
  steam: '<path d="M7 7h10a5 5 0 0 1 4.800 6.400l-.8 2.700a2.500 2.500 0 0 1-4.200.9L15 15H9l-1.800 2a2.500 2.500 0 0 1-4.200-.9l-.8-2.700A5 5 0 0 1 7 7z" fill="currentColor"/><path d="M7.500 9.500v3M6 11h3" stroke="#0b0d12" stroke-width="1.500" stroke-linecap="round"/><circle cx="16" cy="10.500" r="1" fill="#0b0d12"/><circle cx="18" cy="12.500" r="1" fill="#0b0d12"/>',
  web: '<circle cx="12" cy="12" r="9" fill="none" stroke="currentColor" stroke-width="1.800"/><ellipse cx="12" cy="12" rx="4" ry="9" fill="none" stroke="currentColor" stroke-width="1.800"/><path d="M3 12h18" stroke="currentColor" stroke-width="1.800"/>',
  app: '<rect x="3.500" y="3.500" width="7" height="7" rx="2" fill="currentColor"/><rect x="13.500" y="3.500" width="7" height="7" rx="2" fill="currentColor"/><rect x="3.500" y="13.500" width="7" height="7" rx="2" fill="currentColor"/><rect x="13.500" y="13.500" width="7" height="7" rx="2" fill="currentColor"/>'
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
  for (const b of buttons) {
    const el = document.createElement("button");
    el.type = "button";
    el.className = "tile";
    el.dataset.id = b.id;
    el.innerHTML = iconSvg(b.icon);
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
  }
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
    const standalone = window.matchMedia("(display-mode: standalone)").matches || navigator.standalone;
    $("a2hs").hidden = standalone || localStorage.getItem(HINT_KEY) === "1";
    setStatus(status);
    renderButtons();
  }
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
    if (msg.ok === true) toast("Done", "ok");
    else toast(typeof msg.err === "string" && msg.err ? msg.err : "Failed", "bad");
  }
}

// ---------- taps ----------
function markPending(id, on) {
  const el = tileFor(id);
  if (el) el.classList.toggle("pending", on);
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

  $("a2hs-close").addEventListener("click", () => {
    localStorage.setItem(HINT_KEY, "1");
    $("a2hs").hidden = true;
  });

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
