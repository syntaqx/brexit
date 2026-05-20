"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useState } from "react";

import {
  apiFetch,
  clearToken,
  listActiveImpersonations,
  onImpersonationChange,
  readToken,
  stopImpersonation,
  type ActiveImpersonation,
} from "@/lib/api";
import { cn } from "@/lib/ui";
import { ROLE_LABELS, visibleNav, type OperatorRole } from "@/lib/permissions";
import { OperatorProvider, type OperatorIdentity } from "@/lib/role-context";

interface Me {
  kind: "user" | "operator";
  operator_id?: string;
  user_id?: string;
  email: string;
  operator_roles?: string[];
}

interface MeSummary {
  pending_applications?: number;
  pending_approvals?: number;
  untriaged_declines?: number;
  open_cases?: number;
  unread_notifications?: number;
}

export default function SudoAuthedLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  const router = useRouter();
  const pathname = usePathname();
  const [me, setMe] = useState<Me | null>(null);
  const [summary, setSummary] = useState<MeSummary | null>(null);
  const [ready, setReady] = useState(false);

  const refresh = useCallback(async () => {
    try {
      const [m, s] = await Promise.all([
        apiFetch<Me>("/v1/me"),
        apiFetch<MeSummary>("/v1/me/summary"),
      ]);
      if (m.kind !== "operator") {
        clearToken();
        router.replace("/sign-in");
        return;
      }
      setMe(m);
      setSummary(s);
    } catch (err) {
      console.error("sudo /me failed", err);
      clearToken();
      router.replace("/sign-in");
    }
  }, [router]);

  useEffect(() => {
    if (!readToken()) {
      router.replace("/sign-in");
      return;
    }
    setReady(true);
    void refresh();
  }, [refresh, router]);

  const roles = useMemo<OperatorRole[]>(
    () => (me?.operator_roles ?? []) as OperatorRole[],
    [me?.operator_roles],
  );
  const nav = useMemo(() => visibleNav(roles), [roles]);
  const identity = useMemo<OperatorIdentity | null>(
    () =>
      me
        ? {
            operatorID: me.operator_id ?? "",
            email: me.email,
            roles,
          }
        : null,
    [me, roles],
  );

  function signOut() {
    clearToken();
    router.replace("/sign-in");
  }

  if (!ready) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-zinc-950 font-mono text-xs text-zinc-500">
        loading…
      </div>
    );
  }

  // Quoting the operator's actual access in a single line so it's
  // obvious which surfaces are gated for them. Empty role list →
  // viewer-equivalent (read-only across the surfaces the API allows).
  const roleSummary = roles.length
    ? roles.map((r) => ROLE_LABELS[r] ?? r).join(" · ")
    : "read-only";

  return (
    <div className="grid min-h-screen grid-cols-[240px_1fr] bg-zinc-950 font-mono text-zinc-200">
      <aside className="sticky top-0 flex h-screen flex-col border-r border-zinc-900 bg-black/40 px-3 py-4">
        <Link
          href="/"
          className="flex items-baseline gap-1 px-2 text-xs uppercase tracking-wider"
        >
          <span className="text-zinc-100">$</span>
          <span className="font-semibold text-zinc-100">sudo</span>
          <span className="text-zinc-500">@brexit</span>
        </Link>

        <div className="mt-2 rounded border border-amber-700/40 bg-amber-950/20 px-2 py-1.5">
          <p className="text-[9px] uppercase tracking-wider text-amber-300">
            prototype
          </p>
          <p className="mt-0.5 text-[10px] leading-tight text-amber-200/70">
            in production this surface would sit behind cloudflare access +
            google workspace sso. here it is open.
          </p>
        </div>

        <div className="mt-2 rounded border border-zinc-900 bg-zinc-900/50 px-2 py-1.5">
          <p className="text-[9px] uppercase tracking-wider text-zinc-500">
            role
          </p>
          <p className="text-[11px] uppercase tracking-wider text-zinc-200">
            {roleSummary}
          </p>
        </div>

        <ActiveImpersonations />

        <nav className="mt-5 flex flex-1 flex-col gap-px overflow-y-auto pr-1">
          {nav.map((group) => (
            <div key={group.label} className="mb-3">
              <p className="px-2 pb-1 text-[10px] uppercase tracking-wider text-zinc-600">
                {group.label}
              </p>
              {group.items.map((item) => {
                const active =
                  pathname === item.href ||
                  (item.href !== "/" &&
                    (pathname ?? "").startsWith(item.href + "/"));
                const badgeKey = item.badge;
                const badge = badgeKey
                  ? ((summary?.[badgeKey] as number | undefined) ?? undefined)
                  : undefined;
                return (
                  <Link
                    key={item.href}
                    href={item.href}
                    className={cn(
                      "flex items-center justify-between rounded px-2 py-1.5 text-[11px] transition-colors",
                      active
                        ? "bg-zinc-900 text-zinc-100"
                        : "text-zinc-500 hover:bg-zinc-900/60 hover:text-zinc-200",
                    )}
                  >
                    <span>{item.label}</span>
                    {badge !== undefined && badge > 0 && (
                      <span className="rounded-full bg-amber-400/90 px-1.5 py-0 text-[10px] tabular-nums text-zinc-950">
                        {badge}
                      </span>
                    )}
                  </Link>
                );
              })}
            </div>
          ))}
        </nav>

        <div className="mt-auto border-t border-zinc-900 pt-3">
          <div className="px-2 text-[10px] text-zinc-500">{me?.email}</div>
          <button
            type="button"
            onClick={signOut}
            className="mt-2 w-full rounded border border-zinc-900 px-2 py-1 text-left text-[10px] uppercase tracking-wider text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
          >
            $ exit
          </button>
        </div>
      </aside>

      <main className="min-h-screen px-6 py-6">
        <OperatorProvider value={identity}>{children}</OperatorProvider>
      </main>
    </div>
  );
}

function ActiveImpersonations() {
  const [items, setItems] = useState<ActiveImpersonation[]>([]);
  const [busy, setBusy] = useState<string | null>(null);

  useEffect(() => {
    setItems(listActiveImpersonations());
    return onImpersonationChange(() => setItems(listActiveImpersonations()));
  }, []);

  if (items.length === 0) return null;

  async function revoke(tokenID: string) {
    setBusy(tokenID);
    try {
      await stopImpersonation(tokenID);
    } catch (err) {
      console.warn("impersonation revoke failed", err);
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="mt-2 rounded border border-amber-700/40 bg-amber-950/20 px-2 py-1.5">
      <p className="text-[9px] uppercase tracking-wider text-amber-300">
        active impersonations
      </p>
      <ul className="mt-1 space-y-1">
        {items.map((e) => (
          <li
            key={e.token_id}
            className="flex items-center justify-between gap-2"
          >
            <span className="min-w-0 truncate text-[10px] text-amber-100">
              {e.customer_name ?? e.customer_id}
              {e.label && (
                <span className="text-amber-300/80"> · {e.label}</span>
              )}
            </span>
            <button
              type="button"
              onClick={() => revoke(e.token_id)}
              disabled={busy === e.token_id}
              className="shrink-0 rounded border border-amber-700/60 px-1.5 py-0.5 text-[9px] uppercase tracking-wider text-amber-200 hover:bg-amber-900/60 disabled:opacity-50"
            >
              {busy === e.token_id ? "…" : "revoke"}
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}
