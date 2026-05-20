"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn } from "@/lib/ui";

interface QueueSummary {
  pending_applications: number;
  pending_approvals: number;
  untriaged_declines: number;
  open_cases: number;
  overdue_cases: number;
}

const TILES: Array<{
  key: keyof QueueSummary;
  href: string;
  label: string;
  hint: string;
  tone: "neutral" | "warn" | "alert";
}> = [
  {
    key: "pending_applications",
    href: "/applications",
    label: "applications waiting",
    hint: "kyc / kyb / underwriting pipeline",
    tone: "neutral",
  },
  {
    key: "untriaged_declines",
    href: "/fraud",
    label: "untriaged declines",
    hint: "auth_decisions WHERE review_state IS NULL",
    tone: "warn",
  },
  {
    key: "pending_approvals",
    href: "/customers",
    label: "pending approvals",
    hint: "policy-triggered · scoped per customer",
    tone: "neutral",
  },
  {
    key: "open_cases",
    href: "/cases",
    label: "open cases",
    hint: "support + ops queue",
    tone: "neutral",
  },
  {
    key: "overdue_cases",
    href: "/cases",
    label: "overdue cases",
    hint: "sla_first_response_at in the past",
    tone: "alert",
  },
];

export default function OpsDashboard() {
  const [data, setData] = useState<QueueSummary | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    apiFetch<QueueSummary>("/v1/admin/queues/summary")
      .then(setData)
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);

  if (error) return <p className="text-xs text-red-400">{error}</p>;

  return (
    <div className="max-w-5xl">
      <header className="flex items-baseline justify-between">
        <div>
          <p className="text-[10px] uppercase tracking-wider text-zinc-500">
            $ /ops
          </p>
          <h1 className="mt-1 text-xl text-zinc-100">queue depths</h1>
        </div>
        <p className="text-[10px] text-zinc-600">
          live: refresh page · realtime stream lands later
        </p>
      </header>

      <section className="mt-6 grid grid-cols-3 gap-3">
        {TILES.map((t) => {
          const v = data?.[t.key];
          const isLoading = data === null;
          return (
            <Link
              key={t.key}
              href={t.href}
              className={cn(
                "block rounded border border-zinc-900 bg-black/50 p-4 transition-colors hover:bg-zinc-900/40",
                t.tone === "warn" &&
                  v !== undefined &&
                  v > 0 &&
                  "border-amber-700/40 bg-amber-950/20",
                t.tone === "alert" &&
                  v !== undefined &&
                  v > 0 &&
                  "border-red-700/40 bg-red-950/20",
              )}
            >
              <p className="text-[10px] uppercase tracking-wider text-zinc-500">
                {t.label}
              </p>
              <p className="mt-2 text-3xl tabular-nums text-zinc-100">
                {isLoading ? "-" : (v ?? 0)}
              </p>
              <p className="mt-2 text-[10px] text-zinc-600">{t.hint}</p>
            </Link>
          );
        })}
      </section>

      <section className="mt-8">
        <h2 className="text-[10px] uppercase tracking-wider text-zinc-500">
          quick paths
        </h2>
        <ul className="mt-3 grid grid-cols-2 gap-2 text-[11px]">
          {[
            ["/applications", "review applications"],
            ["/fraud", "triage declines"],
            ["/cases", "work cases"],
            ["/customers", "customer profiles"],
          ].map(([href, label]) => (
            <li key={href}>
              <Link
                href={href}
                className="block rounded border border-zinc-900 px-3 py-2 text-zinc-400 hover:bg-zinc-900/60 hover:text-zinc-100"
              >
                <span className="text-zinc-600">$ goto</span> {label}
              </Link>
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}
