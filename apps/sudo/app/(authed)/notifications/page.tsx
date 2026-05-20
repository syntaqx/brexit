"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtRelative } from "@/lib/ui";

interface Notification {
  id: string;
  subject: string;
  body?: string;
  severity?: "info" | "success" | "warning" | "danger" | string;
  category?: string;
  read_at?: string;
  created_at: string;
}

const SEVERITY_DOT: Record<string, string> = {
  info: "bg-sky-400",
  success: "bg-emerald-400",
  warning: "bg-amber-400",
  danger: "bg-red-400",
};

export default function NotificationsPage() {
  const [items, setItems] = useState<Notification[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [unreadOnly, setUnreadOnly] = useState(false);

  function refresh() {
    const q = new URLSearchParams();
    q.set("limit", "100");
    if (unreadOnly) q.set("unread_only", "true");
    apiFetch<{ notifications: Notification[] }>(`/v1/notifications?${q}`)
      .then((r) => setItems(r.notifications))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }

  useEffect(refresh, [unreadOnly]);

  async function markRead(id: string) {
    try {
      await apiFetch(`/v1/notifications/${id}/read`, { method: "POST" });
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  async function markAllRead() {
    try {
      await apiFetch(`/v1/notifications/read-all`, { method: "POST" });
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  if (error) return <p className="text-xs text-red-400">{error}</p>;

  return (
    <div className="max-w-4xl">
      <header className="flex items-baseline justify-between">
        <div>
          <p className="text-[10px] uppercase tracking-wider text-zinc-500">
            $ /system/inbox
          </p>
          <h1 className="mt-1 text-xl text-zinc-100">operator inbox</h1>
        </div>
        <div className="flex gap-2 text-[10px]">
          <button
            type="button"
            onClick={() => setUnreadOnly((v) => !v)}
            className={cn(
              "rounded px-2 py-1 uppercase",
              unreadOnly
                ? "bg-zinc-100 text-zinc-950"
                : "border border-zinc-900 text-zinc-500 hover:bg-zinc-900",
            )}
          >
            unread only
          </button>
          <button
            type="button"
            onClick={markAllRead}
            className="rounded border border-zinc-900 px-2 py-1 uppercase text-zinc-400 hover:bg-zinc-900"
          >
            mark all read
          </button>
        </div>
      </header>

      <ul className="mt-4 divide-y divide-zinc-900 overflow-hidden rounded border border-zinc-900">
        {items === null && (
          <li className="p-6 text-center text-xs text-zinc-500">loading…</li>
        )}
        {items && items.length === 0 && (
          <li className="p-6 text-center text-xs text-zinc-500">
            inbox is empty.
          </li>
        )}
        {items?.map((n) => (
          <li
            key={n.id}
            className={cn(
              "flex items-start gap-3 px-3 py-3 text-[12px] hover:bg-zinc-900/40",
              !n.read_at && "bg-zinc-900/20",
            )}
          >
            <span
              className={cn(
                "mt-1.5 inline-block size-2 shrink-0 rounded-full",
                SEVERITY_DOT[n.severity ?? "info"] ?? "bg-zinc-600",
              )}
            />
            <div className="min-w-0 flex-1">
              <p className="text-zinc-100">{n.subject}</p>
              {n.body && (
                <p className="mt-0.5 text-[11px] text-zinc-400">{n.body}</p>
              )}
              <p className="mt-1 text-[10px] text-zinc-500">
                {n.category ? `${n.category} · ` : ""}
                {fmtRelative(n.created_at)}
              </p>
            </div>
            {!n.read_at && (
              <button
                type="button"
                onClick={() => markRead(n.id)}
                className="shrink-0 text-[10px] uppercase tracking-wider text-zinc-500 hover:text-zinc-100"
              >
                mark read
              </button>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}
