"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useState } from "react";

import {
  apiFetch,
  buildImpersonationHandoffURL,
  recordActiveImpersonation,
  startImpersonation,
} from "@/lib/api";
import { useHasRole, useOperator } from "@/lib/role-context";
import { cn } from "@/lib/ui";

interface Entity {
  id: string;
  legal_name: string;
  dba?: string;
  country: string;
  entity_type: string;
  is_primary: boolean;
  card_count: number;
}

interface Member {
  user_id: string;
  email: string;
  name?: string;
  customer_role: string;
  status: string;
}

interface Case {
  id: string;
  subject: string;
  status: string;
  priority: string;
  created_at: string;
}

interface Profile {
  customer: {
    id: string;
    legal_name: string;
    primary_domain?: string;
    lifecycle_stage: string;
    health_score?: number | null;
    credit_limit_minor?: number | null;
    credit_currency?: string;
    created_at?: string;
  };
  entities: Entity[];
  members: Member[];
  cases: Case[];
  counts: {
    cards: number;
    open_cases: number;
    pending_approvals: number;
    applications: number;
  };
}

type Tab = "overview" | "entities" | "people" | "cases";

export default function CustomerProfilePage() {
  const params = useParams<{ id: string }>();
  const id = params.id;
  const [profile, setProfile] = useState<Profile | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>("overview");
  const [showImpersonate, setShowImpersonate] = useState(false);
  const canImpersonate = useHasRole("admin");
  const operator = useOperator();

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    apiFetch<Profile>(`/v1/admin/customers/${id}`)
      .then((p) => !cancelled && (setProfile(p), setLoading(false)))
      .catch((err) => {
        if (cancelled) return;
        setError(err?.message ?? "failed to load");
        setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [id]);

  if (loading) {
    return <p className="text-xs text-zinc-500">loading…</p>;
  }
  if (error || !profile) {
    return <p className="text-xs text-red-400">{error ?? "not found"}</p>;
  }

  const c = profile.customer;
  const credit =
    c.credit_limit_minor && c.credit_currency
      ? formatMoney(c.credit_limit_minor, c.credit_currency)
      : "-";

  return (
    <div className="space-y-6">
      <nav className="flex items-center gap-1 text-[10px] uppercase tracking-wider text-zinc-500">
        <Link href="/customers" className="hover:text-zinc-200">
          customers
        </Link>
        <span>/</span>
        <span className="text-zinc-300">{c.id}</span>
      </nav>

      <header className="flex flex-wrap items-start justify-between gap-4 border-b border-zinc-900 pb-4">
        <div>
          <h1 className="text-2xl font-semibold text-zinc-100">
            {c.legal_name}
          </h1>
          <p className="mt-1 text-xs text-zinc-500">
            {c.primary_domain ?? "no domain"} ·{" "}
            <span className="uppercase tracking-wider">
              {c.lifecycle_stage}
            </span>{" "}
            · since {c.created_at?.slice(0, 10) ?? "-"}
          </p>
          {canImpersonate && operator && (
            <button
              type="button"
              onClick={() => setShowImpersonate(true)}
              className="mt-3 inline-flex items-center gap-1.5 rounded-md border border-amber-700/60 bg-amber-950/40 px-2.5 py-1 text-[10px] uppercase tracking-wider text-amber-200 hover:bg-amber-900/60"
            >
              <span>$</span>
              <span>impersonate</span>
            </button>
          )}
        </div>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <Stat label="entities" value={profile.entities.length} />
          <Stat label="cards" value={profile.counts.cards} />
          <Stat
            label="open cases"
            value={profile.counts.open_cases}
            tone={profile.counts.open_cases > 0 ? "warn" : undefined}
          />
          <Stat label="credit" value={credit} mono />
        </div>
      </header>

      {showImpersonate && operator && (
        <ImpersonateModal
          customerID={c.id}
          customerName={c.legal_name}
          operatorEmail={operator.email}
          onClose={() => setShowImpersonate(false)}
        />
      )}

      <div className="flex gap-1 border-b border-zinc-900 text-xs">
        {(["overview", "entities", "people", "cases"] as Tab[]).map((t) => (
          <button
            key={t}
            type="button"
            onClick={() => setTab(t)}
            className={cn(
              "border-b-2 px-3 py-2 uppercase tracking-wider transition-colors",
              tab === t
                ? "border-zinc-100 text-zinc-100"
                : "border-transparent text-zinc-500 hover:text-zinc-200",
            )}
          >
            {t}
          </button>
        ))}
      </div>

      {tab === "overview" && <OverviewTab profile={profile} />}
      {tab === "entities" && <EntitiesTab entities={profile.entities} />}
      {tab === "people" && <PeopleTab members={profile.members} />}
      {tab === "cases" && <CasesTab cases={profile.cases} />}
    </div>
  );
}

function OverviewTab({ profile }: { profile: Profile }) {
  const c = profile.customer;
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Section title="customer">
        <Field label="id" value={c.id} mono />
        <Field label="legal name" value={c.legal_name} />
        <Field label="primary domain" value={c.primary_domain ?? "-"} />
        <Field label="lifecycle stage" value={c.lifecycle_stage} />
        <Field label="health score" value={c.health_score ?? "-"} />
        <Field
          label="credit limit"
          value={
            c.credit_limit_minor && c.credit_currency
              ? formatMoney(c.credit_limit_minor, c.credit_currency)
              : "-"
          }
          mono
        />
      </Section>
      <Section title="counts">
        <Field label="entities" value={profile.entities.length} mono />
        <Field label="users" value={profile.members.length} mono />
        <Field label="cards" value={profile.counts.cards} mono />
        <Field label="open cases" value={profile.counts.open_cases} mono />
        <Field
          label="pending approvals"
          value={profile.counts.pending_approvals}
          mono
        />
        <Field label="applications" value={profile.counts.applications} mono />
      </Section>
    </div>
  );
}

