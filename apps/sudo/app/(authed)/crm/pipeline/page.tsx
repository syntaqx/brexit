"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface CustomerRow {
  id: string;
  legal_name: string;
  primary_domain?: string;
  lifecycle_stage: string;
  health_score?: number | null;
  open_cases: number;
}

interface ListResponse {
  customers: CustomerRow[];
}

const STAGES = [
  { key: "prospect", label: "prospect" },
  { key: "trial", label: "trial" },
  { key: "active", label: "active" },
  { key: "at_risk", label: "at risk" },
  { key: "churned", label: "churned" },
];

export default function PipelinePage() {
  const [rows, setRows] = useState<CustomerRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    apiFetch<ListResponse>(`/v1/admin/customers?limit=500`)
      .then((r) => !cancelled && (setRows(r.customers), setLoading(false)))
      .catch((err) => {
        if (cancelled) return;
        setError(err?.message ?? "failed to load");
        setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const byStage = STAGES.map((s) => ({
    ...s,
    items: rows.filter((r) => r.lifecycle_stage === s.key),
  }));

  return (
    <div className="space-y-6">
      <header>
        <p className="text-[10px] uppercase tracking-wider text-zinc-500">
          / crm / pipeline
        </p>
        <h1 className="text-xl font-semibold text-zinc-100">pipeline</h1>
        <p className="mt-1 text-xs text-zinc-500">
          customers grouped by lifecycle stage. drag-and-drop transitions wired
          up but disabled in the prototype.
        </p>
      </header>

      <PrototypeNote tone="placeholder">
        kanban renders real lifecycle_stage values from the customers table.
        stage transitions, deal-size weighting, activity rollups, and the rest
        of the CRM (contacts/activities/campaigns) are
        schema-backed but unbuilt here.
      </PrototypeNote>

      {loading && <p className="text-xs text-zinc-500">loading…</p>}
      {error && <p className="text-xs text-red-400">{error}</p>}

      {!loading && !error && (
        <div className="grid gap-3 lg:grid-cols-5">
          {byStage.map((col) => (
            <div
              key={col.key}
              className="rounded border border-zinc-900 bg-black/40"
            >
              <div className="flex items-center justify-between border-b border-zinc-900 px-3 py-2">
                <p className="text-[10px] uppercase tracking-wider text-zinc-400">
                  {col.label}
                </p>
                <span className="text-[10px] tabular-nums text-zinc-500">
                  {col.items.length}
                </span>
              </div>
              <div className="space-y-1 p-2">
                {col.items.length === 0 && (
                  <p className="px-1 py-2 text-[10px] text-zinc-600">empty</p>
                )}
                {col.items.map((c) => (
                  <Link
                    key={c.id}
                    href={`/customers/${c.id}`}
                    className="block rounded border border-zinc-900 bg-zinc-950/60 px-2 py-1.5 hover:border-zinc-700 hover:bg-zinc-900/60"
                  >
                    <p className="truncate text-xs text-zinc-100">
                      {c.legal_name}
                    </p>
                    <p className="truncate text-[10px] text-zinc-500">
                      {c.primary_domain ?? c.id}
                    </p>
                    <div className="mt-1 flex items-center justify-between">
                      <HealthDot score={c.health_score} />
                      {c.open_cases > 0 && (
                        <span className="text-[10px] text-amber-300">
                          {c.open_cases} case{c.open_cases === 1 ? "" : "s"}
                        </span>
                      )}
                    </div>
                  </Link>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function HealthDot({ score }: { score?: number | null }) {
  if (score === null || score === undefined) {
    return <span className="text-[10px] text-zinc-600">-</span>;
  }
  const color =
    score >= 80
      ? "bg-emerald-500"
      : score >= 60
        ? "bg-zinc-400"
        : score >= 40
          ? "bg-amber-400"
          : "bg-red-500";
  return (
    <span className="flex items-center gap-1 text-[10px] tabular-nums text-zinc-500">
      <span className={cn("h-1.5 w-1.5 rounded-full", color)} />
      {score}
    </span>
  );
}
