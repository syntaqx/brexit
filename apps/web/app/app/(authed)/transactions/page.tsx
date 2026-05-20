"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtMinor, fmtRelative } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface TxnItem {
  kind: "transaction" | "auth" | "expense" | "bill" | string;
  id: string;
  legal_entity_id: string;
  occurred_at: string;
  amount_minor: number;
  currency: string;
  counterparty?: string;
  status?: string;
  type?: string;
  memo?: string;
  external_ref?: string;
}

const KIND_LABEL: Record<string, string> = {
  transaction: "txn",
  auth: "card auth",
  expense: "expense",
  bill: "bill",
};

export default function TransactionsPage() {
  const [items, setItems] = useState<TxnItem[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [kind, setKind] = useState<
    "" | "transaction" | "auth" | "expense" | "bill"
  >("");

  useEffect(() => {
    const q = new URLSearchParams();
    if (kind) q.set("kind", kind);
    q.set("limit", "200");
    apiFetch<{ transactions: TxnItem[] }>(`/v1/transactions?${q}`)
      .then((r) => setItems(r.transactions))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, [kind]);

  if (error) return <p className="font-mono text-xs text-red-600">{error}</p>;

  return (
    <div className="mx-auto max-w-6xl">
      <header>
        <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
          activity
        </p>
        <h1 className="mt-1 text-2xl font-medium tracking-tight">
          transactions
        </h1>
      </header>

      <PrototypeNote tone="partial" className="mt-4">
        each row is a real backend record. “card auths” are live hot-path
        decisions from <code>auth_decisions</code> (the playground writes here);
        “posted txns” would land once a capture/settlement webhook fires - the
        prototype stops at the hold. filtering, search, per-entity drilldowns,
        and a detail drawer are intentionally not built.
      </PrototypeNote>

      <div className="mt-6 flex gap-1 font-mono text-[11px]">
        {[
          { v: "" as const, l: "all" },
          { v: "auth" as const, l: "card auths" },
          { v: "transaction" as const, l: "posted txns" },
          { v: "expense" as const, l: "expenses" },
          { v: "bill" as const, l: "bills" },
        ].map((opt) => (
          <button
            key={opt.v || "all"}
            type="button"
            onClick={() => setKind(opt.v)}
            className={cn(
              "rounded-md px-2.5 py-1 uppercase transition-colors",
              kind === opt.v
                ? "bg-zinc-900 text-zinc-50 dark:bg-zinc-50 dark:text-zinc-950"
                : "border border-zinc-200 text-zinc-600 hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-400 dark:hover:bg-zinc-900",
            )}
          >
            {opt.l}
          </button>
        ))}
      </div>

      <div className="mt-4 overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-900">
        {items === null ? (
          <p className="p-6 text-center font-mono text-xs text-zinc-500">
            loading…
          </p>
        ) : items.length === 0 ? (
          <p className="p-6 text-center font-mono text-xs text-zinc-500">
            no activity yet
          </p>
        ) : (
          <table className="w-full text-sm">
            <thead className="bg-zinc-50 font-mono text-[10px] uppercase tracking-wider text-zinc-500 dark:bg-zinc-900/50">
              <tr>
                <Th>when</Th>
                <Th>kind</Th>
                <Th>counterparty</Th>
                <Th>status</Th>
                <Th align="right">amount</Th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-100 dark:divide-zinc-900">
              {items.map((r) => (
                <tr key={`${r.kind}:${r.id}`}>
                  <Td>
                    <span className="font-mono text-[11px] text-zinc-500">
                      {fmtRelative(r.occurred_at)}
                    </span>
                  </Td>
                  <Td>
                    <span className="font-mono text-[10px] uppercase text-zinc-600 dark:text-zinc-400">
                      {KIND_LABEL[r.kind] || r.kind}
                    </span>
                  </Td>
                  <Td>
                    <span>{r.counterparty || r.memo || "-"}</span>
                    {r.type && (
                      <p className="mt-0.5 font-mono text-[10px] uppercase text-zinc-500">
                        {r.type}
                      </p>
                    )}
                  </Td>
                  <Td>
                    {r.status && (
                      <span
                        className={cn(
                          "rounded px-1.5 py-0.5 font-mono text-[10px] uppercase",
                          r.status === "declined" &&
                            "bg-red-100 text-red-800 dark:bg-red-500/10 dark:text-red-300",
                          r.status === "pending" &&
                            "bg-amber-100 text-amber-800 dark:bg-amber-500/10 dark:text-amber-300",
                          r.status !== "declined" &&
                            r.status !== "pending" &&
                            "text-zinc-500",
                        )}
                      >
                        {r.status}
                      </span>
                    )}
                  </Td>
                  <Td align="right">
                    <span
                      className={cn(
                        "font-mono tabular-nums",
                        r.amount_minor < 0 && "text-zinc-500",
                      )}
                    >
                      {fmtMinor(r.amount_minor, r.currency)}
                    </span>
                  </Td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}

function Th({
  children,
  align = "left",
}: {
  children: React.ReactNode;
  align?: "left" | "right";
}) {
  return (
    <th
      className={cn(
        "px-3 py-2 text-left font-normal",
        align === "right" && "text-right",
      )}
    >
      {children}
    </th>
  );
}

function Td({
  children,
  align = "left",
}: {
  children: React.ReactNode;
  align?: "left" | "right";
}) {
  return (
    <td
      className={cn("px-3 py-2.5 align-top", align === "right" && "text-right")}
    >
      {children}
    </td>
  );
}
