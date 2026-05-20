"use client";

import { Suspense, useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import Link from "next/link";

import { persistMe, persistToken, ssoExchange } from "@/lib/api";

// Customer-surface sign-in. The local SSO adapter accepts
// code="local:<email>" and finds-or-creates the matching user; for
// the prototype that's the only mechanism we wire on app.brexit.dev.
// WorkOS-backed customer SSO will swap in behind the same endpoint
// without touching this page.
//
// We list every seeded persona inline so this page doubles as the
// "what other accounts exist" reference after sign-out. There is no
// separate playground page.

interface Persona {
  email: string;
  name: string;
  role: string;
  scenario: string;
}

const PERSONAS: Persona[] = [
  {
    email: "jane@acme-robotics.example",
    name: "Acme Robotics",
    role: "owner",
    scenario:
      "Series B SaaS. Multi-entity (US + UK), 50 employees, 6 months of seeded activity. Three cards, one Plaid-linked Chase account, KYC complete.",
  },
  {
    email: "demo+hilltop-owner@brexit.dev",
    name: "Hilltop Coffee Co",
    role: "owner",
    scenario:
      "Small business, single entity, strict spend controls. Pair with the +staff persona for approval-flow demos.",
  },
  {
    email: "demo+hilltop-staff@brexit.dev",
    name: "Hilltop Coffee Co",
    role: "employee",
    scenario:
      "Employee cardholder under Hilltop. Sees only their own cards; spend above policy threshold prompts the owner to approve.",
  },
  {
    email: "demo+lattice-owner@brexit.dev",
    name: "Lattice AI Labs",
    role: "owner",
    scenario: "Series A startup with project budgets and approval chains.",
  },
  {
    email: "demo+lattice-manager@brexit.dev",
    name: "Lattice AI Labs",
    role: "manager",
    scenario:
      "Manager role at Lattice. Can issue cards and approve within their entity, can't change company-level settings.",
  },
  {
    email: "demo+lattice-bookkeeper@brexit.dev",
    name: "Lattice AI Labs",
    role: "bookkeeper",
    scenario:
      "Bookkeeper role: read-only on cards/transactions, full access to accounting sync and exports.",
  },
  {
    email: "demo+globex-owner@brexit.dev",
    name: "Globex Holdings",
    role: "owner",
    scenario:
      "Sandbox tenant. Flip adapters per-capability via Sudo's adapter switcher and watch the platform behave differently in real time.",
  },
  {
    email: "demo+northwind-owner@brexit.dev",
    name: "Northwind Trading",
    role: "owner",
    scenario:
      "At-risk customer fixture. Seeded with declining health score, churn-risk flags, and open cases for the CRM demonstration.",
  },
];

const SUDO_SIGNIN_URL =
  process.env.NEXT_PUBLIC_SUDO_SIGNIN_URL ?? "https://sudo.brexit.dev/sign-in";

const MARKETING_URL =
  process.env.NEXT_PUBLIC_MARKETING_URL ?? "https://brexit.dev";

export default function SignInPage() {
  return (
    <Suspense fallback={null}>
      <SignInForm />
    </Suspense>
  );
}

function SignInForm() {
  const router = useRouter();
  const search = useSearchParams();
  const prefill = search.get("as") ?? "";
  const [email, setEmail] = useState(prefill);
  const [loading, setLoading] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (prefill) setEmail(prefill);
  }, [prefill]);

  async function submit(addr: string) {
    setLoading(addr);
    setError(null);
    try {
      const result = await ssoExchange({
        surface: "customers",
        code: `local:${addr}`,
        redirectUri:
          typeof window !== "undefined" ? window.location.origin : "",
      });
      persistToken(result.token.plaintext);
      persistMe({
        user_id: result.principal.user_id,
        email: result.principal.email,
        first_name: result.principal.first_name,
        last_name: result.principal.last_name,
        is_operator: result.principal.is_operator,
      });
      router.push("/app/dashboard");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(null);
    }
  }

  return (
    <main className="mx-auto flex min-h-screen max-w-3xl flex-col gap-10 px-6 py-16 font-sans">
      <header className="flex items-center justify-between gap-4">
        <Link
          href={MARKETING_URL}
          className="font-mono text-xs text-zinc-500 hover:text-zinc-950 dark:hover:text-zinc-50"
        >
          ← brexit.dev
        </Link>
        <div
          role="tablist"
          aria-label="sign-in surface"
          className="inline-flex items-center rounded-full border border-zinc-200 p-0.5 font-mono text-xs dark:border-zinc-800"
        >
          <span
            role="tab"
            aria-selected="true"
            className="rounded-full bg-zinc-950 px-3 py-1 text-zinc-50 dark:bg-zinc-50 dark:text-zinc-950"
          >
            customer
          </span>
          <a
            role="tab"
            aria-selected="false"
            href={SUDO_SIGNIN_URL}
            className="rounded-full px-3 py-1 text-zinc-500 hover:text-zinc-950 dark:hover:text-zinc-50"
          >
            operator
          </a>
        </div>
      </header>

      <div className="flex flex-col gap-3">
        <span className="w-fit rounded-full border border-zinc-200 px-3 py-1 font-mono text-xs uppercase tracking-wider text-zinc-500 dark:border-zinc-800">
          app.brexit.dev · customer sign-in
        </span>
        <h1 className="text-3xl font-medium tracking-tight">
          Sign in as a seeded persona
        </h1>
        <p className="max-w-2xl text-sm text-zinc-600 dark:text-zinc-400">
          Local SSO is enabled. Pick a persona below: the API exchanges{" "}
          <span className="font-mono text-xs">code=local:&lt;email&gt;</span>{" "}
          for a bearer token (find-or-create) and stores it in a host-only
          cookie. Type any other email to spin up a fresh user.
        </p>
      </div>

      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (email.trim()) void submit(email.trim());
        }}
        className="flex flex-col gap-3 rounded-lg border border-zinc-200 p-4 dark:border-zinc-800"
      >
        <label className="font-mono text-xs uppercase tracking-wider text-zinc-500">
          custom email
        </label>
        <div className="flex gap-2">
          <input
            type="email"
            placeholder="you@example.com"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            className="flex-1 rounded-md border border-zinc-200 bg-white px-3 py-2 font-mono text-sm outline-none focus:border-zinc-400 dark:border-zinc-800 dark:bg-zinc-950 dark:focus:border-zinc-600"
          />
          <button
            type="submit"
            disabled={!!loading || !email.trim()}
            className="inline-flex items-center justify-center rounded-md border border-zinc-200 px-4 py-2 font-mono text-xs hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:hover:bg-zinc-900"
          >
            {loading === email.trim() ? "signing in…" : "sign in →"}
          </button>
        </div>
      </form>

      <div className="flex flex-col gap-3">
        <span className="font-mono text-xs uppercase tracking-wider text-zinc-500">
          seeded customers
        </span>
        <ul className="grid grid-cols-1 gap-px overflow-hidden rounded-lg border border-zinc-200 bg-zinc-200 sm:grid-cols-2 dark:border-zinc-800 dark:bg-zinc-800">
          {PERSONAS.map((p) => (
            <li
              key={p.email}
              className="flex flex-col gap-3 bg-white p-5 dark:bg-zinc-950"
            >
              <div className="flex items-baseline justify-between gap-3">
                <span className="font-medium tracking-tight">
                  {p.name}{" "}
                  <span className="font-mono text-[10px] uppercase text-zinc-500">
                    {p.role}
                  </span>
                </span>
              </div>
              <p className="text-sm text-zinc-600 dark:text-zinc-400">
                {p.scenario}
              </p>
              <div className="mt-auto flex items-center justify-between gap-3 pt-2">
                <span className="truncate font-mono text-xs text-zinc-500">
                  {p.email}
                </span>
                <button
                  type="button"
                  onClick={() => void submit(p.email)}
                  disabled={!!loading}
                  className="inline-flex shrink-0 items-center rounded-md border border-zinc-200 px-3 py-1.5 font-mono text-xs hover:bg-zinc-50 disabled:opacity-50 dark:border-zinc-800 dark:hover:bg-zinc-900"
                >
                  {loading === p.email ? "…" : "sign in →"}
                </button>
              </div>
            </li>
          ))}
        </ul>
      </div>

      {error && (
        <p className="font-mono text-xs text-red-600 dark:text-red-400">
          {error}
        </p>
      )}

      <p className="font-mono text-xs text-zinc-400">
        not a real fintech · no sponsor bank · no money transmitter licenses
      </p>
    </main>
  );
}
