"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtMinor, fmtRelative } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface Expense {
  id: string;
  submitted_by: string;
  amount_minor: number;
  currency: string;
  merchant_name?: string;
  merchant_mcc?: string;
  occurred_at: string;
  description?: string;
  category?: string;
  receipt_object_key?: string;
  status:
    | "submitted"
    | "needs_receipt"
    | "approved"
    | "rejected"
    | "reimbursed"
    | string;
  created_at: string;
}

const STATUS_TONE: Record<string, string> = {
  submitted: "bg-sky-50 text-sky-700 dark:bg-sky-950/40 dark:text-sky-300",
  needs_receipt:
    "bg-amber-50 text-amber-700 dark:bg-amber-950/40 dark:text-amber-300",
  approved:
    "bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300",
  rejected: "bg-red-50 text-red-700 dark:bg-red-950/40 dark:text-red-300",
  reimbursed: "bg-zinc-100 text-zinc-600 dark:bg-zinc-900 dark:text-zinc-400",
};

export default function ExpensesPage() {
  const [items, setItems] = useState<Expense[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    apiFetch<{ expenses: Expense[] }>("/v1/expenses?limit=200")
      .then((r) => setItems(r.expenses))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);

  if (error) return <p className="font-mono text-xs text-red-600">{error}</p>;

  return (
    <div className="mx-auto max-w-6xl">
      <header>
        <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
          reimbursements
        </p>
        <h1 className="mt-1 text-2xl font-medium tracking-tight">expenses</h1>
      </header>

      <PrototypeNote tone="placeholder" className="mt-4">
        listing reads from the real <code>expenses</code> table. submission,
        receipt OCR via mindee, policy-aware approval routing, and reimbursement
        payout via ACH are wired in the backend but the screens to drive them
        aren’t built.
      </PrototypeNote>

      <div className="mt-6 overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-900">
        {items === null ? (
          <p className="p-6 text-center font-mono text-xs text-zinc-500">
            loading…
          </p>
        ) : items.length === 0 ? (
          <p className="p-6 text-center font-mono text-xs text-zinc-500">
            no expense reports yet
          </p>
        ) : (
          <table className="w-full text-sm">
            <thead className="bg-zinc-50 font-mono text-[10px] uppercase tracking-wider text-zinc-500 dark:bg-zinc-900/50">
              <tr>
                <Th>merchant</Th>
                <Th>when</Th>
                <Th>category</Th>
                <Th>status</Th>
                <Th align="right">amount</Th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-100 dark:divide-zinc-900">
              {items.map((e) => (
                <tr key={e.id}>
                  <Td>
                    <span className="font-medium">
                      {e.merchant_name || "-"}
                    </span>
                    {e.description && (
                      <p className="mt-0.5 text-[11px] text-zinc-500">
                        {e.description}
                      </p>
                    )}
                  </Td>
                  <Td>
                    <span className="font-mono text-[11px] text-zinc-500">
                      {fmtRelative(e.occurred_at)}
                    </span>
                  </Td>
                  <Td>
                    <span className="font-mono text-[10px] uppercase text-zinc-500">
                      {e.category || "-"}
                    </span>
                  </Td>
                  <Td>
                    <span
                      className={cn(
                        "inline-flex rounded-full px-2 py-0.5 font-mono text-[10px] uppercase",
                        STATUS_TONE[e.status] ?? STATUS_TONE.submitted,
                      )}
                    >
                      {e.status}
                    </span>
                  </Td>
                  <Td align="right">
                    <span className="font-mono tabular-nums">
                      {fmtMinor(e.amount_minor, e.currency)}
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
