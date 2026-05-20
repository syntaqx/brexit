"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtMinor, fmtRelative } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface Bill {
  id: string;
  vendor_id?: string;
  invoice_number?: string;
  amount_minor: number;
  currency: string;
  due_at?: string;
  issued_at?: string;
  description?: string;
  source: string;
  status:
    | "draft"
    | "pending_approval"
    | "scheduled"
    | "paid"
    | "cancelled"
    | string;
  scheduled_pay_at?: string;
  paid_at?: string;
  payment_method?: string;
  created_at: string;
}

const STATUS_TONE: Record<string, string> = {
  draft: "bg-zinc-100 text-zinc-600 dark:bg-zinc-900 dark:text-zinc-400",
  pending_approval:
    "bg-amber-50 text-amber-700 dark:bg-amber-950/40 dark:text-amber-300",
  scheduled: "bg-sky-50 text-sky-700 dark:bg-sky-950/40 dark:text-sky-300",
  paid: "bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300",
  cancelled: "bg-zinc-100 text-zinc-500 dark:bg-zinc-900 dark:text-zinc-500",
};

export default function BillsPage() {
  const [items, setItems] = useState<Bill[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    apiFetch<{ bills: Bill[] }>("/v1/bills?limit=200")
      .then((r) => setItems(r.bills))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);

  if (error) return <p className="font-mono text-xs text-red-600">{error}</p>;

  const outstanding = (items ?? []).filter(
    (b) => b.status !== "paid" && b.status !== "cancelled",
  );
  const outstandingTotal = outstanding.reduce((a, b) => a + b.amount_minor, 0);
  const currency = items?.[0]?.currency ?? "USD";

  return (
    <div className="mx-auto max-w-6xl">
      <header className="flex items-baseline justify-between">
        <div>
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            accounts payable
          </p>
          <h1 className="mt-1 text-2xl font-medium tracking-tight">bills</h1>
          <p className="mt-1 font-mono text-[11px] text-zinc-500">
            {outstanding.length} outstanding ·{" "}
            <span className="tabular-nums">
              {fmtMinor(outstandingTotal, currency)}
            </span>{" "}
            owed
          </p>
        </div>
      </header>

      <PrototypeNote tone="placeholder" className="mt-4">
        bills you see are seeded. invoice upload/email intake, OCR-driven line
        extraction, ACH or check payout via increase, and vendor management
        screens are listed in TODO.md but unfinished here.
      </PrototypeNote>

      <div className="mt-6 overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-900">
        {items === null ? (
          <p className="p-6 text-center font-mono text-xs text-zinc-500">
            loading…
          </p>
        ) : items.length === 0 ? (
          <p className="p-6 text-center font-mono text-xs text-zinc-500">
            no bills yet
          </p>
        ) : (
          <table className="w-full text-sm">
            <thead className="bg-zinc-50 font-mono text-[10px] uppercase tracking-wider text-zinc-500 dark:bg-zinc-900/50">
              <tr>
                <Th>invoice</Th>
                <Th>status</Th>
                <Th>due</Th>
                <Th>source</Th>
                <Th align="right">amount</Th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-100 dark:divide-zinc-900">
              {items.map((b) => (
                <tr key={b.id}>
                  <Td>
                    <span className="font-medium">
                      {b.invoice_number || b.description || "-"}
                    </span>
                    <p className="mt-0.5 font-mono text-[10px] text-zinc-500">
                      {b.id}
                    </p>
                  </Td>
                  <Td>
                    <span
                      className={cn(
                        "inline-flex rounded-full px-2 py-0.5 font-mono text-[10px] uppercase",
                        STATUS_TONE[b.status] ?? STATUS_TONE.draft,
                      )}
                    >
                      {b.status}
                    </span>
                  </Td>
                  <Td>
                    <span className="font-mono text-[11px] text-zinc-500">
                      {b.due_at ? fmtRelative(b.due_at) : "-"}
                    </span>
                  </Td>
                  <Td>
                    <span className="font-mono text-[10px] uppercase text-zinc-500">
                      {b.source}
                    </span>
                  </Td>
                  <Td align="right">
                    <span className="font-mono tabular-nums">
                      {fmtMinor(b.amount_minor, b.currency)}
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
