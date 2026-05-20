"use client";

import Link from "next/link";
import { use, useCallback, useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtRelative } from "@/lib/ui";
import { useHasAnyRole } from "@/lib/role-context";

interface CaseItem {
  id: string;
  customer_id: string;
  subject: string;
  status: string;
  priority: string;
  category: string;
  assigned_to?: string;
  related_transaction_id?: string;
  related_card_id?: string;
  sla_first_response_at?: string;
  sla_resolved_at?: string;
  created_at: string;
  updated_at: string;
  closed_at?: string;
}

interface CaseEvent {
  id: number;
  case_id: string;
  actor_type: string;
  actor_id?: string;
  event_type: string;
  body?: string;
  metadata?: Record<string, unknown>;
  created_at: string;
}

const STATUS_TONE: Record<string, string> = {
  open: "text-amber-300",
  pending: "text-sky-300",
  resolved: "text-emerald-300",
  closed: "text-zinc-500",
};

const PRIORITY_TONE: Record<string, string> = {
  urgent: "text-red-400",
  high: "text-amber-400",
  normal: "text-zinc-400",
  low: "text-zinc-600",
};

export default function CaseDetailPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = use(params);
  const canMutate = useHasAnyRole("ops", "crm");

  const [item, setItem] = useState<CaseItem | null>(null);
  const [events, setEvents] = useState<CaseEvent[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [comment, setComment] = useState("");

  const refresh = useCallback(async () => {
    try {
      const [c, ev] = await Promise.all([
        apiFetch<{ case: CaseItem }>(`/v1/cases/${id}`),
        apiFetch<{ events: CaseEvent[] }>(`/v1/cases/${id}/events`),
      ]);
      setItem(c.case);
      setEvents(ev.events);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [id]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  async function setStatus(next: string) {
    setBusy(true);
    try {
      await apiFetch(`/v1/cases/${id}`, {
        method: "PATCH",
        body: JSON.stringify({ status: next }),
      });
      await refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  async function addComment() {
    const body = comment.trim();
    if (!body) return;
    setBusy(true);
    try {
      await apiFetch(`/v1/cases/${id}/events`, {
        method: "POST",
        body: JSON.stringify({ event_type: "case.comment", body }),
      });
      setComment("");
      await refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  if (error) {
    return (
      <div className="max-w-3xl">
        <p className="text-xs text-red-400">{error}</p>
        <Link
          href="/cases"
          className="mt-4 inline-block text-[11px] uppercase tracking-wider text-zinc-400 hover:text-zinc-100"
        >
          $ ../cases
        </Link>
      </div>
    );
  }
  if (!item) {
    return <p className="text-xs text-zinc-500">loading…</p>;
  }

  return (
    <div className="max-w-4xl">
      <header>
        <p className="text-[10px] uppercase tracking-wider text-zinc-500">
          $ /ops/cases / <span className="text-zinc-400">{item.id}</span>
        </p>
        <h1 className="mt-1 text-xl text-zinc-100">{item.subject}</h1>
        <div className="mt-2 flex flex-wrap items-baseline gap-3 text-[10px] uppercase tracking-wider">
          <span className={PRIORITY_TONE[item.priority] ?? "text-zinc-400"}>
            {item.priority}
          </span>
          <span className={STATUS_TONE[item.status] ?? "text-zinc-400"}>
            {item.status}
          </span>
          <span className="text-zinc-500">
            {item.category || "uncategorized"}
          </span>
          <Link
            href={`/customers/${item.customer_id}`}
            className="text-zinc-400 hover:text-zinc-100"
          >
            cust {item.customer_id}
          </Link>
          {item.assigned_to && (
            <span className="text-zinc-500">assigned {item.assigned_to}</span>
          )}
        </div>
        {(item.sla_first_response_at || item.sla_resolved_at) && (
          <p className="mt-2 text-[10px] text-zinc-500">
            opened {fmtRelative(item.created_at)} · updated{" "}
            {fmtRelative(item.updated_at)}
            {item.sla_first_response_at && !item.sla_resolved_at && (
              <>
                {" · "}
                first-response sla due {fmtRelative(item.sla_first_response_at)}
              </>
            )}
            {item.closed_at && <> · closed {fmtRelative(item.closed_at)}</>}
          </p>
        )}
      </header>

      {canMutate ? (
        <section className="mt-6 rounded border border-zinc-900 bg-black/30 p-3">
          <p className="text-[10px] uppercase tracking-wider text-zinc-500">
            mutate
          </p>
          <div className="mt-2 flex flex-wrap gap-1 text-[10px]">
            {(["open", "pending", "resolved", "closed"] as const).map((s) => (
              <button
                key={s}
                type="button"
                disabled={busy || item.status === s}
                onClick={() => setStatus(s)}
                className={cn(
                  "rounded px-2 py-1 uppercase",
                  item.status === s
                    ? "bg-zinc-100 text-zinc-950"
                    : "border border-zinc-800 text-zinc-300 hover:bg-zinc-900",
                  busy && "opacity-50",
                )}
              >
                {s}
              </button>
            ))}
          </div>
          <div className="mt-3 flex gap-2">
            <input
              value={comment}
              onChange={(e) => setComment(e.target.value)}
              placeholder="add comment to timeline…"
              className="flex-1 rounded border border-zinc-900 bg-black/40 px-2 py-1 text-[12px] text-zinc-100 placeholder:text-zinc-600 focus:border-zinc-700 focus:outline-none"
            />
            <button
              type="button"
              disabled={busy || !comment.trim()}
              onClick={addComment}
              className="rounded border border-zinc-700 px-3 py-1 text-[10px] uppercase tracking-wider text-zinc-200 hover:bg-zinc-900 disabled:opacity-50"
            >
              append
            </button>
          </div>
        </section>
      ) : (
        <section className="mt-6 rounded border border-zinc-900 bg-black/30 p-3 text-[10px] uppercase tracking-wider text-zinc-500">
          read-only · ops or crm role required to mutate
        </section>
      )}

      <section className="mt-6">
        <p className="text-[10px] uppercase tracking-wider text-zinc-500">
          timeline
        </p>
        <ol className="mt-2 space-y-2 border-l border-zinc-900 pl-3">
          {events === null && (
            <li className="text-xs text-zinc-500">loading…</li>
          )}
          {events && events.length === 0 && (
            <li className="text-xs text-zinc-500">no events.</li>
          )}
          {events?.map((ev) => (
            <li key={ev.id} className="text-[12px]">
              <p className="text-[10px] uppercase tracking-wider text-zinc-500">
                {ev.event_type} · {ev.actor_type}
                {ev.actor_id ? ` ${ev.actor_id}` : ""} ·{" "}
                {fmtRelative(ev.created_at)}
              </p>
              {ev.body && (
                <p className="mt-0.5 text-zinc-200 whitespace-pre-wrap">
                  {ev.body}
                </p>
              )}
            </li>
          ))}
        </ol>
      </section>

      <Link
        href="/cases"
        className="mt-8 inline-block text-[11px] uppercase tracking-wider text-zinc-400 hover:text-zinc-100"
      >
        $ ../cases
      </Link>
    </div>
  );
}
