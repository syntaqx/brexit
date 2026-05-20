"use client";

import { Suspense, useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";

import { persistToken, ssoExchange } from "@/lib/api";

// Operator sign-in.
//
// This is a prototype. There is no production deploy of Brexit, no
// sponsor bank, and no real operator identity provider. The local
// SSO adapter (`code="local:<email>"`) is the only sign-in mechanism
// that exists. In production this surface would sit behind WorkOS +
// Cloudflare Access
// posture a real deploy would adopt, but none of that is wired here
// and nothing on this page should be read as claiming otherwise.
//
// Seeded operators are listed inline so this page doubles as the
// "what other operator accounts exist" reference after sign-out.

interface Persona {
  email: string;
  name: string;
  role: string;
  scenario: string;
}

const OPERATORS: Persona[] = [
  {
    email: "ops+admin@brexit.dev",
    name: "Operator (admin)",
    role: "admin",
    scenario:
      "Full ops + CRM access. Can impersonate any customer, switch adapters, resolve cases, inject mock events.",
  },
  {
    email: "ops+ops@brexit.dev",
    name: "Operator (ops)",
    role: "ops",
    scenario:
      "Money-movement queues: fraud, disputes, applications, adapter overrides. No CRM editing surfaces.",
  },
  {
    email: "ops+crm@brexit.dev",
    name: "Operator (crm)",
    role: "crm",
    scenario:
      "Pipeline, customers, contacts, cases, activities, notes. No fraud / adapter / impersonation surfaces.",
  },
  {
    email: "ops+viewer@brexit.dev",
    name: "Operator (viewer)",
    role: "viewer",
    scenario:
      "Read-only access to operator surfaces. Good for the public-demo view of Sudo without exposing destructive actions.",
  },
];

const CUSTOMER_SIGNIN_URL =
  process.env.NEXT_PUBLIC_CUSTOMER_SIGNIN_URL ??
  "http://localhost:3000/app/sign-in";

const MARKETING_URL =
  process.env.NEXT_PUBLIC_MARKETING_URL ?? "http://localhost:3000";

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
        code: `local:${addr}`,
        redirectUri:
          typeof window !== "undefined" ? window.location.origin : "",
      });
      persistToken(result.token.plaintext);
      router.push("/");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(null);
    }
  }

  return (
    <main className="mx-auto flex min-h-screen max-w-3xl flex-col gap-10 px-6 py-16 font-mono text-zinc-100">
      <header className="flex items-center justify-between gap-4 text-xs">
        <a href={MARKETING_URL} className="text-zinc-500 hover:text-zinc-200">
          ← brexit.dev
        </a>
        <div
          role="tablist"
          aria-label="sign-in surface"
          className="inline-flex items-center rounded-full border border-zinc-800 p-0.5"
        >
          <a
            role="tab"
            aria-selected="false"
            href={CUSTOMER_SIGNIN_URL}
            className="rounded-full px-3 py-1 text-zinc-500 hover:text-zinc-200"
          >
            customer
          </a>
          <span
            role="tab"
            aria-selected="true"
            className="rounded-full bg-zinc-50 px-3 py-1 text-zinc-950"
          >
            operator
          </span>
        </div>
      </header>

      <div className="flex flex-col gap-3">
        <span className="w-fit rounded-full border border-zinc-800 px-3 py-1 text-xs uppercase tracking-wider text-zinc-500">
          sudo.brexit.dev · operator sign-in
        </span>
        <h1 className="text-3xl font-medium tracking-tight">
          $ <span className="text-zinc-500">sudo</span> auth
        </h1>
        <p className="max-w-2xl text-sm text-zinc-400">
          This is a prototype. Sign-in is the local SSO adapter. Pick a seeded
          operator below or type any other email to find-or-create one. There is
          no production deploy of Brexit; if there were, this host would sit
          behind Cloudflare Access + Google Workspace SSO. Either way, the
          operator cookie is scoped to{" "}
          <span className="text-zinc-200">sudo.brexit.dev</span> and never
          shares a scope with the customer cookie on{" "}
          <span className="text-zinc-200">app.brexit.dev</span>.
        </p>
      </div>

      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (email.trim()) void submit(email.trim());
        }}
        className="flex flex-col gap-3 rounded-lg border border-zinc-800 p-4"
      >
        <label className="text-xs uppercase tracking-wider text-zinc-500">
          custom email
        </label>
        <div className="flex gap-2">
          <input
            type="email"
            placeholder="ops+you@brexit.dev"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            className="flex-1 rounded-md border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm outline-none focus:border-zinc-600"
          />
          <button
            type="submit"
            disabled={!!loading || !email.trim()}
            className="inline-flex items-center justify-center rounded-md border border-zinc-800 px-4 py-2 text-xs hover:bg-zinc-900 disabled:opacity-50"
          >
            {loading === email.trim() ? "signing in…" : "sign in →"}
          </button>
        </div>
      </form>

      <div className="flex flex-col gap-3">
        <span className="text-xs uppercase tracking-wider text-zinc-500">
          seeded operators
        </span>
        <ul className="grid grid-cols-1 gap-px overflow-hidden rounded-lg border border-zinc-800 bg-zinc-800 sm:grid-cols-2">
          {OPERATORS.map((p) => (
            <li key={p.email} className="flex flex-col gap-3 bg-zinc-950 p-5">
              <span className="font-medium tracking-tight text-zinc-100">
                {p.name}{" "}
                <span className="text-[10px] uppercase text-zinc-500">
                  {p.role}
                </span>
              </span>
              <p className="text-sm text-zinc-400">{p.scenario}</p>
              <div className="mt-auto flex items-center justify-between gap-3 pt-2">
                <span className="truncate text-xs text-zinc-500">
                  {p.email}
                </span>
                <button
                  type="button"
                  onClick={() => void submit(p.email)}
                  disabled={!!loading}
                  className="inline-flex shrink-0 items-center rounded-md border border-zinc-800 px-3 py-1.5 text-xs hover:bg-zinc-900 disabled:opacity-50"
                >
                  {loading === p.email ? "…" : "sign in →"}
                </button>
              </div>
            </li>
          ))}
        </ul>
      </div>

      {error && <p className="text-xs text-red-400">{error}</p>}

      <p className="text-xs text-zinc-500">
        not a real fintech · prototype · no production deploy exists
      </p>
    </main>
  );
}
