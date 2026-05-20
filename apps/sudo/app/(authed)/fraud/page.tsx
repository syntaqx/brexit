"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtMinor, fmtRelative } from "@/lib/ui";
import { useHasRole } from "@/lib/role-context";

interface AuthDecision {
  id: number;
  decided_at: string;
  card_id?: string;
  card_external_id: string;
  cardholder_id?: string;
  legal_entity_id?: string;
  customer_id?: string;
  amount_minor: number;
  currency: string;
  merchant_name?: string;
  merchant_mcc?: string;
  merchant_country?: string;
  decision: "approve" | "decline" | string;
  decline_reason?: string;
  policy_match?: string;
  fraud_score?: number;
  hold_id?: string;
  latency_micros: number;
  review_state?: string;
  reviewed_by?: string;
  reviewed_at?: string;
}

export default function FraudPage() {
  const canMutate = useHasRole("ops");
  const [items, setItems] = useState<AuthDecision[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<"untriaged" | "declines" | "all">(
    "untriaged",
  );
  const [busy, setBusy] = useState<number | null>(null);

  function refresh() {
    const q = new URLSearchParams();
    q.set("limit", "100");
    if (filter === "untriaged") {
      q.set("decision", "decline");
      q.set("untriaged", "true");
    } else if (filter === "declines") {
      q.set("decision", "decline");
    }
    apiFetch<{ decisions: AuthDecision[] }>(`/v1/fraud/decisions?${q}`)
      .then((r) => setItems(r.decisions))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }

  useEffect(refresh, [filter]);

  async function review(
    id: number,
    state: "confirmed_fraud" | "false_positive" | "dismissed",
  ) {
    setBusy(id);
    try {
      await apiFetch(`/v1/fraud/decisions/${id}/review`, {
        method: "POST",
        body: JSON.stringify({ state }),
      });
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(null);
    }
  }

  if (error) return <p className="text-xs text-red-400">{error}</p>;

  return (
    <div className="max-w-6xl">
      <header>
        <p className="text-[10px] uppercase tracking-wider text-zinc-500">
          $ /ops/fraud
        </p>
        <h1 className="mt-1 text-xl text-zinc-100">auth decisions</h1>
        <p className="mt-1 text-[10px] text-zinc-500">
          every authorization the hot path saw. confirm fraud or mark false
          positives to feed the offline learning loop.
        </p>
      </header>

      <div className="mt-4 flex gap-1 text-[10px]">
        {(["untriaged", "declines", "all"] as const).map((f) => (
          <button
            key={f}
            type="button"
            onClick={() => setFilter(f)}
            className={cn(
              "rounded px-2 py-1 uppercase",
              filter === f
                ? "bg-zinc-100 text-zinc-950"
                : "border border-zinc-900 text-zinc-500 hover:bg-zinc-900",
            )}
          >
            {f}
          </button>
        ))}
      </div>

      <ul className="mt-4 flex flex-col gap-2">
        {items === null && <li className="text-xs text-zinc-500">loading…</li>}
        {items && items.length === 0 && (
          <li className="rounded border border-zinc-900 p-6 text-center text-xs text-zinc-500">
            queue clean.
          </li>
        )}
        {items?.map((d) => (
          <li
            key={d.id}
            className={cn(
              "rounded border border-zinc-900 bg-black/50 p-3 text-[12px]",
              d.decision === "decline" &&
                !d.review_state &&
                "border-amber-700/40",
            )}
          >
            <div className="flex items-baseline justify-between gap-3">
              <div className="min-w-0">
                <p className="text-[10px] uppercase tracking-wider text-zinc-500">
                  {d.decision === "decline" ? "DECLINE" : "approve"} ·{" "}
                  {fmtRelative(d.decided_at)} ·{" "}
                  {Math.round(d.latency_micros / 1000)}ms
                </p>
                <p className="mt-1 text-sm text-zinc-100">
                  {d.merchant_name || "-"}
                  <span className="ml-2 text-[10px] text-zinc-500">
                    mcc {d.merchant_mcc || "-"} · {d.merchant_country || "-"}
                  </span>
                </p>
                <p className="mt-0.5 text-[10px] text-zinc-500">
                  card {d.card_id || d.card_external_id} ·{" "}
                  {d.customer_id ? `cust ${d.customer_id}` : ""}
                </p>
                {d.decline_reason && (
                  <p className="mt-1 text-[11px] text-amber-300">
                    reason: {d.decline_reason}
                  </p>
                )}
                {d.policy_match && (
                  <p className="mt-0.5 text-[10px] text-zinc-500">
                    policy: {d.policy_match}
                  </p>
                )}
                {typeof d.fraud_score === "number" && d.fraud_score > 0 && (
                  <p className="mt-0.5 text-[10px] text-zinc-500">
                    fraud score: {d.fraud_score}/100
                  </p>
                )}
              </div>
              <div className="flex shrink-0 flex-col items-end gap-2">
                <span className="text-base tabular-nums text-zinc-100">
                  {fmtMinor(d.amount_minor, d.currency)}
                </span>
                {d.decision === "decline" && !d.review_state && canMutate && (
                  <div className="flex gap-1 text-[10px]">
                    <button
                      type="button"
                      disabled={busy === d.id}
                      onClick={() => review(d.id, "confirmed_fraud")}
                      className="rounded bg-red-500 px-2 py-1 uppercase text-zinc-50 disabled:opacity-50"
                    >
                      fraud
                    </button>
                    <button
                      type="button"
                      disabled={busy === d.id}
                      onClick={() => review(d.id, "false_positive")}
                      className="rounded bg-emerald-500 px-2 py-1 uppercase text-zinc-950 disabled:opacity-50"
                    >
                      false +
                    </button>
                    <button
                      type="button"
                      disabled={busy === d.id}
                      onClick={() => review(d.id, "dismissed")}
                      className="rounded border border-zinc-700 px-2 py-1 uppercase text-zinc-400 disabled:opacity-50"
                    >
                      dismiss
                    </button>
                  </div>
                )}
                {d.decision === "decline" && !d.review_state && !canMutate && (
                  <span className="rounded border border-zinc-800 px-2 py-1 text-[10px] uppercase tracking-wider text-zinc-600">
                    ops role required
                  </span>
                )}
                {d.review_state && (
                  <span className="text-[10px] uppercase text-zinc-500">
                    reviewed · {d.review_state}
                  </span>
                )}
              </div>
            </div>
          </li>
        ))}
      </ul>
    </div>
  );
}
