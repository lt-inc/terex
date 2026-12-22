// ltID sign-in: configuration and the signed session/OAuth-state cookies. Edge-safe (Web Crypto
// only, no Node imports) because the middleware verifies the session on every request.
export const SESSION_COOKIE = "terex_session";
export const OAUTH_COOKIE = "terex_ltid_oauth";
// A session lives a week and is renewed while it is in use (see refreshedSession): the panel signs you out only after
// a week without opening it. It used to be a fixed 12 hours from the sign-in, which logged you out in the middle of work.
export const SESSION_TTL_SECONDS = 7 * 24 * 60 * 60;

export interface LtidConfig {
  publicURL: string; // ltID issuer / browser URL
  internalURL: string; // in-cluster ltID URL for the token + JWKS back-channel
  clientID: string;
  clientSecret: string;
  sessionSecret: string;
  allowedEmails: string[]; // exact addresses
  allowedDomains: string[]; // any address @domain (the domain itself, not its subdomains)
  appURL: string; // origin of this panel
}

export interface OperatorSession {
  email: string;
}

type Env = Record<string, string | undefined>;

function origin(value: string | undefined): string | null {
  if (!value) return null;
  try {
    const parsed = new URL(value);
    if ((parsed.protocol !== "https:" && parsed.protocol !== "http:") || parsed.username || parsed.password) return null;
    return parsed.origin;
  } catch {
    return null;
  }
}

// Returns null while anything is missing, so a half-configured panel fails closed.
export function ltidConfig(env: Env): LtidConfig | null {
  const publicURL = origin(env["LTID_PUBLIC_URL"]);
  const internalURL = origin(env["LTID_INTERNAL_URL"] || env["LTID_PUBLIC_URL"]);
  const appURL = origin(env["APP_PUBLIC_URL"]);
  const clientID = env["LTID_CLIENT_ID"] ?? "";
  const clientSecret = env["LTID_CLIENT_SECRET"] ?? "";
  const sessionSecret = env["SESSION_SECRET"] ?? "";
  const allowedEmails = (env["LTID_ALLOWED_EMAILS"] ?? "")
    .split(",")
    .map((email) => email.trim().toLowerCase())
    .filter(Boolean);
  const allowedDomains = (env["LTID_ALLOWED_DOMAINS"] ?? "")
    .split(",")
    .map((domain) => domain.trim().toLowerCase().replace(/^@/, ""))
    .filter(Boolean);
  // Nobody is allowed unless at least one rule is configured.
  if (
    !publicURL || !internalURL || !appURL || !clientID || !clientSecret || sessionSecret.length < 32 ||
    (allowedEmails.length === 0 && allowedDomains.length === 0)
  )
    return null;
  return { publicURL, internalURL, clientID, clientSecret, sessionSecret, allowedEmails, allowedDomains, appURL };
}

// Dynamic lookups keep these runtime-configurable in the production image.
export function runtimeLtidConfig(): LtidConfig | null {
  const read = (name: string) => process.env[name];
  return ltidConfig({
    LTID_PUBLIC_URL: read("LTID_PUBLIC_URL"),
    LTID_INTERNAL_URL: read("LTID_INTERNAL_URL"),
    LTID_CLIENT_ID: read("LTID_CLIENT_ID"),
    LTID_CLIENT_SECRET: read("LTID_CLIENT_SECRET"),
    SESSION_SECRET: read("SESSION_SECRET"),
    LTID_ALLOWED_EMAILS: read("LTID_ALLOWED_EMAILS"),
    LTID_ALLOWED_DOMAINS: read("LTID_ALLOWED_DOMAINS"),
    APP_PUBLIC_URL: read("APP_PUBLIC_URL"),
  });
}

const encoder = new TextEncoder();

