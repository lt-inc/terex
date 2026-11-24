import { NextResponse, type NextRequest } from "next/server";
import { finishLogin, LtidError } from "@/lib/ltid";
import { createSession, OAUTH_COOKIE, runtimeLtidConfig, SESSION_COOKIE, SESSION_TTL_SECONDS } from "@/lib/ltid-session";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

function page(status: number, message: string): NextResponse {
  const escaped = message.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
  return new NextResponse(
    `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
      `<body style="margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#1f2228;color:#fff;font-family:system-ui,sans-serif">` +
      `<div style="max-width:360px;padding:24px;border:1px solid rgba(255,255,255,.2);text-align:center">` +
      `<p style="color:rgba(255,255,255,.8)">${escaped}</p><p><a href="/auth/ltid/start" style="color:#fff">Войти снова</a></p></div></body>`,
    { status, headers: { "Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store" } },
  );
}

export async function GET(request: NextRequest) {
  const config = process.env["FE_AUTH_MODE"] === "ltid" ? runtimeLtidConfig() : null;
  if (!config) return NextResponse.json({ detail: "ltID sign-in is not configured." }, { status: 503 });
  const params = request.nextUrl.searchParams;
  try {
    const { email, returnTo } = await finishLogin(
      config,
      request.cookies.get(OAUTH_COOKIE)?.value,
      params.get("code"),
      params.get("state"),
    );
    const response = NextResponse.redirect(new URL(returnTo, config.appURL));
    response.cookies.set(SESSION_COOKIE, await createSession(config, email), {
      httpOnly: true,
      secure: config.appURL.startsWith("https://"),
      sameSite: "lax",
      path: "/",
      maxAge: SESSION_TTL_SECONDS,
    });
    response.cookies.delete({ name: OAUTH_COOKIE, path: "/auth/ltid" });
    response.headers.set("Cache-Control", "no-store");
    return response;
  } catch (error) {
    if (error instanceof LtidError && error.kind === "denied") return page(403, `Доступ запрещён для ${error.email}.`);
    if (error instanceof LtidError && error.kind === "state") return page(400, "Сессия входа истекла. Попробуйте ещё раз.");
    return page(502, "Не удалось войти через ltID. Попробуйте ещё раз.");
  }
}
