// Server-side bridge from the terex panel to Legendary AI's internal admin API. The browser never sees the
// admin token or the OpenRouter key: this route checks the operator session, then calls the service over the
// cluster network with a shared bearer token.
import { accessDetail, accessStatus, adminAccess, type AdminAccessConfig, type OperatorSession } from "./admin-access";

export interface LegendaryAIConfig {
  url?: string; // http://legendary-ai-be.admin.svc:8080
  token?: string; // LEGENDARY_AI_ADMIN_TOKEN
  auth: AdminAccessConfig;
  session?: OperatorSession | null;
}

// Allow-list: only what the panel needs, with the methods it needs. Anything else is a 404.
const ROUTES: { path: string; methods: string[]; maxBody?: number }[] = [
  { path: "settings", methods: ["GET", "PUT"] },
  { path: "openrouter", methods: ["GET"] },
  { path: "openrouter/key", methods: ["PUT", "DELETE"] },
  { path: "spend", methods: ["GET"] },
  { path: "search", methods: ["GET", "PUT"] },
  { path: "documents", methods: ["GET", "PUT"] },
  { path: "api-limits", methods: ["GET", "PUT"] },
  { path: "media", methods: ["GET", "PUT"] },
  { path: "media/models", methods: ["GET"] },
  { path: "presets", methods: ["GET", "PUT"], maxBody: 512 * 1024 }, // the whole list of roles and styles is replaced at once
];
const DEFAULT_MAX_BODY = 16 * 1024;

export function legendaryTarget(base: string | undefined, segments: readonly string[], search: string): URL | null {
  const path = segments.join("/");
  if (!base || segments.some((s) => !s || s === "." || s === ".." || /[\u0000\r\n/\\]/.test(s))) return null;
  if (!ROUTES.some((r) => r.path === path)) return null;
  if (search !== "" && !/^\?[A-Za-z0-9=&_.-]*$/.test(search)) return null;
  try {
    const url = new URL(base);
    if ((url.protocol !== "http:" && url.protocol !== "https:") || url.username || url.password || url.pathname !== "/" || url.search || url.hash) return null;
    const target = new URL(url.origin);
    target.pathname = `/internal/admin/${path}`;
    target.search = search;
    return target;
  } catch {
    return null;
  }
}

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json", "Cache-Control": "no-store" } });
}

export async function proxyLegendaryAI(
  request: Request,
  segments: readonly string[],
  config: LegendaryAIConfig,
  fetcher: typeof fetch = fetch,
): Promise<Response> {
  const inbound = new URL(request.url);
  const access = adminAccess(inbound.pathname, request.method, request.headers, config.auth, config.session);
  if (access !== "operator") {
    const res = json(accessStatus(access, config.auth), { detail: accessDetail(access) });
    if (access === "authenticate" && config.auth.mode === "ltid") res.headers.set("X-Login-URL", "/auth/ltid/start");
    return res;
  }
  const target = legendaryTarget(config.url, segments, inbound.search);
  const route = ROUTES.find((r) => r.path === segments.join("/"));
  if (!target || !route) return json(404, { detail: "Not found." });
  if (!route.methods.includes(request.method)) return json(405, { detail: "Method not allowed." });
  if (!config.token) return json(503, { detail: "LEGENDARY_AI_ADMIN_TOKEN не задан в terex-fe." });

  const headers = new Headers({ Authorization: `Bearer ${config.token}`, Accept: "application/json" });
  let body: string | undefined;
  if (request.method === "PUT") {
    body = await request.text();
    if (body.length > (route.maxBody ?? DEFAULT_MAX_BODY)) return json(413, { detail: "Body too large." });
    headers.set("Content-Type", "application/json");
  }
  try {
    const upstream = await fetcher(target, { method: request.method, headers, body, cache: "no-store", signal: AbortSignal.timeout(20_000) });
    const text = await upstream.text();
    // An auth failure here is our own misconfiguration (wrong shared token), not the operator's.
    if (upstream.status === 401) return json(502, { detail: "Legendary AI отклонил токен terex: проверьте LEGENDARY_AI_ADMIN_TOKEN." });
    return new Response(text, { status: upstream.status, headers: { "Content-Type": "application/json", "Cache-Control": "no-store" } });
  } catch {
    return json(502, { detail: "Legendary AI недоступен." });
  }
}
