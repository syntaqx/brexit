"use client";

import { Suspense, useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import Link from "next/link";

import {
  clearImpersonation,
  clearMe,
  clearScope,
  persistImpersonation,
  persistToken,
} from "@/lib/api";

// /app/impersonate - receiver for the Sudo "$ impersonate" handoff.
//
// Sudo mints an operator-issued, customer-scoped bearer token via
// POST /v1/admin/impersonate/{customer_id} and opens this page in a
// new tab with the token + metadata in the query string. We persist
// the token to the customer cookie (replacing any prior session) and
// stash the impersonation metadata in localStorage so the (authed)
// layout knows to render the persistent banner.
//
// Expected query parameters (all required except sudo_return_url):
//   token            bearer plaintext
//   token_id         id of the token (used by the "stop" button to
//                    call DELETE /v1/admin/impersonate/{token_id})
//   operator         operator email (display only)
//   customer         customer id
//   customer_name    customer legal name (display only)
//   label            optional label set by the operator
//   sudo_return_url  optional URL the "stop" button returns to;
//                    defaults to the configured sudo origin
//
// The page itself renders nothing useful - it persists state and
// redirects to /app/dashboard.

export default function ImpersonateReceiverPage() {
  return (
    <Suspense fallback={null}>
      <Receiver />
    </Suspense>
  );
}

function Receiver() {
  const router = useRouter();
  const params = useSearchParams();
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const token = params.get("token");
    const tokenID = params.get("token_id");
    const operator = params.get("operator");
    const customer = params.get("customer");
    if (!token || !tokenID || !operator || !customer) {
      setError(
        "missing handoff parameters - open this page from sudo's impersonate action.",
      );
      return;
    }
    // Drop any existing user-side session so the cached principal and
    // scope can't bleed into the impersonated context. We persist the
    // new token last so the dashboard bootstrap reads it cleanly.
    clearMe();
    clearScope();
    clearImpersonation();
    persistImpersonation({
      token_id: tokenID,
      operator_email: operator,
      customer_id: customer,
      customer_name: params.get("customer_name") ?? undefined,
      label: params.get("label") ?? undefined,
      sudo_return_url: params.get("sudo_return_url") ?? undefined,
      started_at: new Date().toISOString(),
    });
    persistToken(token);
    router.replace("/app/dashboard");
  }, [params, router]);

  return (
    <main className="mx-auto max-w-md px-6 py-16 font-mono text-sm text-zinc-500">
      {error ? (
        <>
          <p className="text-amber-600 dark:text-amber-400">{error}</p>
          <p className="mt-4">
            <Link href="/app/sign-in" className="underline">
              ← back to sign-in
            </Link>
          </p>
        </>
      ) : (
        <p>handing off impersonation session…</p>
      )}
    </main>
  );
}
