import { NextResponse, type NextRequest } from "next/server";
import { startLogin } from "@/lib/ltid";
import { OAUTH_COOKIE, runtimeLtidConfig } from "@/lib/ltid-session";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

export async function GET(request: NextRequest) {
  const config = process.env["FE_AUTH_MODE"] === "ltid" ? runtimeLtidConfig() : null;
  if (!config) return NextResponse.json({ detail: "ltID sign-in is not configured." }, { status: 503 });
  const { location, cookie } = await startLogin(config, request.nextUrl.searchParams.get("rd"));
  const response = NextResponse.redirect(location);
  response.cookies.set(OAUTH_COOKIE, cookie, {
    httpOnly: true,
    secure: config.appURL.startsWith("https://"),
    sameSite: "lax",
    path: "/auth/ltid",
    maxAge: 600,
  });
  response.headers.set("Cache-Control", "no-store");
  return response;
}
