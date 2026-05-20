"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtMinor, fmtRelative } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface AppOutcome {
  step: string;
  decision: string;
  reason?: string;
  vendor_id?: string;
  at: string;
}

interface Application {
  id: string;
  customer_id: string;
  legal_entity_id?: string;
  primary_user_id?: string;
  status: string;
  current_step?: string;
  step_outcomes: AppOutcome[];
  credit_limit_minor?: number;
  credit_currency?: string;
  decline_reason?: string;
  created_at: string;
  updated_at: string;
}

const STATUS_TONE: Record<string, string> = {
  created: "text-zinc-400",
  kyc: "text-sky-400",
  kyb: "text-sky-400",
  bank_link: "text-sky-400",
  underwrite: "text-amber-400",
  provision: "text-amber-400",
  provisioned: "text-emerald-400",
  review: "text-amber-400",
  declined: "text-red-400",
};

export default function ApplicationsPage() {
  const [items, setItems] = useState<Application[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState<string>("");

  useEffect(() => {
    const q = new URLSearchParams();
    if (status) q.set("status", status);
    q.set("limit", "100");
    apiFetch<{ applications: Application[] }>(`/v1/applications?${q}`)
      .then((r) => setItems(r.applications))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, [status]);

  if (error) return <p className="text-xs text-red-400">{error}</p>;

  return (
    <div className="max-w-6xl">
      <header>
        <p className="text-[10px] uppercase tracking-wider text-zinc-500">
          $ /ops/applications
        </p>
        <h1 className="mt-1 text-xl text-zinc-100">applications</h1>
      </header>

      <PrototypeNote tone="partial" className="mt-3">
        list + status filters read the live onboarding workflow state. manual
        review actions (approve / override / request docs) and the per-applicant
        detail drawer are not yet wired.
      </PrototypeNote>

      <div className="mt-4 flex flex-wrap gap-1 text-[10px]">
        {[
          "",
          "created",
          "kyc",
          "kyb",
          "bank_link",
          "underwrite",
          "provision",
          "provisioned",
          "review",
          "declined",
        ].map((s) => (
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

      <div className="mt-4 overflow-hidden rounded border border-zinc-900">
        {items === null ? (
          <p className="p-6 text-center text-xs text-zinc-500">loading…</p>
        ) : items.length === 0 ? (
          <p className="p-6 text-center text-xs text-zinc-500">
            no applications match this filter
          </p>
        ) : (
          <table className="w-full text-[12px]">
            <thead className="bg-black/50 text-[10px] uppercase tracking-wider text-zinc-500">
              <tr>
                <Th>id</Th>
                <Th>customer</Th>
                <Th>status</Th>
                <Th>step</Th>
                <Th align="right">limit</Th>
                <Th>updated</Th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-900">
              {items.map((a) => (
                <tr key={a.id} className="hover:bg-zinc-900/40">
                  <Td>
                    <span className="text-zinc-300">{a.id}</span>
                  </Td>
                  <Td>
                    <span className="text-zinc-400">{a.customer_id}</span>
                  </Td>
                  <Td>
                    <span
                      className={cn(
                        "uppercase tracking-wider text-[10px]",
                        STATUS_TONE[a.status] ?? "text-zinc-400",
                      )}
                    >
                      {a.status}
                    </span>
                  </Td>
                  <Td>
                    <span className="text-zinc-500">
                      {a.current_step || "-"}
                    </span>
                  </Td>
                  <Td align="right">
                    <span className="tabular-nums text-zinc-300">
                      {a.credit_limit_minor
                        ? fmtMinor(a.credit_limit_minor, a.credit_currency)
                        : "-"}
                    </span>
                  </Td>
                  <Td>
                    <span className="text-zinc-500">
                      {fmtRelative(a.updated_at)}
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
      className={cn("px-3 py-2 align-top", align === "right" && "text-right")}
    >
      {children}
    </td>
  );
}
