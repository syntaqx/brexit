"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtMinor, fmtRelative } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface Approval {
  id: string;
  customer_id: string;
  legal_entity_id: string;
  kind: "spend" | "bill" | "vendor_change" | "limit_change" | string;
  subject_id?: string;
  requested_by?: string;
  amount_minor: number;
  currency: string;
  note?: string;
  status: "pending" | "approved" | "denied" | "expired";
  decided_by?: string;
  decided_at?: string;
  reason?: string;
  expires_at?: string;
  created_at: string;
}

export default function ApprovalsPage() {
  const [items, setItems] = useState<Approval[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  function refresh() {
    apiFetch<{ approvals: Approval[] }>("/v1/approvals?limit=100")
      .then((r) => setItems(r.approvals))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }

  useEffect(refresh, []);

  async function decide(id: string, approve: boolean) {
    setBusy(id);
    try {
      await apiFetch(`/v1/approvals/${id}/decision`, {
        method: "POST",
        body: JSON.stringify({ approve, reason: approve ? "" : "declined" }),
      });
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(null);
    }
  }

  if (error) return <p className="font-mono text-xs text-red-600">{error}</p>;

  return (
    <div className="mx-auto max-w-5xl">
      <header>
        <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
          waiting on you
        </p>
        <h1 className="mt-1 text-2xl font-medium tracking-tight">approvals</h1>
        <p className="mt-1 font-mono text-[11px] text-zinc-500">
          requests that exceeded a policy threshold and need a decision
        </p>
      </header>

      <PrototypeNote tone="partial" className="mt-4">
        approve / deny posts a real decision to the policy engine and finalizes
        or voids the underlying hold. multi-step approval chains, delegations,
        and slack notifications are designed in the schema but not surfaced
        here.
      </PrototypeNote>

      <ul className="mt-6 flex flex-col gap-3">
        {items === null && (
          <li className="font-mono text-xs text-zinc-500">loading…</li>
        )}
        {items && items.length === 0 && (
          <li className="rounded-lg border border-zinc-200 p-6 text-center font-mono text-xs text-zinc-500 dark:border-zinc-900">
            inbox zero. nothing pending right now.
          </li>
        )}
        {items?.map((a) => (
          <li
            key={a.id}
            className="rounded-lg border border-zinc-200 bg-white p-4 dark:border-zinc-900 dark:bg-zinc-950"
          >
            <div className="flex items-start justify-between gap-4">
              <div className="min-w-0">
                <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                  {a.kind} · requested {fmtRelative(a.created_at)}
                </p>
                <p className="mt-1 text-base font-medium tracking-tight">
                  {a.note || "Approval requested"}
                </p>
                <p className="mt-0.5 font-mono text-[11px] text-zinc-500">
                  by {a.requested_by || "-"} · subject {a.subject_id || "-"}
                </p>
                {a.expires_at && (
                  <p className="mt-1 font-mono text-[10px] text-zinc-400">
                    expires {fmtRelative(a.expires_at)}
                  </p>
                )}
              </div>
              <div className="flex shrink-0 flex-col items-end gap-2">
                <span className="font-mono text-lg tabular-nums">
                  {fmtMinor(a.amount_minor, a.currency)}
                </span>
                <div className="flex gap-1">
                  <button
                    type="button"
                    disabled={busy === a.id}
                    onClick={() => decide(a.id, false)}
                    className={cn(
                      "rounded-md border border-zinc-200 px-2.5 py-1 font-mono text-[11px] uppercase",
                      "hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:hover:bg-zinc-900",
                    )}
                  >
                    deny
                  </button>
                  <button
                    type="button"
                    disabled={busy === a.id}
                    onClick={() => decide(a.id, true)}
                    className={cn(
                      "rounded-md bg-zinc-900 px-2.5 py-1 font-mono text-[11px] uppercase text-zinc-50",
                      "hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-50 dark:text-zinc-950 dark:hover:bg-zinc-200",
                    )}
                  >
                    approve
                  </button>
                </div>
              </div>
            </div>
          </li>
        ))}
      </ul>
    </div>
  );
}