function EntitiesTab({ entities }: { entities: Entity[] }) {
  if (entities.length === 0) {
    return <p className="text-xs text-zinc-500">no entities.</p>;
  }
  return (
    <div className="overflow-hidden rounded border border-zinc-900">
      <table className="w-full text-xs">
        <thead className="bg-zinc-950/80 text-[10px] uppercase tracking-wider text-zinc-500">
          <tr>
            <th className="px-3 py-2 text-left font-normal">entity</th>
            <th className="px-3 py-2 text-left font-normal">type</th>
            <th className="px-3 py-2 text-left font-normal">country</th>
            <th className="px-3 py-2 text-right font-normal">cards</th>
          </tr>
        </thead>
        <tbody>
          {entities.map((e) => (
            <tr key={e.id} className="border-t border-zinc-900">
              <td className="px-3 py-2">
                <div className="leading-tight">
                  <span className="font-medium text-zinc-100">
                    {e.legal_name}
                  </span>
                  {e.is_primary && (
                    <span className="ml-1.5 rounded border border-zinc-700 px-1 py-0.5 text-[9px] uppercase tracking-wider text-zinc-400">
                      primary
                    </span>
                  )}
                  {e.dba && (
                    <span className="block text-[10px] text-zinc-500">
                      dba {e.dba}
                    </span>
                  )}
                  <span className="block text-[10px] font-mono text-zinc-600">
                    {e.id}
                  </span>
                </div>
              </td>
              <td className="px-3 py-2 uppercase tracking-wider text-zinc-400">
                {e.entity_type}
              </td>
              <td className="px-3 py-2 text-zinc-400">{e.country}</td>
              <td className="px-3 py-2 text-right tabular-nums text-zinc-200">
                {e.card_count}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function PeopleTab({ members }: { members: Member[] }) {
  if (members.length === 0) {
    return <p className="text-xs text-zinc-500">no members.</p>;
  }
  return (
    <div className="overflow-hidden rounded border border-zinc-900">
      <table className="w-full text-xs">
        <thead className="bg-zinc-950/80 text-[10px] uppercase tracking-wider text-zinc-500">
          <tr>
            <th className="px-3 py-2 text-left font-normal">user</th>
            <th className="px-3 py-2 text-left font-normal">role</th>
            <th className="px-3 py-2 text-left font-normal">status</th>
          </tr>
        </thead>
        <tbody>
          {members.map((m) => (
            <tr key={m.user_id} className="border-t border-zinc-900">
              <td className="px-3 py-2">
                <span className="text-zinc-100">{m.email}</span>
                {m.name && (
                  <span className="block text-[10px] text-zinc-500">
                    {m.name}
                  </span>
                )}
              </td>
              <td className="px-3 py-2 uppercase tracking-wider text-zinc-300">
                {m.customer_role}
              </td>
              <td className="px-3 py-2 text-zinc-400">{m.status}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function CasesTab({ cases }: { cases: Case[] }) {
  if (cases.length === 0) {
    return <p className="text-xs text-zinc-500">no cases.</p>;
  }
  return (
    <div className="space-y-1">
      {cases.map((c) => (
        <Link
          key={c.id}
          href={`/cases/${c.id}`}
          className="flex items-center justify-between rounded border border-zinc-900 bg-black/40 px-3 py-2 hover:border-zinc-700 hover:bg-zinc-900/40"
        >
          <div className="min-w-0">
            <p className="truncate text-xs text-zinc-100">{c.subject}</p>
            <p className="text-[10px] font-mono text-zinc-600">{c.id}</p>
          </div>
          <div className="ml-3 flex items-center gap-2 text-[10px] uppercase tracking-wider">
            <span
              className={cn(
                "rounded border px-1.5 py-0.5",
                c.status === "open" || c.status === "pending"
                  ? "border-amber-700/40 bg-amber-950/40 text-amber-300"
                  : "border-zinc-800 bg-zinc-900 text-zinc-400",
              )}
            >
              {c.status}
            </span>
            <span className="text-zinc-500">{c.priority}</span>
          </div>
        </Link>
      ))}
    </div>
  );
}

// --- helpers ----------------------------------------------------------

function Stat({
  label,
  value,
  tone,
  mono,
}: {
  label: string;
  value: string | number;
  tone?: "warn";
  mono?: boolean;
}) {
  return (
    <div className="rounded border border-zinc-900 bg-black/40 px-3 py-2">
      <p className="text-[10px] uppercase tracking-wider text-zinc-500">
        {label}
      </p>
      <p
        className={cn(
          "text-base tabular-nums",
          mono && "font-mono text-sm",
          tone === "warn" ? "text-amber-300" : "text-zinc-100",
        )}
      >
        {value}
      </p>
    </div>
  );
}

function Section({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section className="rounded border border-zinc-900 bg-black/40">
      <h2 className="border-b border-zinc-900 px-3 py-2 text-[10px] uppercase tracking-wider text-zinc-500">
        {title}
      </h2>
      <dl className="divide-y divide-zinc-900 text-xs">{children}</dl>
    </section>
  );
}

function Field({
  label,
  value,
  mono,
}: {
  label: string;
  value: string | number;
  mono?: boolean;
}) {
  return (
    <div className="flex items-center justify-between gap-3 px-3 py-2">
      <dt className="text-[10px] uppercase tracking-wider text-zinc-500">
        {label}
      </dt>
      <dd className={cn("text-zinc-200", mono && "font-mono tabular-nums")}>
        {value}
      </dd>
    </div>
  );
}

function formatMoney(minor: number, currency: string): string {
  const value = minor / 100;
  try {
    return new Intl.NumberFormat("en-US", {
      style: "currency",
      currency,
      maximumFractionDigits: 0,
    }).format(value);
  } catch {
    return `${value} ${currency}`;
  }
}

function ImpersonateModal({
  customerID,
  customerName,
  operatorEmail,
  onClose,
}: {
  customerID: string;
  customerName: string;
  operatorEmail: string;
  onClose: () => void;
}) {
  const [reason, setReason] = useState("");
  const [label, setLabel] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!reason.trim()) {
      setError("a reason is required for the audit log.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const res = await startImpersonation({
        customerID,
        reason: reason.trim(),
        label: label.trim() || undefined,
      });
      recordActiveImpersonation({
        token_id: res.token_id,
        customer_id: res.customer_id,
        customer_name: customerName,
        label: res.label,
        started_at: new Date().toISOString(),
      });
      const url = buildImpersonationHandoffURL({
        token: res.plaintext,
        tokenID: res.token_id,
        operatorEmail,
        customerID: res.customer_id,
        customerName,
        label: res.label,
      });
      window.open(url, "_blank", "noopener,noreferrer");
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed to start");
      setBusy(false);
    }
  }

  return (
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/70 p-4"
      onClick={onClose}
    >
      <form
        onSubmit={submit}
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md space-y-4 rounded border border-amber-700/60 bg-zinc-950 p-5 font-mono text-xs text-zinc-200 shadow-2xl"
      >
        <header>
          <h2 className="text-sm font-semibold text-amber-200">
            $ impersonate
          </h2>
          <p className="mt-1 text-[11px] text-zinc-500">
            mint a customer-scoped bearer for {customerName} and open the
            customer app in a new tab. start + stop are audited; the token stays
            owned by you ({operatorEmail}).
          </p>
        </header>

        <label className="block">
          <span className="text-[10px] uppercase tracking-wider text-zinc-500">
            reason (required)
          </span>
          <textarea
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            rows={3}
            required
            placeholder="case CS-1234 - customer reports cards page is blank"
            className="mt-1 w-full rounded border border-zinc-800 bg-black/60 px-2 py-1.5 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-amber-700 focus:outline-none"
          />
        </label>

        <label className="block">
          <span className="text-[10px] uppercase tracking-wider text-zinc-500">
            label (optional)
          </span>
          <input
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            placeholder="cs-1234"
            className="mt-1 w-full rounded border border-zinc-800 bg-black/60 px-2 py-1.5 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-amber-700 focus:outline-none"
          />
        </label>

        {error && (
          <p className="rounded border border-red-900/60 bg-red-950/40 px-2 py-1.5 text-[11px] text-red-300">
            {error}
          </p>
        )}

        <div className="flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="rounded border border-zinc-800 px-3 py-1.5 text-[10px] uppercase tracking-wider text-zinc-400 hover:bg-zinc-900"
          >
            cancel
          </button>
          <button
            type="submit"
            disabled={busy}
            className="rounded border border-amber-700/60 bg-amber-950/40 px-3 py-1.5 text-[10px] uppercase tracking-wider text-amber-200 hover:bg-amber-900/60 disabled:opacity-50"
          >
            {busy ? "minting…" : "open as customer"}
          </button>
        </div>
      </form>
    </div>
  );
}
