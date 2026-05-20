import { NextResponse, type NextRequest } from "next/server";

// Auth gating for the operator console.
//
// sudo.brexit.dev is fronted by Cloudflare Access in production and
// gated again here by the operator session cookie (`brexit_sudo_token`,
// set by the local-SSO sign-in form). Two rules, mirroring the
// customer surface in apps/web/proxy.ts:
//
//   1. Signed-in operators hitting /sign-in are bounced to / so the
//      back button after auth doesn't expose the sign-in page.
//   2. Signed-out visitors hitting any other route are bounced to
//      /sign-in?next=<path>.

const COOKIE_NAME = "brexit_sudo_token";

function isPublic(path: string): boolean {
  return path === "/sign-in" || path === "/sign-in/";
}

export function proxy(req: NextRequest) {
  const { pathname } = req.nextUrl;
  const token = req.cookies.get(COOKIE_NAME)?.value;

  if (isPublic(pathname) && token) {
    const next = req.nextUrl.searchParams.get("next");
    const url = req.nextUrl.clone();
    url.pathname = next && next.startsWith("/") && !isPublic(next) ? next : "/";
    url.search = "";
    return NextResponse.redirect(url, 307);
  }

  if (!token && !isPublic(pathname)) {
    const url = req.nextUrl.clone();
    url.pathname = "/sign-in";
    url.search = "";
    if (pathname !== "/") url.searchParams.set("next", pathname);
    return NextResponse.redirect(url, 307);
  }

  return NextResponse.next();
}

export const config = {
  matcher: ["/((?!_next/|_vercel/|.*\\..*).*)"],
};
