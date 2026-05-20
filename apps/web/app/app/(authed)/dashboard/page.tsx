"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtMinor, fmtRelative } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface Entity {
  legal_entity_id: string;
  legal_name: string;
  dba?: string;
  country: string;
  is_primary: boolean;
  card_count: number;
  posted_minor: number;
  hold_minor: number;
  currency: string;
}

interface RecentItem {
  kind: string;
  id: string;
  legal_entity_id: string;
  occurred_at: string;
  amount_minor: number;
  currency: string;
  counterparty: string;
  status: string;
  type: string;
  memo: string;
  external_ref: string;
}

interface DashboardResponse {
  customer: {
    customer_id: string;
    legal_name: string;
    lifecycle_stage: string;
    entities: Entity[];
  };
  pending_approvals: number;
  unread_notifications: number;
  open_cases: number;
  recent: RecentItem[];
}

export default function DashboardPage() {
  const [data, setData] = useState<DashboardResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    apiFetch<DashboardResponse>("/v1/dashboard")
      .then(setData)
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);

  if (error) {
    return <p className="font-mono text-xs text-red-600">{error}</p>;
  }
  if (!data) {
    return <p className="font-mono text-xs text-zinc-500">loading…</p>;
  }

  const totalPosted = data.customer.entities.reduce(
    (acc, e) => acc + (e.posted_minor || 0),
    0,
  );
  const totalHolds = data.customer.entities.reduce(
    (acc, e) => acc + (e.hold_minor || 0),
    0,
  );
  const totalCards = data.customer.entities.reduce(
    (acc, e) => acc + (e.card_count || 0),
    0,
  );
  const headerCurrency = data.customer.entities[0]?.currency ?? "USD";

  return (
    <div className="mx-auto max-w-6xl">
      <header className="flex items-baseline justify-between">
        <div>
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            overview
          </p>
          <h1 className="mt-1 text-2xl font-medium tracking-tight">
            {data.customer.legal_name}
          </h1>
          <p className="mt-0.5 font-mono text-[11px] text-zinc-500">
            {data.customer.customer_id}
          </p>
        </div>
      </header>

      <PrototypeNote tone="partial" className="mt-4">
        the dashboard renders real ledger balances and recent activity from the
        same backend the docs describe. metric cards, entity rollups, and deeper
        analytics (cash flow, burn, runway) are intentionally not wired - the
        data is there, the screens are not.
      </PrototypeNote>

      <section className="mt-6 grid grid-cols-4 gap-3">
        <Metric label="posted" value={fmtMinor(totalPosted, headerCurrency)} />
        <Metric label="holds" value={fmtMinor(totalHolds, headerCurrency)} />
        <Metric label="cards" value={String(totalCards)} />
        <Metric
          label="open items"
          value={String(
            data.pending_approvals +
              data.unread_notifications +
              data.open_cases,
          )}
          subValue={`${data.pending_approvals} approvals · ${data.unread_notifications} notifs · ${data.open_cases} cases`}
        />
      </section>

      <section className="mt-8 grid grid-cols-3 gap-6">
        <div className="col-span-2">
          <SectionLabel>recent activity</SectionLabel>
          <ul className="mt-3 divide-y divide-zinc-100 rounded-lg border border-zinc-200 dark:divide-zinc-900 dark:border-zinc-900">
            {data.recent.length === 0 ? (
              <li className="px-4 py-6 text-center font-mono text-xs text-zinc-500">
                no recent activity yet
              </li>
            ) : (
              data.recent.slice(0, 12).map((r) => (
                <li
                  key={`${r.kind}:${r.id}`}
                  className="flex items-center justify-between px-4 py-2.5"
                >
                  <div className="min-w-0">
                    <p className="truncate text-sm">
                      {r.counterparty || r.memo || r.type || r.kind}
                    </p>
                    <p className="mt-0.5 font-mono text-[10px] uppercase text-zinc-500">
                      {r.kind} · {r.status} · {fmtRelative(r.occurred_at)}
                    </p>
                  </div>
                  <span
                    className={cn(
                      "shrink-0 font-mono text-xs tabular-nums",
                      r.amount_minor < 0 && "text-zinc-500",
                    )}
                  >
                    {fmtMinor(r.amount_minor, r.currency)}
                  </span>
                </li>
              ))
            )}
          </ul>
        </div>

        <div>
          <SectionLabel>legal entities</SectionLabel>
          <ul className="mt-3 flex flex-col gap-3">
            {data.customer.entities.map((e) => (
              <li
                key={e.legal_entity_id}
                className="rounded-lg border border-zinc-200 p-3 dark:border-zinc-900"
              >
                <div className="flex items-baseline justify-between gap-2">
                  <span className="truncate text-sm font-medium tracking-tight">
                    {e.dba || e.legal_name}
                  </span>
                  <span className="shrink-0 font-mono text-[10px] uppercase text-zinc-500">
                    {e.country}
                  </span>
                </div>
                {e.is_primary && (
                  <p className="mt-0.5 font-mono text-[10px] uppercase text-zinc-400">
                    primary
                  </p>
                )}
                <dl className="mt-3 grid grid-cols-3 gap-1 font-mono text-[10px]">
                  <Stat label="cards" value={String(e.card_count)} />
                  <Stat
                    label="posted"
                    value={fmtMinor(e.posted_minor, e.currency)}
                  />
                  <Stat
                    label="holds"
                    value={fmtMinor(e.hold_minor, e.currency)}
                  />
                </dl>
              </li>
            ))}
          </ul>
        </div>
      </section>
    </div>
  );
}

function Metric({
  label,
  value,
  subValue,
}: {
  label: string;
  value: string;
  subValue?: string;
}) {
  return (
    <div className="rounded-lg border border-zinc-200 bg-white p-4 dark:border-zinc-900 dark:bg-zinc-950">
      <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
        {label}
      </p>
      <p className="mt-1 font-mono text-xl tabular-nums">{value}</p>
      {subValue && (
        <p className="mt-1 font-mono text-[10px] text-zinc-500">{subValue}</p>
      )}
    </div>
  );
}

function SectionLabel({ children }: { children: React.ReactNode }) {
  return (
    <h2 className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
      {children}
    </h2>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="uppercase text-zinc-400">{label}</dt>
      <dd className="mt-0.5 truncate tabular-nums">{value}</dd>
    </div>
  );
}
