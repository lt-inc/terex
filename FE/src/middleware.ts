import { NextRequest, NextResponse } from "next/server";
import { refreshedSession, runtimeLtidConfig, sessionCookieOptions, sessionFromCookie, SESSION_COOKIE } from "./lib/ltid-session";
import { accessDetail, accessStatus, adminAccess, requiresBasicChallenge, type AdminAccessConfig } from "./lib/admin-access";

function runtimeConfig(): AdminAccessConfig {
  const environment = process.env;
  return {
    mode: environment["FE_AUTH_MODE"],
    username: environment["ADMIN_USERNAME"],
    password: environment["ADMIN_PASSWORD"],
    publicURL: environment["APP_PUBLIC_URL"],
  };
}

export async function middleware(request: NextRequest) {
  const credentials = runtimeConfig();
  const ltid = credentials.mode === "ltid" ? runtimeLtidConfig() : null;
  const session = ltid ? await sessionFromCookie(request.cookies.get(SESSION_COOKIE)?.value, ltid) : null;
  const access = adminAccess(request.nextUrl.pathname, request.method, request.headers, credentials, session);
  if (access === "operator" && ltid && session) {
    // Someone who is working keeps the session: it is renewed once less than half of it is left.
    const fresh = await refreshedSession(request.cookies.get(SESSION_COOKIE)?.value, ltid);
    const next = NextResponse.next();
    if (fresh) next.cookies.set(SESSION_COOKIE, fresh, sessionCookieOptions(ltid));
    return next;
  }
  if (access === "operator" || access === "service" || access === "oauth_callback" || access === "pairing_payload") return NextResponse.next();
  const isAPI = request.nextUrl.pathname.startsWith("/api/");
  // Signed-out browser navigation goes straight to ltID instead of showing an error page.
  if (access === "authenticate" && credentials.mode === "ltid" && ltid && !isAPI && (request.method === "GET" || request.method === "HEAD")) {
    const target = new URL("/auth/ltid/start", ltid.appURL);
    target.searchParams.set("rd", request.nextUrl.pathname + request.nextUrl.search);
    const redirect = NextResponse.redirect(target);
    redirect.headers.set("Cache-Control", "no-store");
    return redirect;
  }
  const response = isAPI
    ? NextResponse.json({ detail: accessDetail(access) }, { status: accessStatus(access, credentials) })
    : new NextResponse(accessDetail(access), { status: accessStatus(access, credentials) });
  response.headers.set("Cache-Control", "no-store");
  if (requiresBasicChallenge(access, credentials)) response.headers.set("WWW-Authenticate", 'Basic realm="Terex Admin", charset="UTF-8"');
  return response;
}

export const config = { matcher: ["/", "/admin/:path*", "/api/:path*"] };
