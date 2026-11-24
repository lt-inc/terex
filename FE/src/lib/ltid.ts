// ltID sign-in flow (authorization code + PKCE) for the route handlers. Node-only.
import { createHash, createPublicKey, randomBytes, verify } from "node:crypto";
import { isAllowedEmail, signToken, verifyToken, type LtidConfig } from "./ltid-session";

type Fetcher = (input: string, init?: RequestInit) => Promise<Response>;

export type LtidFailure = "state" | "exchange" | "denied";
export class LtidError extends Error {
  constructor(
    public kind: LtidFailure,
    public email?: string,
  ) {
    super(kind);
  }
}

export const CALLBACK_PATH = "/auth/ltid/callback";
export const START_PATH = "/auth/ltid/start";

// Only same-site relative paths survive; anything else falls back to the panel root.
export function safeReturnPath(value: string | null | undefined): string {
  if (
    !value ||
    value.length > 2000 ||
    !value.startsWith("/") ||
    value.startsWith("//") ||
    /[\\\r\n]/.test(value) ||
    value.startsWith("/auth/")
  )
    return "/";
  return value;
}

const base64url = (buffer: Buffer) => buffer.toString("base64url");

export async function startLogin(config: LtidConfig, returnTo: string | null): Promise<{ location: string; cookie: string }> {
  const verifier = base64url(randomBytes(32));
  const state = base64url(randomBytes(16));
  const cookie = await signToken(
    { state, verifier, rd: safeReturnPath(returnTo), exp: Math.floor(Date.now() / 1000) + 600 },
    config.sessionSecret,
  );
  const query = new URLSearchParams({
    client_id: config.clientID,
    redirect_uri: config.appURL + CALLBACK_PATH,
    state,
    code_challenge: base64url(createHash("sha256").update(verifier).digest()),
    code_challenge_method: "S256",
  });
  return { location: `${config.publicURL}/authorize?${query}`, cookie };
}

interface Jwk {
  kty: string;
  crv: string;
  kid: string;
  x: string;
}
let keyCache: { keys: Map<string, Jwk>; at: number } | null = null;

async function jwk(config: LtidConfig, kid: string, fetcher: Fetcher): Promise<Jwk | null> {
  for (const refresh of [false, true]) {
    const age = keyCache ? Date.now() - keyCache.at : Infinity;
    if (!keyCache || age > 600_000 || (refresh && age > 30_000)) {
      try {
        const response = await fetcher(`${config.internalURL}/.well-known/jwks.json`);
        const set = (await response.json()) as { keys?: Jwk[] };
        keyCache = { keys: new Map((set.keys ?? []).map((key) => [key.kid, key])), at: Date.now() };
      } catch {
        // keep whatever we had
      }
    }
    const key = keyCache?.keys.get(kid);
    if (key) return key;
  }
  return null;
}

function decodeJSON(part: string): Record<string, unknown> | null {
  try {
    return JSON.parse(Buffer.from(part, "base64url").toString("utf8")) as Record<string, unknown>;
  } catch {
    return null;
  }
}

async function verifiedEmail(config: LtidConfig, idToken: string, fetcher: Fetcher): Promise<string | null> {
  const parts = idToken.split(".");
  if (parts.length !== 3) return null;
  const header = decodeJSON(parts[0]);
  const claims = decodeJSON(parts[1]);
  if (!header || !claims || header.alg !== "EdDSA" || typeof header.kid !== "string") return null;
  const key = await jwk(config, header.kid, fetcher);
  if (!key || key.kty !== "OKP" || key.crv !== "Ed25519") return null;
  const publicKey = createPublicKey({ key: { kty: key.kty, crv: key.crv, x: key.x }, format: "jwk" });
  if (!verify(null, Buffer.from(`${parts[0]}.${parts[1]}`), publicKey, Buffer.from(parts[2], "base64url"))) return null;
  const audience = claims.aud;
  const audienceOK = Array.isArray(audience) ? audience.includes(config.clientID) : audience === config.clientID;
  if (
    claims.iss !== config.publicURL ||
    !audienceOK ||
    typeof claims.exp !== "number" ||
    claims.exp * 1000 <= Date.now() ||
    claims.email_verified !== true ||
    typeof claims.email !== "string" ||
    !claims.email
  )
    return null;
  return claims.email.toLowerCase();
}

export async function finishLogin(
  config: LtidConfig,
  oauthCookie: string | undefined,
  code: string | null,
  state: string | null,
  fetcher: Fetcher = fetch,
): Promise<{ email: string; returnTo: string }> {
  const saved = await verifyToken(oauthCookie, config.sessionSecret);
  if (!saved || !code || !state || saved.state !== state || typeof saved.verifier !== "string") throw new LtidError("state");
  let idToken: string | undefined;
  try {
    const response = await fetcher(`${config.internalURL}/api/token`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        grant_type: "authorization_code",
        code,
        redirect_uri: config.appURL + CALLBACK_PATH,
        client_id: config.clientID,
        client_secret: config.clientSecret,
        code_verifier: saved.verifier,
      }),
    });
    if (response.ok) idToken = ((await response.json()) as { id_token?: string }).id_token;
  } catch {
    throw new LtidError("exchange");
  }
  const email = idToken ? await verifiedEmail(config, idToken, fetcher) : null;
  if (!email) throw new LtidError("exchange");
  if (!isAllowedEmail(config, email)) throw new LtidError("denied", email);
  return { email, returnTo: safeReturnPath(typeof saved.rd === "string" ? saved.rd : "/") };
}
