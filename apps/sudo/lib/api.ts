// Tiny API client for the sudo surface. Mirrors apps/web/lib/api.ts
// but with a distinct cookie name (`brexit_sudo_token`) so the
// operator and customer sessions never share a scope. Hosts differ
// in production (sudo.brexit.dev vs app.brexit.dev) so cookies are
// already isolated; this just keeps the local dev story (both on
// localhost) safe too.
//
// Defaults to the hosted API so production builds work without any
// extra config. Local dev overrides via NEXT_PUBLIC_API_URL in
// apps/sudo/.env (see .env.example).
export const API_BASE: string =
  process.env.NEXT_PUBLIC_API_URL ?? "https://api.brexit.dev";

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
  code: string;
  redirectUri: string;
}): Promise<SsoExchangeResult> {
  const r = await fetch(`${API_BASE}/v1/auth/sso/exchange`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      surface: "sudo",
      code: args.code,
      redirect_uri: args.redirectUri,
    }),
  });
  if (!r.ok) throw new Error(`sso/exchange ${r.status}: ${await r.text()}`);
  return (await r.json()) as SsoExchangeResult;
}

const COOKIE_NAME = "brexit_sudo_token";

export function persistToken(plaintext: string) {
  if (typeof document === "undefined") return;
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
}

export async function apiFetch<T = unknown>(
  path: string,
  init: RequestInit = {},
): Promise<T> {
  const token = readToken();
  const headers = new Headers(init.headers ?? {});
  if (token) headers.set("Authorization", `Bearer ${token}`);
  if (init.body && !headers.has("content-type")) {
    headers.set("content-type", "application/json");
  }
  const r = await fetch(`${API_BASE}${path}`, { ...init, headers });
  if (!r.ok) {
    const text = await r.text();
    const err = new Error(`${init.method ?? "GET"} ${path} → ${r.status}: ${text}`) as Error & {
      status?: number;
    };
    err.status = r.status;
    throw err;
  }
  if (r.status === 204) return undefined as T;
  const ct = r.headers.get("content-type") ?? "";
  if (ct.includes("application/json")) return (await r.json()) as T;
  return (await r.text()) as unknown as T;
}

// ---- impersonation -------------------------------------------------
//
// Sudo-only flow that mints a CustomerScope-pinned bearer token owned
// by the operator. The token is handed off to the customer app via a
// new-tab navigation to ${WEB_APP_URL}/app/impersonate?token=... so
// the operator can drive the customer surface as that customer. Every
// start/stop is audited server-side; this module just orchestrates
// the UX and a small LocalStorage list so the operator can see and
// revoke their own active impersonations.

export interface StartImpersonationResult {
  token_id: string;
  plaintext: string;
  customer_id: string;
  label?: string;
}

export async function startImpersonation(args: {
  customerID: string;
  reason: string;
  label?: string;
}): Promise<StartImpersonationResult> {
  return apiFetch<StartImpersonationResult>(
    `/v1/admin/impersonate/${encodeURIComponent(args.customerID)}`,
    {
      method: "POST",
      body: JSON.stringify({ reason: args.reason, label: args.label }),
    },
  );
}

export async function stopImpersonation(tokenID: string): Promise<void> {
  await apiFetch(`/v1/admin/impersonate/${encodeURIComponent(tokenID)}`, {
    method: "DELETE",
  });
  removeActiveImpersonation(tokenID);
}

export interface ActiveImpersonation {
  token_id: string;
  customer_id: string;
  customer_name?: string;
  label?: string;
  started_at: string;
}

const ACTIVE_KEY = "brexit_sudo_active_impersonations";

export function listActiveImpersonations(): ActiveImpersonation[] {
  if (typeof localStorage === "undefined") return [];
  const raw = localStorage.getItem(ACTIVE_KEY);
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? (parsed as ActiveImpersonation[]) : [];
  } catch {
    return [];
  }
}

export function recordActiveImpersonation(entry: ActiveImpersonation) {
  if (typeof localStorage === "undefined") return;
  const next = [entry, ...listActiveImpersonations().filter((e) => e.token_id !== entry.token_id)];
  localStorage.setItem(ACTIVE_KEY, JSON.stringify(next));
  notifyImpersonationChange();
}

export function removeActiveImpersonation(tokenID: string) {
  if (typeof localStorage === "undefined") return;
  const next = listActiveImpersonations().filter((e) => e.token_id !== tokenID);
  localStorage.setItem(ACTIVE_KEY, JSON.stringify(next));
  notifyImpersonationChange();
}

const IMPERSONATION_EVENT = "brexit:impersonation-changed";

function notifyImpersonationChange() {
  if (typeof window === "undefined") return;
  window.dispatchEvent(new CustomEvent(IMPERSONATION_EVENT));
}

export function onImpersonationChange(cb: () => void): () => void {
  if (typeof window === "undefined") return () => {};
  const handler = () => cb();
  window.addEventListener(IMPERSONATION_EVENT, handler);
  window.addEventListener("storage", handler);
  return () => {
    window.removeEventListener(IMPERSONATION_EVENT, handler);
    window.removeEventListener("storage", handler);
  };
}

export function customerAppOrigin(): string {
  if (typeof process !== "undefined") {
    const u = process.env.NEXT_PUBLIC_WEB_APP_URL;
    if (u) return u;
  }
  // Default to the hosted customer app; local dev overrides via
  // NEXT_PUBLIC_WEB_APP_URL=http://localhost:3000 in apps/sudo/.env.
  return "https://app.brexit.dev";
}

export function sudoOrigin(): string {
  if (typeof window !== "undefined") return window.location.origin;
  return "";
}

export function buildImpersonationHandoffURL(args: {
  token: string;
  tokenID: string;
  operatorEmail: string;
  customerID: string;
  customerName?: string;
  label?: string;
}): string {
  const u = new URL(`${customerAppOrigin()}/app/impersonate`);
  u.searchParams.set("token", args.token);
  u.searchParams.set("token_id", args.tokenID);
  u.searchParams.set("operator", args.operatorEmail);
  u.searchParams.set("customer", args.customerID);
  if (args.customerName) u.searchParams.set("customer_name", args.customerName);
  if (args.label) u.searchParams.set("label", args.label);
  u.searchParams.set("sudo_return_url", sudoOrigin());
  return u.toString();
}
