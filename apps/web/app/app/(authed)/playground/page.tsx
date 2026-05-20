"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn } from "@/lib/ui";

interface Card {
  id: string;
  last4: string;
  type: string;
  status: string;
  nickname?: string;
  limit_minor: number;
  limit_currency: string;
}

interface SimResult {
  result: string;
  decline_reason?: string;
  hold_id?: string;
  latency_micros: number;
  fraud_score?: number;
  policy_match?: string;
  idempotent?: boolean;
}

const MERCHANTS: { name: string; mcc: string; country: string }[] = [
  { name: "Uber", mcc: "4121", country: "US" },
  { name: "AWS", mcc: "5734", country: "US" },
  { name: "Notion", mcc: "5734", country: "US" },
  { name: "Delta Air Lines", mcc: "3000", country: "US" },
  { name: "Marriott", mcc: "3500", country: "US" },
  { name: "Sketchy Crypto Exchange", mcc: "6051", country: "MT" },
  { name: "Casino del Mar", mcc: "7995", country: "MX" },
];

const PRESET_AMOUNTS = [499, 2499, 9900, 39900, 129900];

export default function PlaygroundPage() {
  const [cards, setCards] = useState<Card[] | null>(null);
  const [cardID, setCardID] = useState("");
  const [amountMinor, setAmountMinor] = useState<number>(2499);
  const [merchant, setMerchant] = useState(MERCHANTS[0]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [history, setHistory] = useState<
    Array<{ at: string; amount: number; merchant: string; res: SimResult }>
  >([]);

  useEffect(() => {
    apiFetch<{ cards: Card[] }>("/v1/cards?status=active")
      .then((r) => {
        setCards(r.cards);
        if (r.cards.length > 0) setCardID(r.cards[0].id);
      })
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);

  async function simulate(e: React.FormEvent) {
    e.preventDefault();
    if (!cardID) return;
    setBusy(true);
    setError(null);
    try {
      const r = await apiFetch<SimResult>(
        `/v1/admin/local/cards/${cardID}/simulate-auth`,
        {
          method: "POST",
          body: JSON.stringify({
            amount_minor: amountMinor,
            currency: "USD",
            merchant: {
              name: merchant.name,
              mcc: merchant.mcc,
              country: merchant.country,
            },
          }),
        },
      );
      setHistory((h) =>
        [
          {
            at: new Date().toISOString(),
            amount: amountMinor,
            merchant: merchant.name,
            res: r,
          },
          ...h,
        ].slice(0, 25),
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto max-w-5xl">
      <header>
        <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
          playground
        </p>
        <h1 className="mt-1 text-2xl font-medium tracking-tight">
          simulate card activity
        </h1>
        <p className="mt-1 max-w-2xl font-mono text-xs text-zinc-500">
          posts a vendor-shaped authorization payload to the webhooks process
          and runs the full hot path: card resolve → fraud → policy → ledger
          hold. response is whatever the live engine decides - no shortcuts.
        </p>
      </header>

      <div className="mt-6 grid gap-6 lg:grid-cols-[380px_1fr]">
        <form
          onSubmit={simulate}
          className="space-y-5 rounded-lg border border-zinc-200 p-4 dark:border-zinc-900"
        >
          <Field label="card">
            {!cards ? (
              <p className="font-mono text-xs text-zinc-500">loading…</p>
            ) : cards.length === 0 ? (
              <p className="font-mono text-xs text-zinc-500">
                no active cards. issue one first.
              </p>
            ) : (
              <select
                value={cardID}
                onChange={(e) => setCardID(e.target.value)}
                className="w-full rounded-md border border-zinc-200 bg-white px-2 py-2 text-sm dark:border-zinc-800 dark:bg-zinc-950"
              >
                {cards.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.nickname || c.type} · •••• {c.last4}
                  </option>
                ))}
              </select>
            )}
          </Field>

          <Field label="merchant">
            <div className="grid grid-cols-2 gap-1.5">
              {MERCHANTS.map((m) => (
                <button
                  key={m.name}
                  type="button"
                  onClick={() => setMerchant(m)}
                  className={cn(
                    "rounded-md border px-2 py-1.5 text-left",
                    merchant.name === m.name
                      ? "border-zinc-900 bg-zinc-900 text-zinc-50 dark:border-zinc-50 dark:bg-zinc-50 dark:text-zinc-950"
                      : "border-zinc-200 hover:bg-zinc-50 dark:border-zinc-800 dark:hover:bg-zinc-900/50",
                  )}
                >
                  <span className="block text-xs">{m.name}</span>
                  <span
                    className={cn(
                      "block font-mono text-[10px]",
                      merchant.name === m.name
                        ? "text-zinc-300 dark:text-zinc-600"
                        : "text-zinc-500",
                    )}
                  >
                    mcc {m.mcc} · {m.country}
                  </span>
                </button>
              ))}
            </div>
          </Field>

          <Field label="amount">
            <div className="flex flex-wrap gap-1.5">
              {PRESET_AMOUNTS.map((a) => (
                <button
                  key={a}
                  type="button"
                  onClick={() => setAmountMinor(a)}
                  className={cn(
                    "rounded-md border px-2 py-1 font-mono text-xs tabular-nums",
                    amountMinor === a
                      ? "border-zinc-900 bg-zinc-900 text-zinc-50 dark:border-zinc-50 dark:bg-zinc-50 dark:text-zinc-950"
                      : "border-zinc-200 hover:bg-zinc-50 dark:border-zinc-800 dark:hover:bg-zinc-900/50",
                  )}
                >
                  ${(a / 100).toFixed(2)}
                </button>
              ))}
              <input
                type="number"
                min={0.01}
                step={0.01}
                inputMode="decimal"
                value={(amountMinor / 100).toFixed(2)}
                onChange={(e) =>
                  setAmountMinor(
                    Math.max(1, Math.round(Number(e.target.value) * 100)),
                  )
                }
                className="w-24 rounded-md border border-zinc-200 bg-white px-2 py-1 font-mono text-xs tabular-nums dark:border-zinc-800 dark:bg-zinc-950"
              />
            </div>
          </Field>

          {error && (
            <p className="font-mono text-xs text-red-600 dark:text-red-400">
              {error}
            </p>
          )}

          <button
            type="submit"
            disabled={busy || !cardID}
            className="w-full rounded-md bg-zinc-900 px-4 py-2 font-mono text-xs uppercase tracking-wider text-zinc-50 hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-50 dark:text-zinc-950 dark:hover:bg-zinc-200"
          >
            {busy ? "authorizing…" : "send authorization"}
          </button>
        </form>

        <div>
          <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
            recent decisions
          </p>
          {history.length === 0 ? (
            <p className="mt-2 font-mono text-xs text-zinc-500">
              send an auth to see the response here.
            </p>
          ) : (
            <ul className="mt-2 space-y-1.5">
              {history.map((h, idx) => (
                <li
                  key={idx}
                  className="rounded-md border border-zinc-200 bg-white px-3 py-2 dark:border-zinc-900 dark:bg-zinc-950"
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="min-w-0">
                      <p className="truncate text-sm">
                        {h.merchant} ·{" "}
                        <span className="font-mono tabular-nums">
                          ${(h.amount / 100).toFixed(2)}
                        </span>
                      </p>
                      <p className="font-mono text-[10px] text-zinc-500">
                        {new Date(h.at).toLocaleTimeString()} ·{" "}
                        {(h.res.latency_micros / 1000).toFixed(1)} ms
                      </p>
                    </div>
                    <ResultPill r={h.res} />
                  </div>
                  {(h.res.fraud_score !== undefined ||
                    h.res.policy_match ||
                    h.res.decline_reason) && (
                    <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono text-[10px] text-zinc-500">
                      {h.res.fraud_score !== undefined && (
                        <span>fraud {h.res.fraud_score}</span>
                      )}
                      {h.res.policy_match && (
                        <span>policy {h.res.policy_match}</span>
                      )}
                      {h.res.decline_reason && (
                        <span className="text-red-600 dark:text-red-400">
                          {h.res.decline_reason}
                        </span>
                      )}
                      {h.res.hold_id && <span>hold {h.res.hold_id}</span>}
                    </div>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </div>
  );
}

function ResultPill({ r }: { r: SimResult }) {
  // Webhook returns "APPROVED" / "DECLINED" (uppercase). Anything
  // that isn't a clean approve renders as red; an approve with an
  // elevated fraud score (>=50) renders amber so a reviewer can see
  // the hot-path called it through but the offline queue should
  // pick it up.
  const approved = r.result?.toUpperCase() === "APPROVED";
  const flagged = approved && (r.fraud_score ?? 0) >= 50;
  const label = flagged ? "flagged" : (r.result?.toLowerCase() ?? "");
  const tone = !approved
    ? "bg-red-50 text-red-700 dark:bg-red-950/40 dark:text-red-300"
    : flagged
      ? "bg-amber-50 text-amber-700 dark:bg-amber-950/40 dark:text-amber-300"
      : "bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300";
  return (
    <span
      className={cn(
        "rounded-full px-2 py-0.5 font-mono text-[10px] uppercase",
        tone,
      )}
    >
      {label}
    </span>
  );
}

function Field({
  label,
  children,
}: {
  label: string;
  children: React.ReactNode;
}) {
  return (
    <div>
      <label className="block font-mono text-[10px] uppercase tracking-wider text-zinc-500">
        {label}
      </label>
      <div className="mt-1.5">{children}</div>
    </div>
  );
}
