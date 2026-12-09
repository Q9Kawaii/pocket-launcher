// PocketLauncher relay: forwards opaque encrypted frames between one PC and its phones.
// It stores nothing and never inspects message contents.

const ID_RE = /^[A-Za-z0-9_-]{43}$/;
const MAX_PHONES = 5;
const MAX_FRAME = 4096;
const RATE_MAX = 30;
const RATE_WINDOW_MS = 10_000;

const b64u = (bytes) =>
  btoa(String.fromCharCode(...new Uint8Array(bytes)))
    .replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");

function b64uDecode(s) {
  const bin = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}

async function tokenMatchesId(token, id) {
  try {
    const raw = b64uDecode(token);
    return b64u(await crypto.subtle.digest("SHA-256", raw)) === id;
  } catch {
    return false;
  }
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.pathname === "/") return new Response("PocketLauncher relay OK");
    if (url.pathname !== "/ws") return new Response("Not found", { status: 404 });

    if (request.headers.get("Upgrade") !== "websocket") {
      return new Response("Expected WebSocket", { status: 426 });
    }
    const id = url.searchParams.get("id") || "";
    const role = url.searchParams.get("role");
    if (!ID_RE.test(id)) return new Response("Bad id", { status: 400 });
    if (role !== "pc" && role !== "phone") return new Response("Bad role", { status: 400 });
    if (role === "pc" && !(await tokenMatchesId(url.searchParams.get("token") || "", id))) {
      return new Response("Forbidden", { status: 403 });
    }

    const stub = env.ROOM.get(env.ROOM.idFromName(id));
    const headers = new Headers(request.headers);
    headers.set("X-PL-Role", role);
    return stub.fetch(new Request(request.url, { headers }));
  },
};

export class Room {
  constructor(ctx, env) {
    this.ctx = ctx;
    this.env = env;
    this.rates = new Map(); // ws -> { start, count } (in-memory; resetting on wake is harmless)
    this.ctx.setWebSocketAutoResponse(new WebSocketRequestResponsePair("ping", "pong"));
  }

  async fetch(request) {
    const role = request.headers.get("X-PL-Role");
    const pair = new WebSocketPair();
    const [client, server] = Object.values(pair);

    if (role === "pc") {
      for (const old of this.ctx.getWebSockets("pc")) {
        try { old.close(4000, "replaced"); } catch {}
      }
    }
    this.ctx.acceptWebSocket(server, [role]);

    if (role === "phone" && this.ctx.getWebSockets("phone").length > MAX_PHONES) {
      server.close(4009, "too many phones");
    } else if (role === "pc") {
      this.#broadcastPhones({ sys: "pc_online" });
    } else {
      server.send(JSON.stringify({ sys: this.#livePc() ? "pc_online" : "pc_offline" }));
    }
    return new Response(null, { status: 101, webSocket: client });
  }

  webSocketMessage(ws, message) {
    if (typeof message !== "string" || message.length > MAX_FRAME ||
        new TextEncoder().encode(message).length > MAX_FRAME) {
      return ws.close(1009, "message too big");
    }
    if (this.#rateLimited(ws)) return ws.close(4008, "rate limited");
    if (!isEnvelope(message)) return;

    if (this.ctx.getTags(ws).includes("pc")) {
      for (const p of this.ctx.getWebSockets("phone")) safeSend(p, message);
    } else {
      const pc = this.#livePc();
      if (pc) safeSend(pc, message);
      else safeSend(ws, JSON.stringify({ sys: "pc_offline" }));
    }
  }

  webSocketClose(ws) { this.#gone(ws); }
  webSocketError(ws) { this.#gone(ws); }

  #gone(ws) {
    this.rates.delete(ws);
    try { ws.close(1000, "bye"); } catch {}
    // A replaced PC closes too; only announce offline if no other PC is live.
    if (this.ctx.getTags(ws).includes("pc") && !this.#livePc(ws)) {
      this.#broadcastPhones({ sys: "pc_offline" });
    }
  }

  #livePc(except) {
    return this.ctx.getWebSockets("pc").find(
      (s) => s !== except && s.readyState === WebSocket.READY_STATE_OPEN);
  }

  #broadcastPhones(obj) {
    const msg = JSON.stringify(obj);
    for (const p of this.ctx.getWebSockets("phone")) safeSend(p, msg);
  }

  #rateLimited(ws) {
    const now = Date.now();
    let r = this.rates.get(ws);
    if (!r || now - r.start > RATE_WINDOW_MS) {
      r = { start: now, count: 0 };
      this.rates.set(ws, r);
    }
    return ++r.count > RATE_MAX;
  }
}

function isEnvelope(text) {
  try {
    const o = JSON.parse(text);
    return o !== null && typeof o === "object" && !Array.isArray(o) &&
      (typeof o.v === "number" || typeof o.v === "string") &&
      typeof o.n === "string" && typeof o.c === "string";
  } catch {
    return false;
  }
}

function safeSend(ws, data) {
  try { ws.send(data); } catch {}
}
