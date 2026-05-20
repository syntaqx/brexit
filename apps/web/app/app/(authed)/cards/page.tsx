"use client";

import { useEffect, useState } from "react";
import Link from "next/link";

import { apiFetch } from "@/lib/api";
import { cn, fmtMinor, fmtRelative } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface Card {
  id: string;
  cardholder_id: string;
  legal_entity_id: string;
  type: "virtual" | "physical";
  status: "active" | "frozen" | "terminated";
  last4: string;
  brand: string;
  limit_minor: number;
  limit_currency: string;
  nickname?: string;
  created_at: string;
}

const STATUS_TONE: Record<Card["status"], string> = {
  active:
    "bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300",
  frozen: "bg-amber-50 text-amber-700 dark:bg-amber-950/40 dark:text-amber-300",
  terminated: "bg-zinc-100 text-zinc-500 dark:bg-zinc-900 dark:text-zinc-500",
};

export default function CardsPage() {
  const [cards, setCards] = useState<Card[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<"all" | Card["status"]>("all");

  useEffect(() => {
    apiFetch<{ cards: Card[] }>("/v1/cards")
      .then((r) => setCards(r.cards))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);

  async function setStatus(id: string, status: Card["status"]) {
    try {
      const r = await apiFetch<{ card: Card }>(`/v1/cards/${id}`, {
        method: "PATCH",
        body: JSON.stringify({ status }),
      });
      setCards((prev) =>
        prev ? prev.map((c) => (c.id === id ? r.card : c)) : prev,
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  if (error) return <p className="font-mono text-xs text-red-600">{error}</p>;
  if (!cards)
    return <p className="font-mono text-xs text-zinc-500">loading…</p>;

  const shown =
    filter === "all" ? cards : cards.filter((c) => c.status === filter);

  return (
    <div className="mx-auto max-w-6xl">
      <header className="flex items-baseline justify-between">
        <div>
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            cards
          </p>
          <h1 className="mt-1 text-2xl font-medium tracking-tight">
            {cards.length} {cards.length === 1 ? "card" : "cards"} issued
          </h1>
        </div>
        <Link
          href="/app/cards/new"
          className="rounded-md bg-zinc-900 px-3 py-1.5 font-mono text-xs uppercase tracking-wider text-zinc-50 hover:bg-zinc-800 dark:bg-zinc-50 dark:text-zinc-950 dark:hover:bg-zinc-200"
        >
          + request card
        </Link>
      </header>

      <PrototypeNote tone="partial" className="mt-4">
        cards issue against the lithic sandbox (or the local in-house adapter),
        with real PAN tokens, holds, and freeze/unfreeze controls. virtual-card
        PAN reveal, physical-card tracking, and per-card spend analytics are
        intentionally not wired.
      </PrototypeNote>

      <div className="mt-6 flex gap-1 font-mono text-[11px]">
        {(["all", "active", "frozen", "terminated"] as const).map((opt) => (
          <button
            key={opt}
            type="button"
            onClick={() => setFilter(opt)}
            className={cn(
              "rounded-md px-2.5 py-1 uppercase transition-colors",
              filter === opt
                ? "bg-zinc-900 text-zinc-50 dark:bg-zinc-50 dark:text-zinc-950"
                : "border border-zinc-200 text-zinc-600 hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-400 dark:hover:bg-zinc-900",
            )}
          >
            {opt}
          </button>
        ))}
      </div>

      <div className="mt-4 overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-900">
        <table className="w-full text-sm">
          <thead className="bg-zinc-50 font-mono text-[10px] uppercase tracking-wider text-zinc-500 dark:bg-zinc-900/50">
            <tr>
              <Th>nickname</Th>
              <Th>type</Th>
              <Th>last 4</Th>
              <Th>status</Th>
              <Th align="right">limit</Th>
              <Th>opened</Th>
              <Th align="right">actions</Th>
            </tr>
          </thead>
          <tbody className="divide-y divide-zinc-100 dark:divide-zinc-900">
            {shown.length === 0 ? (
              <tr>
                <td
                  colSpan={7}
                  className="px-3 py-6 text-center font-mono text-xs text-zinc-500"
                >
                  no cards match this filter
                </td>
              </tr>
            ) : (
              shown.map((c) => (
                <tr key={c.id}>
                  <Td>
                    <span className="font-medium">{c.nickname || "-"}</span>
                    <p className="mt-0.5 font-mono text-[10px] text-zinc-500">
                      {c.id}
                    </p>
                  </Td>
                  <Td>
                    <span className="font-mono text-xs uppercase text-zinc-600 dark:text-zinc-400">
                      {c.type}
                    </span>
                  </Td>
                  <Td>
                    <span className="font-mono tabular-nums">
                      •••• {c.last4}
                    </span>
                  </Td>
                  <Td>
                    <span
                      className={cn(
                        "inline-flex rounded-full px-2 py-0.5 font-mono text-[10px] uppercase",
                        STATUS_TONE[c.status],
                      )}
                    >
                      {c.status}
                    </span>
                  </Td>
                  <Td align="right">
                    <span className="font-mono tabular-nums">
                      {fmtMinor(c.limit_minor, c.limit_currency)}
                    </span>
                  </Td>
                  <Td>
                    <span className="font-mono text-[11px] text-zinc-500">
                      {fmtRelative(c.created_at)}
                    </span>
                  </Td>
                  <Td align="right">
                    {c.status === "active" && (
                      <button
                        type="button"
                        onClick={() => setStatus(c.id, "frozen")}
                        className="rounded-md border border-zinc-200 px-2 py-1 font-mono text-[10px] uppercase hover:bg-zinc-50 dark:border-zinc-800 dark:hover:bg-zinc-900"
                      >
                        freeze
                      </button>
                    )}
                    {c.status === "frozen" && (
                      <button
                        type="button"
                        onClick={() => setStatus(c.id, "active")}
                        className="rounded-md border border-zinc-200 px-2 py-1 font-mono text-[10px] uppercase hover:bg-zinc-50 dark:border-zinc-800 dark:hover:bg-zinc-900"
                      >
                        unfreeze
                      </button>
                    )}
                  </Td>
                </tr>
              ))
            )}
          </tbody>
        </table>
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
