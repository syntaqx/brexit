"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";
import { cn } from "@/lib/ui";
import { PrototypeNote } from "@/app/_components/prototype-note";

interface Member {
  user_id: string;
  email: string;
  name?: string;
  customer_role: string;
  status: string;
  accepted_at?: string;
  entities: number;
}

const ROLES = [
  { v: "admin", label: "admin" },
  { v: "manager", label: "manager" },
  { v: "employee", label: "employee" },
  { v: "bookkeeper", label: "bookkeeper" },
];

const ROLE_TONE: Record<string, string> = {
  owner:
    "bg-violet-50 text-violet-700 dark:bg-violet-950/40 dark:text-violet-300",
  admin: "bg-sky-50 text-sky-700 dark:bg-sky-950/40 dark:text-sky-300",
  manager:
    "bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300",
  employee: "bg-zinc-100 text-zinc-700 dark:bg-zinc-900 dark:text-zinc-300",
  bookkeeper:
    "bg-amber-50 text-amber-700 dark:bg-amber-950/40 dark:text-amber-300",
};

export default function MembersPage() {
  const [members, setMembers] = useState<Member[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [inviteOpen, setInviteOpen] = useState(false);
  const [inviteEmail, setInviteEmail] = useState("");
  const [inviteRole, setInviteRole] = useState<string>("employee");
  const [inviteBusy, setInviteBusy] = useState(false);
  const [inviteNote, setInviteNote] = useState<string | null>(null);

  function load() {
    apiFetch<{ members: Member[] }>("/v1/members")
      .then((r) => setMembers(r.members))
      .catch((e) => setError(e instanceof Error ? e.message : String(e)));
  }

  useEffect(() => {
    load();
  }, []);

  async function submitInvite(e: React.FormEvent) {
    e.preventDefault();
    setInviteBusy(true);
    setInviteNote(null);
    try {
      await apiFetch("/v1/members/invite", {
        method: "POST",
        body: JSON.stringify({ email: inviteEmail, role: inviteRole }),
      });
      setInviteNote(`invite queued for ${inviteEmail}`);
      setInviteEmail("");
      setInviteOpen(false);
      load();
    } catch (err) {
      setInviteNote(err instanceof Error ? err.message : String(err));
    } finally {
      setInviteBusy(false);
    }
  }

  if (error) return <p className="font-mono text-xs text-red-600">{error}</p>;
  if (!members)
    return <p className="font-mono text-xs text-zinc-500">loading…</p>;

  return (
    <div className="mx-auto max-w-5xl">
      <header className="flex items-baseline justify-between">
        <div>
          <p className="font-mono text-[11px] uppercase tracking-wider text-zinc-500">
            team
          </p>
          <h1 className="mt-1 text-2xl font-medium tracking-tight">
            {members.length} {members.length === 1 ? "member" : "members"}
          </h1>
        </div>
        <button
          type="button"
          onClick={() => setInviteOpen((v) => !v)}
          className="rounded-md bg-zinc-900 px-3 py-1.5 font-mono text-xs uppercase tracking-wider text-zinc-50 hover:bg-zinc-800 dark:bg-zinc-50 dark:text-zinc-950 dark:hover:bg-zinc-200"
        >
          + invite
        </button>
      </header>

      <PrototypeNote tone="partial" className="mt-4">
        roles map to real backend permission checks. per-entity access grants,
        SCIM provisioning, and SAML SSO group sync are wired through workos in
        the schema but the management screens stop here.
      </PrototypeNote>

      {inviteOpen && (
        <form
          onSubmit={submitInvite}
          className="mt-4 grid grid-cols-1 gap-3 rounded-lg border border-zinc-200 bg-zinc-50 p-4 dark:border-zinc-900 dark:bg-zinc-900/30 sm:grid-cols-[1fr_180px_auto]"
        >
          <div>
            <label className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
              email
            </label>
            <input
              type="email"
              required
              value={inviteEmail}
              onChange={(e) => setInviteEmail(e.target.value)}
              placeholder="person@yourdomain.com"
              className="mt-1 w-full rounded-md border border-zinc-200 bg-white px-2 py-1.5 text-sm dark:border-zinc-800 dark:bg-zinc-950"
            />
          </div>
          <div>
            <label className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
              role
            </label>
            <select
              value={inviteRole}
              onChange={(e) => setInviteRole(e.target.value)}
              className="mt-1 w-full rounded-md border border-zinc-200 bg-white px-2 py-1.5 text-sm dark:border-zinc-800 dark:bg-zinc-950"
            >
              {ROLES.map((r) => (
                <option key={r.v} value={r.v}>
                  {r.label}
                </option>
              ))}
            </select>
          </div>
          <div className="flex items-end gap-2">
            <button
              type="submit"
              disabled={inviteBusy}
              className="rounded-md bg-zinc-900 px-3 py-1.5 font-mono text-xs uppercase tracking-wider text-zinc-50 hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-50 dark:text-zinc-950 dark:hover:bg-zinc-200"
            >
              {inviteBusy ? "sending…" : "send invite"}
            </button>
            <button
              type="button"
              onClick={() => setInviteOpen(false)}
              className="rounded-md border border-zinc-200 px-2 py-1.5 font-mono text-xs uppercase tracking-wider text-zinc-600 hover:bg-white dark:border-zinc-800 dark:text-zinc-400 dark:hover:bg-zinc-950"
            >
              cancel
            </button>
          </div>
          <p className="col-span-full font-mono text-[10px] text-zinc-500">
            prototype: emails are not actually sent. an audit row is written and
            the invite is queued; in production this lands as a WorkOS invite
            via Resend.
          </p>
        </form>
      )}

      {inviteNote && (
        <p className="mt-3 font-mono text-[11px] text-emerald-700 dark:text-emerald-300">
          {inviteNote}
        </p>
      )}

      <div className="mt-6 overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-900">
        <table className="w-full text-sm">
          <thead className="bg-zinc-50 font-mono text-[10px] uppercase tracking-wider text-zinc-500 dark:bg-zinc-900/50">
            <tr>
              <Th>person</Th>
              <Th>role</Th>
              <Th>status</Th>
              <Th align="right">entities</Th>
              <Th align="right">joined</Th>
            </tr>
          </thead>
          <tbody className="divide-y divide-zinc-100 dark:divide-zinc-900">
            {members.map((m) => (
              <tr key={m.user_id}>
                <Td>
                  <p className="font-medium">{m.name || m.email}</p>
                  {m.name && (
                    <p className="font-mono text-[10px] text-zinc-500">
                      {m.email}
                    </p>
                  )}
                </Td>
                <Td>
                  <span
                    className={cn(
                      "inline-flex rounded-full px-2 py-0.5 font-mono text-[10px] uppercase",
                      ROLE_TONE[m.customer_role] ?? ROLE_TONE.employee,
                    )}
                  >
                    {m.customer_role}
                  </span>
                </Td>
                <Td>
                  <span className="font-mono text-[10px] uppercase text-zinc-500">
                    {m.status}
                  </span>
                </Td>
                <Td align="right">
                  <span className="font-mono tabular-nums text-zinc-600 dark:text-zinc-400">
                    {m.entities}
                  </span>
                </Td>
                <Td align="right">
                  <span className="font-mono text-[10px] text-zinc-500">
                    {m.accepted_at?.slice(0, 10) ?? "pending"}
                  </span>
                </Td>
              </tr>
            ))}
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
