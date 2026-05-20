"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn } from "@/lib/ui";

interface CustomerRow {
  id: string;
  legal_name: string;
  primary_domain?: string;
  lifecycle_stage: string;
  health_score?: number | null;
  entity_count: number;
  user_count: number;
  open_cases: number;
  created_at?: string;
}

interface ListResponse {
  customers: CustomerRow[];
  total: number;
}

const STAGES = [
  "",
  "prospect",
  "trial",
  "active",
  "at_risk",
  "churned",
] as const;

export default function CustomersPage() {
  const [rows, setRows] = useState<CustomerRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [q, setQ] = useState("");
  const [stage, setStage] = useState<string>("");

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);

    const params = new URLSearchParams({ limit: "200" });
    if (q.trim()) params.set("q", q.trim());
    if (stage) params.set("stage", stage);

    apiFetch<ListResponse>(`/v1/admin/customers?${params.toString()}`)
      .then((res) => {
        if (cancelled) return;
        setRows(res.customers);
        setLoading(false);
      })
      .catch((err) => {
        if (cancelled) return;
        setError(err?.message ?? "failed to load customers");
        setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [q, stage]);

  const stats = useMemo(() => {
    const total = rows.length;
    const open = rows.reduce((acc, r) => acc + r.open_cases, 0);
    const byStage = rows.reduce<Record<string, number>>((acc, r) => {
      acc[r.lifecycle_stage] = (acc[r.lifecycle_stage] ?? 0) + 1;
      return acc;
    }, {});
    return { total, open, byStage };
  }, [rows]);

  return (
    <div className="space-y-6">
      <header className="space-y-1">
        <p className="text-[10px] uppercase tracking-wider text-zinc-500">
          / customers
        </p>
        <h1 className="text-xl font-semibold text-zinc-100">customers</h1>
        <p className="text-xs text-zinc-500">
          all customer accounts. click any row to open the profile bridge.
        </p>
      </header>

      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        <Stat label="total" value={stats.total} />
        <Stat label="open cases" value={stats.open} />
        <Stat label="active" value={stats.byStage["active"] ?? 0} />
        <Stat label="at risk" value={stats.byStage["at_risk"] ?? 0} />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <input
          type="text"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="filter by name or domain"
          className="w-64 rounded border border-zinc-800 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-100 placeholder-zinc-600 focus:border-zinc-600 focus:outline-none"
        />
        <select
          value={stage}
          onChange={(e) => setStage(e.target.value)}
          className="rounded border border-zinc-800 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-100 focus:border-zinc-600 focus:outline-none"
        >
          {STAGES.map((s) => (
            <option key={s} value={s}>
              {s ? `stage: ${s}` : "all stages"}
            </option>
          ))}
        </select>
        {(q || stage) && (
          <button
            type="button"
            onClick={() => {
              setQ("");
              setStage("");
            }}
            className="rounded border border-zinc-800 px-2 py-1.5 text-[10px] uppercase tracking-wider text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
          >
            clear
          </button>
        )}
        <span className="ml-auto text-[10px] uppercase tracking-wider text-zinc-600">
          {rows.length} shown
        </span>
      </div>

      <div className="overflow-hidden rounded border border-zinc-900">
        <table className="w-full text-xs">
          <thead className="bg-zinc-950/80 text-[10px] uppercase tracking-wider text-zinc-500">
            <tr>
              <Th>customer</Th>
              <Th>stage</Th>
              <Th className="text-right">health</Th>
              <Th className="text-right">entities</Th>
              <Th className="text-right">users</Th>
              <Th className="text-right">open cases</Th>
              <Th className="text-right">since</Th>
            </tr>
          </thead>
          <tbody>
            {loading && (
              <tr>
                <td colSpan={7} className="px-3 py-6 text-center text-zinc-500">
                  loading…
                </td>
              </tr>
            )}
            {error && !loading && (
              <tr>
                <td colSpan={7} className="px-3 py-6 text-center text-red-400">
                  {error}
                </td>
              </tr>
            )}
            {!loading && !error && rows.length === 0 && (
              <tr>
                <td colSpan={7} className="px-3 py-6 text-center text-zinc-500">
                  no customers match.
                </td>
              </tr>
            )}
            {!loading &&
              rows.map((row) => (
                <tr
                  key={row.id}
                  className="border-t border-zinc-900 hover:bg-zinc-900/40"
                >
                  <Td>
                    <Link
                      href={`/customers/${row.id}`}
                      className="block leading-tight"
                    >
                      <span className="font-medium text-zinc-100">
                        {row.legal_name}
                      </span>
                      {row.primary_domain && (
                        <span className="block text-[10px] text-zinc-500">
                          {row.primary_domain}
                        </span>
                      )}
                    </Link>
                  </Td>
                  <Td>
                    <StagePill stage={row.lifecycle_stage} />
                  </Td>
                  <Td className="text-right tabular-nums">
                    <HealthScore score={row.health_score} />
                  </Td>
                  <Td className="text-right tabular-nums text-zinc-400">
                    {row.entity_count}
                  </Td>
                  <Td className="text-right tabular-nums text-zinc-400">
                    {row.user_count}
                  </Td>
                  <Td className="text-right tabular-nums">
                    {row.open_cases > 0 ? (
                      <span className="text-amber-300">{row.open_cases}</span>
                    ) : (
                      <span className="text-zinc-600">0</span>
                    )}
                  </Td>
                  <Td className="text-right text-[10px] text-zinc-500">
                    {row.created_at?.slice(0, 10) ?? "-"}
                  </Td>
                </tr>
              ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: number }) {
  return (
    <div className="rounded border border-zinc-900 bg-black/40 px-3 py-2">
      <p className="text-[10px] uppercase tracking-wider text-zinc-500">
        {label}
      </p>
      <p className="font-mono text-lg tabular-nums text-zinc-100">{value}</p>
    </div>
  );
}

function Th({
  children,
  className,
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <th className={cn("px-3 py-2 text-left font-normal", className)}>
      {children}
    </th>
  );
}

function Td({
  children,
  className,
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return <td className={cn("px-3 py-2 align-top", className)}>{children}</td>;
}

function StagePill({ stage }: { stage: string }) {
  const palette: Record<string, string> = {
    active: "border-emerald-700/40 bg-emerald-950/40 text-emerald-300",
    trial: "border-sky-700/40 bg-sky-950/40 text-sky-300",
    prospect: "border-zinc-700 bg-zinc-900 text-zinc-300",
    at_risk: "border-amber-700/40 bg-amber-950/40 text-amber-300",
    churned: "border-red-800/40 bg-red-950/40 text-red-300",
  };
  return (
    <span
      className={cn(
        "inline-block rounded border px-1.5 py-0.5 text-[10px] uppercase tracking-wider",
        palette[stage] ?? "border-zinc-700 bg-zinc-900 text-zinc-300",
      )}
    >
      {stage}
    </span>
  );
}

function HealthScore({ score }: { score?: number | null }) {
  if (score === null || score === undefined) {
    return <span className="text-zinc-600">-</span>;
  }
  const color =
    score >= 80
      ? "text-emerald-300"
      : score >= 60
        ? "text-zinc-200"
        : score >= 40
          ? "text-amber-300"
          : "text-red-400";
  return <span className={cn("tabular-nums", color)}>{score}</span>;
}
