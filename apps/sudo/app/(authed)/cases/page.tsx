"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtRelative } from "@/lib/ui";

interface CaseItem {
  id: string;
  customer_id: string;
  subject: string;
  status: "open" | "pending" | "resolved" | "closed" | string;
  priority: "low" | "normal" | "high" | "urgent" | string;
  category: string;
  assigned_to?: string;
  sla_first_response_at?: string;
  sla_resolved_at?: string;
  created_at: string;
  updated_at: string;
}

const STATUS_TONE: Record<string, string> = {
  open: "text-amber-300",
  pending: "text-sky-300",
  resolved: "text-emerald-300",
  closed: "text-zinc-500",
};

const PRIORITY_TONE: Record<string, string> = {
  urgent: "text-red-400",
  high: "text-amber-400",
  normal: "text-zinc-400",
  low: "text-zinc-600",
};

export default function CasesPage() {
  const [items, setItems] = useState<CaseItem[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState<string>("open");

  useEffect(() => {
    const q = new URLSearchParams();
    if (status) q.set("status", status);
    q.set("limit", "100");
    apiFetch<{ cases: CaseItem[] }>(`/v1/cases?${q}`)
      .then((r) => setItems(r.cases))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, [status]);

  if (error) return <p className="text-xs text-red-400">{error}</p>;

  const now = Date.now();

  return (
    <div className="max-w-6xl">
      <header>
        <p className="text-[10px] uppercase tracking-wider text-zinc-500">
          $ /ops/cases
        </p>
        <h1 className="mt-1 text-xl text-zinc-100">cases</h1>
      </header>

      <div className="mt-4 flex gap-1 text-[10px]">
        {["", "open", "pending", "resolved", "closed"].map((s) => (
          <button
            key={s || "all"}
            type="button"
            onClick={() => setStatus(s)}
            className={cn(
              "rounded px-2 py-1 uppercase",
              status === s
                ? "bg-zinc-100 text-zinc-950"
                : "border border-zinc-900 text-zinc-500 hover:bg-zinc-900",
            )}
          >
            {s || "all"}
          </button>
        ))}
      </div>

      <ul className="mt-4 divide-y divide-zinc-900 overflow-hidden rounded border border-zinc-900">
        {items === null && (
          <li className="p-6 text-center text-xs text-zinc-500">loading…</li>
        )}
        {items && items.length === 0 && (
          <li className="p-6 text-center text-xs text-zinc-500">no cases.</li>
        )}
        {items?.map((c) => {
          const overdue =
            c.sla_first_response_at &&
            !c.sla_resolved_at &&
            Date.parse(c.sla_first_response_at) < now;
          return (
            <li
              key={c.id}
              className={cn(
                "text-[12px] hover:bg-zinc-900/40",
                overdue && "bg-red-950/20",
              )}
            >
              <Link href={`/cases/${c.id}`} className="block px-3 py-3">
                <div className="flex items-baseline justify-between gap-3">
                  <div className="min-w-0">
                    <p className="text-zinc-100">{c.subject}</p>
                    <p className="mt-0.5 text-[10px] text-zinc-500">
                      {c.id} · cust {c.customer_id} · {c.category}
                    </p>
                  </div>
                  <div className="flex shrink-0 items-baseline gap-3 text-[10px] uppercase tracking-wider">
                    <span
                      className={PRIORITY_TONE[c.priority] ?? "text-zinc-400"}
                    >
                      {c.priority}
                    </span>
                    <span className={STATUS_TONE[c.status] ?? "text-zinc-400"}>
                      {c.status}
                    </span>
                    <span className="text-zinc-500">
                      {fmtRelative(c.updated_at)}
                    </span>
                  </div>
                </div>
                {c.sla_first_response_at && !c.sla_resolved_at && (
                  <p
                    className={cn(
                      "mt-1 text-[10px]",
                      overdue ? "text-red-300" : "text-zinc-500",
                    )}
                  >
                    first-response sla {overdue ? "overdue since" : "due"}{" "}
                    {fmtRelative(c.sla_first_response_at)}
                  </p>
                )}
              </Link>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
