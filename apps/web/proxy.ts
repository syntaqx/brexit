import { NextResponse, type NextRequest } from "next/server";

// Host-aware routing + auth gating.
//
// One Next.js app, one Vercel project, two attached domains in prod:
//
//   brexit.dev          → apex marketing
//   app.brexit.dev      → product (sign-in / dashboard / docs)
//
// Every product route lives under literal `/app/*` in code so the
// same files serve both URL shapes:
//
//   apps/web/app/(marketing)/page.tsx      → /            (apex)
//   apps/web/app/app/sign-in/page.tsx      → /app/sign-in (local) or /sign-in (prod)
//   apps/web/app/app/dashboard/page.tsx    → /app/dashboard or /dashboard
//   apps/web/app/app/docs/...              → /app/docs/*  or /docs/*
//
// Routing:
//   - PRODUCT_HOSTS rewrite `/foo` → `/app/foo` so users see clean URLs
//   - APEX_HOSTS 308 any `/app/*` over to the product host
//   - Local dev uses the literal `/app/*` URLs directly
//
// Auth gating runs uniformly on the product side. Two rules:
//   1. Signed-in users hitting /sign-in are bounced to /dashboard so
//      the back button doesn't expose the sign-in page after auth.
//   2. Signed-out users hitting any product route except /sign-in or
//      the public /docs are bounced to /sign-in?next=<path>.

const PRODUCT_HOSTS = new Set(["app.brexit.dev", "app.brexit.dev."]);

const APEX_HOSTS = new Set([
  "brexit.dev",
  "www.brexit.dev",
  "brexit.dev.",
  "www.brexit.dev.",
]);

const COOKIE_NAME = "brexit_token";
const SIGN_IN_INTERNAL = "/app/sign-in";
const DASHBOARD_INTERNAL = "/app/dashboard";

// Paths that should never be auth-gated even when they live under
// /app/*. /app/docs is public architecture documentation.
// /app/impersonate is the Sudo handoff receiver - it accepts the
// token from the query string and persists it client-side, so the
// cookie isn't set yet at the time of the navigation.
const PUBLIC_PRODUCT_PREFIXES = ["/app/docs", "/app/impersonate"];

function isPublicProduct(internalPath: string): boolean {
  if (internalPath === SIGN_IN_INTERNAL) return true;
  if (internalPath === SIGN_IN_INTERNAL + "/") return true;
  return PUBLIC_PRODUCT_PREFIXES.some(
    (p) => internalPath === p || internalPath.startsWith(p + "/"),
  );
}

function isProductInternal(internalPath: string): boolean {
  return internalPath === "/app" || internalPath.startsWith("/app/");
}

function gate(req: NextRequest, internalPath: string): NextResponse | null {
  const token = req.cookies.get(COOKIE_NAME)?.value;

  // Signed in + visiting sign-in → bounce to dashboard (or ?next=).
  if (
    (internalPath === SIGN_IN_INTERNAL ||
      internalPath === SIGN_IN_INTERNAL + "/") &&
    token
  ) {
    const next = req.nextUrl.searchParams.get("next");
    const url = req.nextUrl.clone();
    url.pathname = next && next.startsWith("/app/") ? next : DASHBOARD_INTERNAL;
    url.search = "";
    return NextResponse.redirect(url, 307);
  }

  // Signed out + visiting a gated product route → bounce to sign-in.
  if (!token && isProductInternal(internalPath) && !isPublicProduct(internalPath)) {
    const url = req.nextUrl.clone();
    url.pathname = SIGN_IN_INTERNAL;
    url.search = "";
    if (internalPath !== "/app" && internalPath !== "/app/") {
      url.searchParams.set("next", internalPath);
    }
    return NextResponse.redirect(url, 307);
  }

  return null;
}

// stripInternalPrefix maps an internal /app/foo path back to a clean
// /foo URL so production product-host redirects stay user-facing.
function stripInternalPrefix(loc: string): string {
  try {
    const u = new URL(loc);
    if (u.pathname.startsWith("/app/")) {
      u.pathname = u.pathname.slice(4) || "/";
    } else if (u.pathname === "/app") {
      u.pathname = "/";
    }
    return u.toString();
  } catch {
    // Relative path: drop the /app prefix in place.
    if (loc.startsWith("/app/")) return loc.slice(4) || "/";
    if (loc === "/app") return "/";
    return loc;
  }
}

export function proxy(req: NextRequest) {
  const host = (req.headers.get("host") ?? "").toLowerCase();
  const { pathname, search } = req.nextUrl;

  // Production product host.
  if (PRODUCT_HOSTS.has(host)) {
    if (pathname === "/app" || pathname.startsWith("/app/")) {
      const stripped = pathname.replace(/^\/app/, "") || "/";
      const url = req.nextUrl.clone();
      url.pathname = stripped;
      return NextResponse.redirect(url, 308);
    }
    const internalPath = pathname === "/" ? "/app" : `/app${pathname}`;
    const gated = gate(req, internalPath);
    if (gated) {
      // Redirect targets from gate() use internal /app/* paths; strip
      // them back to user-facing URLs.
      const loc = gated.headers.get("location");
      if (loc) {
        const out = NextResponse.redirect(stripInternalPrefix(loc), gated.status);
        // Preserve Set-Cookie headers if any.
        gated.headers.forEach((v, k) => {
          if (k.toLowerCase() === "set-cookie") out.headers.append(k, v);
        });
        return out;
      }
      return gated;
    }
    const url = req.nextUrl.clone();
    url.pathname = internalPath;
    return NextResponse.rewrite(url);
  }

  // Production apex host → forward any /app/* request to product host.
  if (APEX_HOSTS.has(host)) {
    if (pathname === "/app" || pathname.startsWith("/app/")) {
      const stripped = pathname.replace(/^\/app/, "") || "/";
      return NextResponse.redirect(
        `https://app.brexit.dev${stripped}${search}`,
        308,
      );
    }
    return NextResponse.next();
  }

  // Local dev: gate directly on the literal /app/* paths.
  if (isProductInternal(pathname)) {
    const gated = gate(req, pathname);
    if (gated) return gated;
  }
  return NextResponse.next();
}

export const config = {
  matcher: ["/((?!_next/|_vercel/|.*\\..*).*)"],
};