function toBase64URL(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function fromBase64URL(value: string): Uint8Array<ArrayBuffer> | null {
  if (!/^[A-Za-z0-9_-]*$/.test(value)) return null;
  try {
    const binary = atob(value.replace(/-/g, "+").replace(/_/g, "/"));
    const bytes = new Uint8Array(binary.length);
    for (let index = 0; index < binary.length; index++) bytes[index] = binary.charCodeAt(index);
    return bytes;
  } catch {
    return null;
  }
}

function hmacKey(secret: string, usage: KeyUsage): Promise<CryptoKey> {
  return crypto.subtle.importKey("raw", encoder.encode(secret), { name: "HMAC", hash: "SHA-256" }, false, [usage]);
}

// Compact `payload.signature` token; the payload carries its own `exp` (unix seconds).
export async function signToken(payload: Record<string, unknown>, secret: string): Promise<string> {
  const body = toBase64URL(encoder.encode(JSON.stringify(payload)));
  const signature = await crypto.subtle.sign("HMAC", await hmacKey(secret, "sign"), encoder.encode(body));
  return `${body}.${toBase64URL(new Uint8Array(signature))}`;
}

export async function verifyToken(
  token: string | undefined,
  secret: string,
  now = Date.now(),
): Promise<Record<string, unknown> | null> {
  if (!token || token.length > 4096) return null;
  const parts = token.split(".");
  if (parts.length !== 2) return null;
  const signature = fromBase64URL(parts[1]);
  const body = fromBase64URL(parts[0]);
  if (!signature || !body) return null;
  // subtle.verify compares in constant time.
  if (!(await crypto.subtle.verify("HMAC", await hmacKey(secret, "verify"), signature, encoder.encode(parts[0])))) return null;
  try {
    const payload = JSON.parse(new TextDecoder().decode(body)) as Record<string, unknown>;
    return typeof payload.exp === "number" && payload.exp * 1000 > now ? payload : null;
  } catch {
    return null;
  }
}

export function isAllowedEmail(config: LtidConfig, email: string): boolean {
  const value = email.trim().toLowerCase();
  if (config.allowedEmails.includes(value)) return true;
  const match = /^[^@\s]+@([^@\s]+)$/.exec(value);
  return !!match && config.allowedDomains.includes(match[1]);
}

export async function createSession(config: LtidConfig, email: string, now = Date.now()): Promise<string> {
  return signToken({ email, exp: Math.floor(now / 1000) + SESSION_TTL_SECONDS }, config.sessionSecret);
}

// The session cookie's attributes; the sign-in callback and the renewal must agree on them.
export function sessionCookieOptions(config: LtidConfig) {
  return { httpOnly: true, secure: config.appURL.startsWith("https://"), sameSite: "lax" as const, path: "/", maxAge: SESSION_TTL_SECONDS };
}

// A new session cookie for someone who is using the panel: when a valid session has less than half of its time left,
// a fresh one for the full time is returned, otherwise null (nothing to renew, or the session is not valid at all).
export async function refreshedSession(
  value: string | undefined,
  config: LtidConfig | null,
  now = Date.now(),
): Promise<string | null> {
  if (!config) return null;
  const payload = await verifyToken(value, config.sessionSecret, now);
  const email = payload && typeof payload.email === "string" ? payload.email : "";
  if (!payload || !email || !isAllowedEmail(config, email) || typeof payload.exp !== "number") return null;
  const left = payload.exp - Math.floor(now / 1000);
  return left < SESSION_TTL_SECONDS / 2 ? createSession(config, email, now) : null;
}

// The allow-list is re-checked on every request, so removing an address revokes access at once.
export async function sessionFromCookie(
  value: string | undefined,
  config: LtidConfig | null,
  now = Date.now(),
): Promise<OperatorSession | null> {
  if (!config) return null;
  const payload = await verifyToken(value, config.sessionSecret, now);
  const email = payload && typeof payload.email === "string" ? payload.email : "";
  return email && isAllowedEmail(config, email) ? { email } : null;
}
