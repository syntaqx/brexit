// Tiny API client used by the demo flow. The full TypeScript SDK is
// generated separately via `go generate ./...`; this file only covers
// what the playground + dashboard need before that's wired in.
//
// Defaults to the hosted API so production builds work without any
// extra config. Local dev overrides via NEXT_PUBLIC_API_URL in
// apps/web/.env (see .env.example).
export const API_BASE: string =
  process.env.NEXT_PUBLIC_API_URL ?? "https://api.brexit.dev";

export type Surface = "customers" | "sudo";

export interface SsoExchangeResult {
  token: { id: string; plaintext: string; label?: string };
  principal: {
    user_id?: string;
    operator_id?: string;
    email: string;
    first_name?: string;
    last_name?: string;
    roles?: string[];
    is_operator: boolean;
  };
}

export async function ssoExchange(args: {
  surface: Surface;
  code: string;
  redirectUri: string;
}): Promise<SsoExchangeResult> {
  const r = await fetch(`${API_BASE}/v1/auth/sso/exchange`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      surface: args.surface,
      code: args.code,
      redirect_uri: args.redirectUri,
    }),
  });
  if (!r.ok) {
    const text = await r.text();
    throw new Error(`sso/exchange ${r.status}: ${text}`);
  }
  return (await r.json()) as SsoExchangeResult;
}

export async function apiFetch<T = unknown>(
  path: string,
  init: RequestInit = {},
): Promise<T> {
  const token = readToken();
  const headers = new Headers(init.headers);
  if (token) headers.set("authorization", `Bearer ${token}`);
  if (!headers.has("content-type") && init.body) {
    headers.set("content-type", "application/json");
  }
  // Inject tenancy headers from the active scope so every endpoint
  // that filters by customer/entity has what it needs. Callers can
  // override either header explicitly.
  const scope = readScope();
  if (scope?.customer_id && !headers.has("x-brexit-customer")) {
    headers.set("x-brexit-customer", scope.customer_id);
  }
  if (scope?.legal_entity_id && !headers.has("x-brexit-entity")) {
    headers.set("x-brexit-entity", scope.legal_entity_id);
  }
  const r = await fetch(`${API_BASE}${path}`, { ...init, headers });
  if (!r.ok) {
    const text = await r.text();
    throw new Error(`${path} ${r.status}: ${text}`);
  }
  if (r.status === 204) return undefined as T;
  // Some endpoints return JSON, some return empty bodies - guard so a
  // 200-with-no-body doesn't blow up the parser.
  const ct = r.headers.get("content-type") ?? "";
  if (!ct.includes("application/json")) {
    const text = await r.text();
    return (text ? text : undefined) as T;
  }
  const text = await r.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

// ---- session cookie helpers ----------------------------------------
//
// The token lives in a host-only `brexit_token` cookie. SameSite=Lax
// is enough - the API is on a sibling host (api.brexit.dev) so the
// browser will send the cookie on top-level navigations and fetch()
// when we attach it via the Authorization header. We intentionally do
// NOT rely on the cookie traveling with cross-host requests; every
// fetch reads the cookie and sets `Authorization: Bearer ...`
// explicitly.

const COOKIE_NAME = "brexit_token";

export function persistToken(plaintext: string) {
  if (typeof document === "undefined") return;
  // 14 days
  const expires = new Date(Date.now() + 14 * 24 * 60 * 60 * 1000).toUTCString();
  document.cookie = `${COOKIE_NAME}=${encodeURIComponent(plaintext)}; path=/; SameSite=Lax; expires=${expires}`;
}

export function readToken(): string | null {
  if (typeof document === "undefined") return null;
  const raw = document.cookie
    .split(";")
    .map((c) => c.trim())
    .find((c) => c.startsWith(`${COOKIE_NAME}=`));
  if (!raw) return null;
  return decodeURIComponent(raw.slice(COOKIE_NAME.length + 1));
}

export function clearToken() {
  if (typeof document === "undefined") return;
  document.cookie = `${COOKIE_NAME}=; path=/; SameSite=Lax; expires=Thu, 01 Jan 1970 00:00:00 GMT`;
  clearMe();
  clearScope();
  clearImpersonation();
}

// ---- principal cache + tenancy scope (localStorage) ---------------
//
// /v1/me/summary only returns counts; the principal lives on /v1/me
// and we don't want to re-fetch it on every page. The minimal principal
// is stored locally on sign-in and read by the layout + settings.
//
// The tenancy scope (active customer + legal entity) drives the
// X-Brexit-Customer / X-Brexit-Entity headers apiFetch injects. The
// layout bootstraps it from /v1/dashboard on first load when missing.

export interface CachedPrincipal {
  user_id?: string;
  email: string;
  first_name?: string;
  last_name?: string;
  is_operator?: boolean;
}

export interface TenancyScope {
  customer_id: string;
  legal_entity_id?: string;
}

const ME_KEY = "brexit_me";
const SCOPE_KEY = "brexit_scope";

export function persistMe(p: CachedPrincipal) {
  if (typeof localStorage === "undefined") return;
  localStorage.setItem(ME_KEY, JSON.stringify(p));
}

export function readMe(): CachedPrincipal | null {
  if (typeof localStorage === "undefined") return null;
  const raw = localStorage.getItem(ME_KEY);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as CachedPrincipal;
  } catch {
    return null;
  }
}

export function clearMe() {
  if (typeof localStorage === "undefined") return;
  localStorage.removeItem(ME_KEY);
}

export function persistScope(s: TenancyScope) {
  if (typeof localStorage === "undefined") return;
  localStorage.setItem(SCOPE_KEY, JSON.stringify(s));
}

export function readScope(): TenancyScope | null {
  if (typeof localStorage === "undefined") return null;
  const raw = localStorage.getItem(SCOPE_KEY);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as TenancyScope;
  } catch {
    return null;
  }
}

export function clearScope() {
  if (typeof localStorage === "undefined") return;
  localStorage.removeItem(SCOPE_KEY);
}

// ---- impersonation state (localStorage) ---------------------------
//
// When an operator hands off an impersonation token to the customer
// app (via /app/impersonate?...), the customer app stores this state
// so its layout can render the persistent banner and the "stop"
// button knows which token to revoke. The actual bearer token still
// lives in the regular brexit_token cookie - this is just the
// metadata that drives the banner.
//
// Cleared whenever the user signs out or stops impersonation.

export interface ImpersonationState {
  token_id: string;
  operator_email: string;
  customer_id: string;
  customer_name?: string;
  label?: string;
  sudo_return_url?: string;
  started_at: string;
}

const IMP_KEY = "brexit_imp";

export function persistImpersonation(s: ImpersonationState) {
  if (typeof localStorage === "undefined") return;
  localStorage.setItem(IMP_KEY, JSON.stringify(s));
}

export function readImpersonation(): ImpersonationState | null {
  if (typeof localStorage === "undefined") return null;
  const raw = localStorage.getItem(IMP_KEY);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as ImpersonationState;
  } catch {
    return null;
  }
}

export function clearImpersonation() {
  if (typeof localStorage === "undefined") return;
  localStorage.removeItem(IMP_KEY);
}
