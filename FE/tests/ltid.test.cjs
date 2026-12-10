const fs = require("node:fs");
const path = require("node:path");
const crypto = require("node:crypto");
const test = require("node:test");
const assert = require("node:assert/strict");
const ts = require("typescript");

// Same approach as the other FE tests, but node: built-ins resolve to the real modules.
function load(file) {
  const filename = path.resolve(__dirname, "..", "src", file);
  const source = ts.transpileModule(fs.readFileSync(filename, "utf8"), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  const exports = {};
  new Function("exports", "require", "Buffer", "crypto", "fetch", source)(
    exports,
    (name) => (name.startsWith("node:") ? require(name) : load(path.relative(path.resolve(__dirname, "..", "src"), path.resolve(path.dirname(filename), `${name}.ts`)))),
    Buffer, globalThis.crypto, fetch,
  );
  return exports;
}

const session = load("lib/ltid-session.ts");
const ltid = load("lib/ltid.ts"); // pure helpers
const fresh = () => load("lib/ltid.ts"); // own JWKS cache per fake ltID (the cache is refreshed at most every 30 s)
const access = load("lib/admin-access.ts");
const proxy = load("lib/backend-proxy.ts");

const config = session.ltidConfig({
  LTID_PUBLIC_URL: "https://auth.example.test", LTID_INTERNAL_URL: "http://ltid-be:8000",
  LTID_CLIENT_ID: "terex", LTID_CLIENT_SECRET: "client-secret", SESSION_SECRET: "s".repeat(40),
  LTID_ALLOWED_EMAILS: "Op@Example.test, other@example.test", APP_PUBLIC_URL: "https://admin.example.test",
});

test("ltidConfig fails closed when anything is missing or weak", () => {
  assert.ok(config);
  assert.deepEqual(config.allowedEmails, ["op@example.test", "other@example.test"]);
  const env = { LTID_PUBLIC_URL: "https://a.test", LTID_CLIENT_ID: "t", LTID_CLIENT_SECRET: "s", SESSION_SECRET: "x".repeat(32), LTID_ALLOWED_EMAILS: "a@b.c", APP_PUBLIC_URL: "https://admin.test" };
  assert.ok(session.ltidConfig(env));
  for (const key of Object.keys(env)) assert.equal(session.ltidConfig({ ...env, [key]: "" }), null, key);
  assert.equal(session.ltidConfig({ ...env, SESSION_SECRET: "short" }), null);
});

test("session cookie: round trip, tamper, expiry and allow-list revocation", async () => {
  const cookie = await session.createSession(config, "op@example.test");
  assert.deepEqual(await session.sessionFromCookie(cookie, config), { email: "op@example.test" });
  const [body, signature] = cookie.split(".");
  assert.equal(await session.sessionFromCookie(`${body}.${signature.slice(0, -2)}AA`, config), null);
  const forged = Buffer.from(JSON.stringify({ email: "op@example.test", exp: 9999999999 })).toString("base64url");
  assert.equal(await session.sessionFromCookie(`${forged}.${signature}`, config), null);
  assert.equal(await session.sessionFromCookie(cookie, config, Date.now() + 8 * 24 * 3600 * 1000), null); // a week, then it is gone
  assert.equal(await session.sessionFromCookie(cookie, { ...config, allowedEmails: ["someone@else.test"] }), null);
  assert.equal(await session.sessionFromCookie(cookie, { ...config, sessionSecret: "z".repeat(40) }), null);
  assert.equal(await session.sessionFromCookie(undefined, config), null);
  assert.equal(await session.sessionFromCookie(cookie, null), null);
});

const ltidAuth = { mode: "ltid", username: "internal", password: "internal-pw", publicURL: "https://admin.example.test" };
const headers = (h = {}) => new Headers(h);

test("ltid mode: operator only with a verified session; Authorization and the Traefik marker are ignored", () => {
  assert.equal(access.adminAccess("/api/jobs", "GET", headers(), ltidAuth, { email: "op@example.test" }), "operator");
  assert.equal(access.adminAccess("/api/jobs", "GET", headers(), ltidAuth, null), "authenticate");
  assert.equal(access.adminAccess("/api/jobs", "GET", headers({ "x-terex-authenticated-user": "op" }), ltidAuth), "authenticate");
  assert.equal(access.adminAccess("/api/jobs", "GET", headers({ authorization: "Bearer x", }), ltidAuth), "authenticate");
  assert.equal(access.adminAccess("/api/jobs", "GET", headers({ authorization: `Basic ${Buffer.from("internal:internal-pw").toString("base64")}` }), ltidAuth), "authenticate");
  assert.equal(access.accessStatus("authenticate", ltidAuth), 401);
  assert.equal(access.requiresBasicChallenge("authenticate", ltidAuth), false);
});

test("ltid mode: cross-origin writes are refused and a missing public URL is unconfigured", () => {
  const op = { email: "op@example.test" };
  assert.equal(access.adminAccess("/api/jobs", "POST", headers({ origin: "https://evil.test", host: "admin.example.test" }), ltidAuth, op), "forbidden");
  assert.equal(access.adminAccess("/api/jobs", "POST", headers({ origin: "https://admin.example.test", host: "admin.example.test" }), ltidAuth, op), "operator");
  assert.equal(access.adminAccess("/api/jobs", "GET", headers(), { ...ltidAuth, publicURL: "" }, op), "unconfigured");
  // Existing public routes are untouched by the mode.
  assert.equal(access.adminAccess("/api/accounts/oauth/callback", "GET", headers(), ltidAuth, null), "oauth_callback");
});

test("proxy in ltid mode: 401 + login hint without a session, internal Basic credential with one", async () => {
  const base = { backendURL: "http://main-be:8000", auth: ltidAuth };
  const denied = await proxy.proxyAPIRequest(new Request("https://admin.example.test/api/jobs"), ["jobs"], { ...base, session: null }, async () => { throw new Error("must not forward"); });
  assert.equal(denied.status, 401);
  assert.equal(denied.headers.get("x-login-url"), "/auth/ltid/start");
  let sent;
  const ok = await proxy.proxyAPIRequest(new Request("https://admin.example.test/api/jobs", { headers: { authorization: "Bearer browser-token" } }), ["jobs"], { ...base, session: { email: "op@example.test" } }, async (_url, init) => { sent = new Headers(init.headers); return new Response("{}", { status: 200 }); });
  assert.equal(ok.status, 200);
  assert.equal(sent.get("authorization"), `Basic ${Buffer.from("internal:internal-pw").toString("base64")}`);
});

test("safeReturnPath only keeps same-site paths", () => {
  for (const [input, want] of [["/admin/jobs?x=1", "/admin/jobs?x=1"], ["//evil.test", "/"], ["https://evil.test", "/"], ["/\\evil", "/"], ["", "/"], [null, "/"], ["/auth/ltid/start", "/"]])
    assert.equal(ltid.safeReturnPath(input), want, String(input));
});

// A fake ltID: /api/token mints an id_token for `email`, /.well-known/jwks.json serves the key.
function fakeIdP(email, overrides = {}) {
  const { publicKey, privateKey } = crypto.generateKeyPairSync("ed25519");
  const kid = crypto.randomBytes(4).toString("hex"); // like ltID, kid is unique per key
  const jwk = { ...publicKey.export({ format: "jwk" }), kid };
  const sign = (claims) => {
    const head = Buffer.from(JSON.stringify({ alg: "EdDSA", kid, typ: "JWT" })).toString("base64url");
    const body = Buffer.from(JSON.stringify(claims)).toString("base64url");
    return `${head}.${body}.${crypto.sign(null, Buffer.from(`${head}.${body}`), privateKey).toString("base64url")}`;
  };
  const seen = [];
  const fetcher = async (url, init) => {
    seen.push({ url, init });
    if (url.endsWith("/.well-known/jwks.json")) return new Response(JSON.stringify({ keys: [jwk] }));
    const claims = { iss: "https://auth.example.test", sub: "u1", aud: "terex", email, email_verified: true, exp: Math.floor(Date.now() / 1000) + 60, ...overrides };
    return new Response(JSON.stringify({ id_token: sign(claims) }));
  };
  return { fetcher, seen };
}

async function login(idp, tweak = (x) => x) {
  const flow = fresh();
  const { location, cookie } = await flow.startLogin(config, "/admin/jobs");
  const url = new URL(location);
  assert.equal(url.origin, "https://auth.example.test");
  assert.equal(url.pathname, "/authorize");
  assert.equal(url.searchParams.get("code_challenge_method"), "S256");
  assert.equal(url.searchParams.get("redirect_uri"), "https://admin.example.test/auth/ltid/callback");
  return flow.finishLogin(config, tweak(cookie), "the-code", url.searchParams.get("state"), idp.fetcher);
}

test("full ltID flow: allowed e-mail gets in and returns to the requested page, with PKCE verifier sent", async () => {
  const idp = fakeIdP("OP@example.test");
  assert.deepEqual({ ...(await login(idp)) }, { email: "op@example.test", returnTo: "/admin/jobs" });
  const exchange = JSON.parse(idp.seen.find((call) => call.url.endsWith("/api/token")).init.body);
  assert.equal(exchange.grant_type, "authorization_code");
  assert.equal(exchange.client_secret, "client-secret");
  assert.ok(exchange.code_verifier.length >= 43);
});

test("ltID flow rejects: e-mail off the list, wrong audience/issuer, unverified e-mail, forged state", async () => {
  await assert.rejects(login(fakeIdP("intruder@example.test")), (error) => error.kind === "denied" && error.email === "intruder@example.test");
  await assert.rejects(login(fakeIdP("op@example.test", { aud: "another-app" })), (error) => error.kind === "exchange");
  await assert.rejects(login(fakeIdP("op@example.test", { iss: "https://evil.test" })), (error) => error.kind === "exchange");
  await assert.rejects(login(fakeIdP("op@example.test", { email_verified: false })), (error) => error.kind === "exchange");
  await assert.rejects(login(fakeIdP("op@example.test", { exp: Math.floor(Date.now() / 1000) - 5 })), (error) => error.kind === "exchange");
  await assert.rejects(fresh().finishLogin(config, undefined, "c", "s", fakeIdP("op@example.test").fetcher), (error) => error.kind === "state");
  const { cookie } = await ltid.startLogin(config, "/");
  await assert.rejects(fresh().finishLogin(config, cookie, "c", "forged-state", fakeIdP("op@example.test").fetcher), (error) => error.kind === "state");
});

test("an id_token signed by a different key is rejected", async () => {
  const good = fakeIdP("op@example.test");
  const evil = fakeIdP("op@example.test");
  const mixed = { fetcher: async (url, init) => (url.endsWith("/api/token") ? evil.fetcher(url, init) : good.fetcher(url, init)) };
  await assert.rejects(login(mixed), (error) => error.kind === "exchange");
});

test("domain rule: any @domain address, but not subdomains, lookalikes or malformed addresses", () => {
  const byDomain = session.ltidConfig({
    LTID_PUBLIC_URL: "https://a.test", LTID_CLIENT_ID: "t", LTID_CLIENT_SECRET: "s", SESSION_SECRET: "x".repeat(32),
    LTID_ALLOWED_DOMAINS: " @Legendary-Trio.me ", APP_PUBLIC_URL: "https://admin.test",
  });
  assert.ok(byDomain);
  assert.deepEqual(byDomain.allowedDomains, ["legendary-trio.me"]);
  for (const ok of ["cto@legendary-trio.me", "Anyone.Else@Legendary-Trio.me", "x+tag@legendary-trio.me"])
    assert.equal(session.isAllowedEmail(byDomain, ok), true, ok);
  for (const bad of ["x@gmail.com", "x@sub.legendary-trio.me", "x@legendary-trio.me.evil.com", "x@evil.com@legendary-trio.me", "legendary-trio.me", "@legendary-trio.me", "a b@legendary-trio.me", ""])
    assert.equal(session.isAllowedEmail(byDomain, bad), false, bad);
  // Exact addresses still work next to a domain rule, and with neither rule nobody gets in.
  const both = { ...byDomain, allowedEmails: ["ext@partner.test"] };
  assert.equal(session.isAllowedEmail(both, "ext@partner.test"), true);
  assert.equal(session.ltidConfig({ LTID_PUBLIC_URL: "https://a.test", LTID_CLIENT_ID: "t", LTID_CLIENT_SECRET: "s", SESSION_SECRET: "x".repeat(32), APP_PUBLIC_URL: "https://admin.test" }), null);
});

test("full flow with a domain rule lets a new colleague in and still refuses outsiders", async () => {
  const domainConfig = { ...config, allowedEmails: [], allowedDomains: ["example.test"] };
  const flow = (email) => { const f = fresh(), idp = fakeIdP(email); return f.startLogin(domainConfig, "/").then(({ location, cookie }) =>
    f.finishLogin(domainConfig, cookie, "code", new URL(location).searchParams.get("state"), idp.fetcher)); };
  assert.equal((await flow("new.person@example.test")).email, "new.person@example.test");
  await assert.rejects(flow("person@gmail.com"), (error) => error.kind === "denied");
});

test("a session in use is renewed once less than half of it is left; an idle week signs you out", async () => {
  const t0 = Date.parse("2026-12-10T10:00:00Z");
  const cookie = await session.createSession(config, "op@example.test", t0);
  const day = 24 * 3600 * 1000;
  // Fresh: nothing to renew.
  assert.equal(await session.refreshedSession(cookie, config, t0 + 1 * day), null);
  assert.equal(await session.refreshedSession(cookie, config, t0 + 3 * day), null);
  // Past the half: a new cookie for the full week, which is valid long after the old one would have ended.
  const renewed = await session.refreshedSession(cookie, config, t0 + 4 * day);
  assert.ok(renewed && renewed !== cookie);
  assert.deepEqual(await session.sessionFromCookie(renewed, config, t0 + 10 * day), { email: "op@example.test" });
  assert.equal(await session.sessionFromCookie(cookie, config, t0 + 8 * day), null);
  // Not valid, not renewed: expired, wrong secret, removed from the allow-list, nothing, no configuration.
  assert.equal(await session.refreshedSession(cookie, config, t0 + 8 * day), null);
  assert.equal(await session.refreshedSession(cookie, { ...config, sessionSecret: "z".repeat(40) }, t0 + 4 * day), null);
  assert.equal(await session.refreshedSession(cookie, { ...config, allowedEmails: ["someone@else.test"] }, t0 + 4 * day), null);
  assert.equal(await session.refreshedSession(undefined, config, t0 + 4 * day), null);
  assert.equal(await session.refreshedSession(cookie, null, t0 + 4 * day), null);
  // The cookie that the callback and the renewal set has the same attributes: a week, httpOnly, same-site.
  const opts = session.sessionCookieOptions(config);
  assert.equal(opts.maxAge, 7 * 24 * 3600);
  assert.equal(opts.httpOnly, true);
  assert.equal(opts.sameSite, "lax");
});
