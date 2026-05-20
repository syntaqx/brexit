"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn, fmtRelative } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface Notification {
  id: number;
  category: string;
  severity: "info" | "success" | "warning" | "danger" | string;
  subject: string;
  body?: string;
  link_href?: string;
  related_subject?: string;
  related_id?: string;
  read_at?: string;
  created_at: string;
}

const SEVERITY_DOT: Record<string, string> = {
  info: "bg-sky-500",
  success: "bg-emerald-500",
  warning: "bg-amber-500",
  danger: "bg-red-500",
};

export default function NotificationsPage() {
  const [items, setItems] = useState<Notification[] | null>(null);
  const [unread, setUnread] = useState<number>(0);
  const [error, setError] = useState<string | null>(null);
  const [showUnread, setShowUnread] = useState(false);

  function refresh() {
    const q = new URLSearchParams();
    if (showUnread) q.set("unread_only", "true");
    q.set("limit", "100");
    apiFetch<{ notifications: Notification[]; unread_count: number }>(
      `/v1/notifications?${q}`,
    )
      .then((r) => {
        setItems(r.notifications);
        setUnread(r.unread_count);
      })
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }

  useEffect(refresh, [showUnread]);

  async function markRead(id: number) {
    try {
      await apiFetch(`/v1/notifications/${id}/read`, { method: "POST" });
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  async function markAll() {
    try {
      await apiFetch("/v1/notifications/read-all", { method: "POST" });
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  if (error) return <p className="font-mono text-xs text-red-600">{error}</p>;

  return (
    <div className="mx-auto max-w-3xl">
      <header className="flex items-baseline justify-between">
        <div>
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            inbox
          </p>
          <h1 className="mt-1 text-2xl font-medium tracking-tight">
            notifications
          </h1>
          <p className="mt-1 font-mono text-[11px] text-zinc-500">
            {unread} unread
          </p>
        </div>
        <div className="flex gap-1">
          <button
            type="button"
            onClick={() => setShowUnread((v) => !v)}
            className="rounded-md border border-zinc-200 px-2.5 py-1 font-mono text-[11px] uppercase hover:bg-zinc-50 dark:border-zinc-800 dark:hover:bg-zinc-900"
          >
            {showUnread ? "show all" : "unread only"}
          </button>
          {unread > 0 && (
            <button
              type="button"
              onClick={markAll}
              className="rounded-md bg-zinc-900 px-2.5 py-1 font-mono text-[11px] uppercase text-zinc-50 hover:bg-zinc-800 dark:bg-zinc-50 dark:text-zinc-950"
            >
              mark all read
            </button>
          )}
        </div>
      </header>

      <PrototypeNote tone="partial" className="mt-4">
        notifications come from the real in-app inbox. email/sms/slack/push
        dispatchers exist as ports with sandbox adapters; per-channel delivery
        preferences are not surfaced in the UI.
      </PrototypeNote>

      <ul className="mt-6 divide-y divide-zinc-100 rounded-lg border border-zinc-200 dark:divide-zinc-900 dark:border-zinc-900">
        {items === null && (
          <li className="p-6 text-center font-mono text-xs text-zinc-500">
            loading…
          </li>
        )}
        {items && items.length === 0 && (
          <li className="p-6 text-center font-mono text-xs text-zinc-500">
            inbox zero.
          </li>
        )}
        {items?.map((n) => {
          const isUnread = !n.read_at;
          return (
            <li
              key={n.id}
              className={cn(
                "flex items-start gap-3 px-4 py-3",
                isUnread && "bg-zinc-50/60 dark:bg-zinc-900/30",
              )}
            >
              <span
                className={cn(
                  "mt-1.5 inline-block h-1.5 w-1.5 rounded-full",
                  SEVERITY_DOT[n.severity] ?? "bg-zinc-400",
                )}
              />
              <div className="min-w-0 flex-1">
                <div className="flex items-baseline justify-between gap-3">
                  <p className="truncate text-sm font-medium tracking-tight">
                    {n.subject}
                  </p>
                  <span className="shrink-0 font-mono text-[10px] text-zinc-500">
                    {fmtRelative(n.created_at)}
                  </span>
                </div>
                {n.body && (
                  <p className="mt-0.5 text-sm text-zinc-600 dark:text-zinc-400">
                    {n.body}
                  </p>
                )}
                <div className="mt-1.5 flex items-center justify-between gap-2">
                  <p className="font-mono text-[10px] uppercase text-zinc-500">
                    {n.category}
                    {n.related_subject &&
                      ` · ${n.related_subject}${n.related_id ? "/" + n.related_id : ""}`}
                  </p>
                  {isUnread && (
                    <button
                      type="button"
                      onClick={() => markRead(n.id)}
                      className="font-mono text-[10px] uppercase text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      mark read
                    </button>
                  )}
                </div>
              </div>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
