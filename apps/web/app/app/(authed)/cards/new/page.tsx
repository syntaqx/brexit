"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn } from "@/lib/ui";

interface Member {
  user_id: string;
  email: string;
  name?: string;
  customer_role: string;
}

interface CardCreated {
  card: { id: string; last4: string };
}

const PRESET_LIMITS = [50000, 100000, 250000, 500000, 1000000];

export default function NewCardPage() {
  const router = useRouter();
  const [members, setMembers] = useState<Member[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const [cardholderID, setCardholderID] = useState("");
  const [type, setType] = useState<"virtual" | "physical">("virtual");
  const [limitMinor, setLimitMinor] = useState<number>(100000);
  const [nickname, setNickname] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    apiFetch<{ members: Member[] }>("/v1/members")
      .then((r) => {
        setMembers(r.members);
        if (r.members.length > 0 && !cardholderID) {
          setCardholderID(r.members[0].user_id);
        }
      })
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const r = await apiFetch<CardCreated>("/v1/cards", {
        method: "POST",
        body: JSON.stringify({
          cardholder_id: cardholderID,
          type,
          limit_minor: limitMinor,
          limit_currency: "USD",
          nickname: nickname || undefined,
        }),
      });
      router.replace(`/app/cards?just_issued=${r.card.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto max-w-2xl">
      <nav className="mb-4 flex items-center gap-1 font-mono text-[11px] uppercase tracking-wider text-zinc-500">
        <Link
          href="/app/cards"
          className="hover:text-zinc-950 dark:hover:text-zinc-50"
        >
          cards
        </Link>
        <span>/</span>
        <span className="text-zinc-700 dark:text-zinc-300">new</span>
      </nav>

      <h1 className="text-2xl font-medium tracking-tight">request a card</h1>
      <p className="mt-1 font-mono text-xs text-zinc-500">
        issues against the local cards adapter unless you have switched the
        cards capability to lithic-sandbox.
      </p>

      <form
        onSubmit={submit}
        className="mt-6 space-y-5 rounded-lg border border-zinc-200 p-5 dark:border-zinc-900"
      >
        <Field label="cardholder">
          {!members ? (
            <p className="font-mono text-xs text-zinc-500">loading team…</p>
          ) : (
            <select
              required
              value={cardholderID}
              onChange={(e) => setCardholderID(e.target.value)}
              className="w-full rounded-md border border-zinc-200 bg-white px-2 py-2 text-sm dark:border-zinc-800 dark:bg-zinc-950"
            >
              {members.map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {m.name || m.email} · {m.customer_role}
                </option>
              ))}
            </select>
          )}
        </Field>

        <Field label="type">
          <div className="flex gap-2">
            {(["virtual", "physical"] as const).map((t) => (
              <button
                key={t}
                type="button"
                onClick={() => setType(t)}
                className={cn(
                  "flex-1 rounded-md border px-3 py-2 text-left",
                  type === t
                    ? "border-zinc-900 bg-zinc-900 text-zinc-50 dark:border-zinc-50 dark:bg-zinc-50 dark:text-zinc-950"
                    : "border-zinc-200 hover:bg-zinc-50 dark:border-zinc-800 dark:hover:bg-zinc-900/50",
                )}
              >
                <span className="block font-mono text-xs uppercase tracking-wider">
                  {t}
                </span>
                <span
                  className={cn(
                    "mt-0.5 block text-[11px]",
                    type === t
                      ? "text-zinc-200 dark:text-zinc-700"
                      : "text-zinc-500",
                  )}
                >
                  {t === "virtual"
                    ? "issued immediately, ready to use."
                    : "in production we would mail a physical card."}
                </span>
              </button>
            ))}
          </div>
        </Field>

        <Field label="spend limit">
          <div className="flex flex-wrap gap-2">
            {PRESET_LIMITS.map((amt) => (
              <button
                key={amt}
                type="button"
                onClick={() => setLimitMinor(amt)}
                className={cn(
                  "rounded-md border px-3 py-1.5 font-mono text-xs tabular-nums",
                  limitMinor === amt
                    ? "border-zinc-900 bg-zinc-900 text-zinc-50 dark:border-zinc-50 dark:bg-zinc-50 dark:text-zinc-950"
                    : "border-zinc-200 hover:bg-zinc-50 dark:border-zinc-800 dark:hover:bg-zinc-900/50",
                )}
              >
                ${(amt / 100).toLocaleString()}
              </button>
            ))}
            <input
              type="number"
              min={1}
              value={limitMinor / 100}
              onChange={(e) =>
                setLimitMinor(
                  Math.max(1, Math.round(Number(e.target.value) * 100)),
                )
              }
              className="w-28 rounded-md border border-zinc-200 bg-white px-2 py-1.5 font-mono text-xs tabular-nums dark:border-zinc-800 dark:bg-zinc-950"
            />
          </div>
        </Field>

        <Field label="nickname">
          <input
            type="text"
            value={nickname}
            onChange={(e) => setNickname(e.target.value)}
            placeholder="e.g. travel, marketing tools, vendor x"
            className="w-full rounded-md border border-zinc-200 bg-white px-2 py-2 text-sm dark:border-zinc-800 dark:bg-zinc-950"
          />
        </Field>

        {error && (
          <p className="font-mono text-xs text-red-600 dark:text-red-400">
            {error}
          </p>
        )}

        <div className="flex items-center justify-end gap-2 border-t border-zinc-200 pt-4 dark:border-zinc-900">
          <Link
            href="/app/cards"
            className="rounded-md border border-zinc-200 px-3 py-1.5 font-mono text-xs uppercase tracking-wider text-zinc-600 hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-400 dark:hover:bg-zinc-900"
          >
            cancel
          </Link>
          <button
            type="submit"
            disabled={busy || !cardholderID}
            className="rounded-md bg-zinc-900 px-4 py-1.5 font-mono text-xs uppercase tracking-wider text-zinc-50 hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-50 dark:text-zinc-950 dark:hover:bg-zinc-200"
          >
            {busy ? "issuing…" : "issue card"}
          </button>
        </div>
      </form>
    </div>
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
