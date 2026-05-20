"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";

import {
  apiFetch,
  clearToken,
  persistScope,
  readImpersonation,
  readMe,
  readToken,
  type CachedPrincipal,
  type ImpersonationState,
} from "@/lib/api";
import { cn } from "@/lib/ui";

// /v1/dashboard payload - gives us customer + entities (drives the
// scope header) and the badge counts in a single round trip.
interface DashboardEntity {
  legal_entity_id: string;
  legal_name: string;
  is_primary?: boolean;
}

interface DashboardResponse {
  customer: {
    customer_id: string;
    legal_name: string;
    lifecycle_stage: string;
    entities: DashboardEntity[];
  };
  pending_approvals?: number;
  unread_notifications?: number;
  open_cases?: number;
}

interface NavItem {
  href: string;
  label: string;
  group: "primary" | "secondary";
  badge?: (s: DashboardResponse | null) => number | undefined;
}

const NAV: NavItem[] = [
  { href: "/app/dashboard", label: "dashboard", group: "primary" },
  { href: "/app/cards", label: "cards", group: "primary" },
  { href: "/app/transactions", label: "transactions", group: "primary" },
  {
    href: "/app/approvals",
    label: "approvals",
    group: "primary",
    badge: (s) => s?.pending_approvals,
  },
  {
    href: "/app/notifications",
    label: "notifications",
    group: "secondary",
    badge: (s) => s?.unread_notifications,
  },
  { href: "/app/bills", label: "bills", group: "secondary" },
  { href: "/app/expenses", label: "expenses", group: "secondary" },
  { href: "/app/members", label: "team", group: "secondary" },
  { href: "/app/playground", label: "playground", group: "secondary" },
  { href: "/app/settings", label: "settings", group: "secondary" },
];

export default function AuthedLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  const router = useRouter();
  const pathname = usePathname();
  const [me, setMe] = useState<CachedPrincipal | null>(null);
  const [dash, setDash] = useState<DashboardResponse | null>(null);
  const [scopeReady, setScopeReady] = useState(false);
  const [impersonation, setImpersonation] = useState<ImpersonationState | null>(
    null,
  );

  const bootstrap = useCallback(async () => {
    try {
      // First call resolves the customer + entities. We persist a
      // scope before any other API call fires so subsequent requests
      // carry X-Brexit-Customer + X-Brexit-Entity automatically.
      const d = await apiFetch<DashboardResponse>("/v1/dashboard");
      if (d.customer?.customer_id) {
        const primary =
          d.customer.entities.find((e) => e.is_primary) ??
          d.customer.entities[0];
        persistScope({
          customer_id: d.customer.customer_id,
          legal_entity_id: primary?.legal_entity_id,
        });
      }
      setDash(d);
      setScopeReady(true);
    } catch (err) {
      console.error("dashboard bootstrap failed", err);
      clearToken();
      router.replace("/app/sign-in");
    }
  }, [router]);

  useEffect(() => {
    if (!readToken()) {
      router.replace("/app/sign-in");
      return;
    }
    setMe(readMe());
    setImpersonation(readImpersonation());
    // Always wait for bootstrap before unblocking children. A stale
    // scope from an older session can be missing legal_entity_id,
    // and child pages fire entity-scoped requests on mount - they
    // need the freshly-resolved scope from /v1/dashboard.
    void bootstrap();
  }, [bootstrap, router]);

  function signOut() {
    clearToken();
    router.replace("/app/sign-in");
  }

  if (!scopeReady) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-white dark:bg-zinc-950">
        <p className="font-mono text-xs text-zinc-500">loading…</p>
      </div>
    );
  }

  const displayName = me?.first_name || me?.email?.split("@")[0] || "you";

  return (
    <div className="grid min-h-screen grid-cols-[240px_1fr] bg-zinc-50 text-zinc-950 dark:bg-zinc-950 dark:text-zinc-50">
      <aside className="sticky top-0 flex h-screen flex-col border-r border-zinc-200 bg-white px-4 py-5 dark:border-zinc-900 dark:bg-zinc-950">
        <Link
          href="/app/dashboard"
          className="px-2 font-mono text-sm tracking-tight"
        >
          <span className="font-semibold">brexit</span>
          <span className="text-zinc-400">/app</span>
        </Link>

        <div className="mt-2 rounded-md border border-amber-300/50 bg-amber-50 px-3 py-2 dark:border-amber-700/40 dark:bg-amber-950/20">
          <p className="font-mono text-[10px] uppercase tracking-wider text-amber-800 dark:text-amber-300">
            prototype
          </p>
          <p className="mt-0.5 font-mono text-[10px] leading-tight text-amber-900/80 dark:text-amber-200/70">
            architectural mock. no real money. seeded data only.
          </p>
        </div>

        <div className="mt-3 rounded-md border border-zinc-200 bg-zinc-50 px-3 py-2 dark:border-zinc-900 dark:bg-zinc-900/50">
          <p className="truncate font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            customer
          </p>
          <p className="mt-0.5 truncate text-sm font-medium tracking-tight">
            {dash?.customer?.legal_name ?? "-"}
          </p>
          {dash?.customer?.lifecycle_stage && (
            <p className="mt-0.5 truncate font-mono text-[10px] uppercase text-zinc-400">
              {dash.customer.lifecycle_stage}
            </p>
          )}
        </div>

        <nav className="mt-6 flex flex-1 flex-col gap-px">
          <NavGroup
            label="overview"
            items={NAV.filter((n) => n.group === "primary")}
            pathname={pathname ?? ""}
            dash={dash}
          />
          <div className="mt-4" />
          <NavGroup
            label="tools"
            items={NAV.filter((n) => n.group === "secondary")}
            pathname={pathname ?? ""}
            dash={dash}
          />
        </nav>

        <div className="mt-auto border-t border-zinc-200 pt-3 dark:border-zinc-900">
          <div className="min-w-0 px-2">
            <p className="truncate text-sm">{displayName}</p>
            <p className="truncate font-mono text-[10px] text-zinc-500">
              {me?.email}
            </p>
          </div>
          <button
            type="button"
            onClick={signOut}
            className="mt-2 w-full rounded-md border border-zinc-200 px-2 py-1.5 text-left font-mono text-[10px] uppercase tracking-wider text-zinc-600 hover:bg-zinc-100 hover:text-zinc-950 dark:border-zinc-800 dark:text-zinc-400 dark:hover:bg-zinc-900 dark:hover:text-zinc-50"
          >
            sign out
          </button>
        </div>
      </aside>

      <main className="min-h-screen bg-white px-8 py-8 dark:bg-zinc-950">
        {impersonation && (
          <ImpersonationBanner
            state={impersonation}
            onCleared={() => setImpersonation(null)}
          />
        )}
        {children}
      </main>
    </div>
  );
}

