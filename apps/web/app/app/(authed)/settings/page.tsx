"use client";

import { useEffect, useState } from "react";

import { apiFetch, readMe, type CachedPrincipal } from "@/lib/api";

interface DashboardCustomer {
  customer_id: string;
  legal_name: string;
  lifecycle_stage: string;
}

interface DashboardResponse {
  customer: DashboardCustomer;
}

export default function SettingsPage() {
  const [me, setMe] = useState<CachedPrincipal | null>(null);
  const [customer, setCustomer] = useState<DashboardCustomer | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setMe(readMe());
    apiFetch<DashboardResponse>("/v1/dashboard")
      .then((r) => setCustomer(r.customer))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);

  if (error) return <p className="font-mono text-xs text-red-600">{error}</p>;

  const rows: Array<[string, string | undefined]> = [
    ["email", me?.email],
    [
      "name",
      [me?.first_name, me?.last_name].filter(Boolean).join(" ") || undefined,
    ],
    ["user id", me?.user_id],
    ["customer", customer?.legal_name],
    ["customer id", customer?.customer_id],
    ["lifecycle stage", customer?.lifecycle_stage],
  ];

  return (
    <div className="mx-auto max-w-3xl">
      <header>
        <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
          account
        </p>
        <h1 className="mt-1 text-2xl font-medium tracking-tight">settings</h1>
        <p className="mt-1 font-mono text-[11px] text-zinc-500">
          read-only in the prototype. invitations, sso, per-entity roles, api
          tokens, and notification preferences are all backed by real ports -
          the ui surface for them lives in a later cut.
        </p>
      </header>

      <dl className="mt-6 divide-y divide-zinc-100 rounded-lg border border-zinc-200 dark:divide-zinc-900 dark:border-zinc-900">
        {rows.map(([k, v]) => (
          <div
            key={k}
            className="flex items-baseline justify-between gap-4 px-4 py-3"
          >
            <dt className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
              {k}
            </dt>
            <dd className="truncate text-right font-mono text-xs">
              {v ?? "-"}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  );
}
