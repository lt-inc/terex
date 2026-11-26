import { proxyLegendaryAI } from "@/lib/legendary-ai-proxy";
import { runtimeLtidConfig, sessionFromCookie, SESSION_COOKIE } from "@/lib/ltid-session";
import type { NextRequest } from "next/server";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

type Context = { params: Promise<{ path: string[] }> };

async function handle(request: NextRequest, context: Context) {
  const env = process.env; // dynamic lookup: runtime-configurable in the production image
  const mode = env["FE_AUTH_MODE"];
  const { path } = await context.params;
  return proxyLegendaryAI(request, path, {
    url: env["LEGENDARY_AI_URL"],
    token: env["LEGENDARY_AI_ADMIN_TOKEN"],
    session: mode === "ltid" ? await sessionFromCookie(request.cookies.get(SESSION_COOKIE)?.value, runtimeLtidConfig()) : null,
    auth: { mode, username: env["ADMIN_USERNAME"], password: env["ADMIN_PASSWORD"], publicURL: env["APP_PUBLIC_URL"] },
  });
}

export { handle as GET, handle as PUT, handle as DELETE };
