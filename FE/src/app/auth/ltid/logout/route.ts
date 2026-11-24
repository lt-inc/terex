import { NextResponse, type NextRequest } from "next/server";
import { runtimeLtidConfig, SESSION_COOKIE } from "@/lib/ltid-session";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

export async function GET(request: NextRequest) {
  const config = runtimeLtidConfig();
  const response = NextResponse.redirect(new URL("/", config?.appURL ?? request.nextUrl.origin));
  response.cookies.delete({ name: SESSION_COOKIE, path: "/" });
  response.headers.set("Cache-Control", "no-store");
  return response;
}