function ImpersonationBanner({
  state,
  onCleared,
}: {
  state: ImpersonationState;
  onCleared: () => void;
}) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function stop() {
    setBusy(true);
    setError(null);
    try {
      // Token is operator-owned so the same bearer can revoke itself.
      await apiFetch(`/v1/admin/impersonate/${state.token_id}`, {
        method: "DELETE",
      });
    } catch (err) {
      // Revocation failed (already revoked, network, etc.) - we still
      // clear the local session so the operator stops acting as the
      // customer. The audit log already has the start event.
      console.warn("impersonation stop failed (clearing anyway)", err);
    } finally {
      clearToken();
      onCleared();
      const back = state.sudo_return_url ?? sudoOrigin();
      if (back) {
        window.location.replace(back);
        return;
      }
      router.replace("/app/sign-in");
      setBusy(false);
    }
    setError(null);
  }

  return (
    <div className="sticky top-0 z-30 -mx-8 mb-6 flex flex-wrap items-center justify-between gap-3 border-b border-amber-500/40 bg-amber-100/95 px-8 py-2 font-mono text-xs text-amber-900 backdrop-blur dark:border-amber-700/50 dark:bg-amber-950/80 dark:text-amber-200">
      <div className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1">
        <span className="rounded-sm bg-amber-900/90 px-1.5 py-0.5 text-[10px] uppercase tracking-wider text-amber-50 dark:bg-amber-200 dark:text-amber-950">
          impersonating
        </span>
        <span className="truncate">
          operator <span className="font-semibold">{state.operator_email}</span>{" "}
          is viewing{" "}
          <span className="font-semibold">
            {state.customer_name ?? state.customer_id}
          </span>
          {state.label && (
            <>
              {" "}
              <span className="text-amber-700 dark:text-amber-300/80">
                ({state.label})
              </span>
            </>
          )}
        </span>
        {error && (
          <span className="text-red-700 dark:text-red-300">{error}</span>
        )}
      </div>
      <button
        type="button"
        onClick={stop}
        disabled={busy}
        className="shrink-0 rounded-md border border-amber-700/60 px-2.5 py-1 text-[10px] uppercase tracking-wider hover:bg-amber-200/60 disabled:opacity-50 dark:border-amber-300/40 dark:hover:bg-amber-900/60"
      >
        {busy ? "stopping…" : "stop & return to sudo"}
      </button>
    </div>
  );
}

function sudoOrigin(): string | null {
  if (typeof process !== "undefined") {
    const u = process.env.NEXT_PUBLIC_SUDO_URL;
    if (u) return u;
  }
  return null;
}

function NavGroup({
  label,
  items,
  pathname,
  dash,
}: {
  label: string;
  items: NavItem[];
  pathname: string;
  dash: DashboardResponse | null;
}) {
  return (
    <>
      <p className="px-2 pb-1 font-mono text-[10px] uppercase tracking-wider text-zinc-400">
        {label}
      </p>
      {items.map((item) => {
        const active =
          pathname === item.href || pathname.startsWith(item.href + "/");
        const badge = item.badge?.(dash);
        return (
          <Link
            key={item.href}
            href={item.href}
            className={cn(
              "flex items-center justify-between rounded-md px-2 py-1.5 font-mono text-xs transition-colors",
              active
                ? "bg-zinc-100 text-zinc-950 dark:bg-zinc-900 dark:text-zinc-50"
                : "text-zinc-600 hover:bg-zinc-100 hover:text-zinc-950 dark:text-zinc-400 dark:hover:bg-zinc-900 dark:hover:text-zinc-50",
            )}
          >
            <span>{item.label}</span>
            {badge !== undefined && badge > 0 && (
              <span className="rounded-full bg-zinc-900 px-1.5 py-0.5 text-[10px] tabular-nums text-zinc-50 dark:bg-zinc-50 dark:text-zinc-950">
                {badge}
              </span>
            )}
          </Link>
        );
      })}
    </>
  );
}
