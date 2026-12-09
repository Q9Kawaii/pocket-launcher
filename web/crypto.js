// PocketLauncher crypto helpers (WebCrypto). Matches SPEC section 1 exactly.
const enc = new TextEncoder();
const dec = new TextDecoder();
const subtle = globalThis.crypto.subtle;

// ---- base64url (no padding) ----
export function b64uEncode(bytes) {
  let s = "";
  for (let i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function b64uDecode(str) {
  if (typeof str !== "string" || !/^[A-Za-z0-9_-]*$/.test(str)) throw new Error("bad base64url");
  let s = str.replace(/-/g, "+").replace(/_/g, "/");
  while (s.length % 4) s += "=";
  const bin = atob(s);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export function randomBytes(n) {
  return globalThis.crypto.getRandomValues(new Uint8Array(n));
}

// ---- key derivation ----
async function hmac(keyBytes, msg) {
  const key = await subtle.importKey("raw", keyBytes, { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  return new Uint8Array(await subtle.sign("HMAC", key, enc.encode(msg)));
}

// K (32 bytes) -> { pcToken, deviceId, encKey (CryptoKey), encKeyRaw }
export async function deriveKeys(K) {
  const pcTokenRaw = await hmac(K, "pl-pc-auth-v1");
  const deviceId = b64uEncode(new Uint8Array(await subtle.digest("SHA-256", pcTokenRaw)));
  const encKeyRaw = await hmac(K, "pl-enc-v1");
  const encKey = await subtle.importKey("raw", encKeyRaw, { name: "AES-GCM" }, false, ["encrypt", "decrypt"]);
  return { pcToken: b64uEncode(pcTokenRaw), deviceId, encKey, encKeyRaw };
}

// ---- envelope encrypt / decrypt ----
// AES-256-GCM, AAD = UTF-8 bytes of deviceId. `nonce` is optional (tests only).
export async function encryptEnvelope(encKey, deviceId, plaintext, nonce) {
  const n = nonce || randomBytes(12);
  const ct = await subtle.encrypt(
    { name: "AES-GCM", iv: n, additionalData: enc.encode(deviceId), tagLength: 128 },
    encKey,
    enc.encode(plaintext)
  );
  return JSON.stringify({ v: 1, n: b64uEncode(n), c: b64uEncode(new Uint8Array(ct)) });
}

// Returns the plaintext string; throws on any failure.
export async function decryptEnvelope(encKey, deviceId, envelope) {
  const env = typeof envelope === "string" ? JSON.parse(envelope) : envelope;
  if (!env || env.v !== 1 || typeof env.n !== "string" || typeof env.c !== "string") throw new Error("bad envelope");
  const pt = await subtle.decrypt(
    { name: "AES-GCM", iv: b64uDecode(env.n), additionalData: enc.encode(deviceId), tagLength: 128 },
    encKey,
    b64uDecode(env.c)
  );
  return dec.decode(pt);
}
