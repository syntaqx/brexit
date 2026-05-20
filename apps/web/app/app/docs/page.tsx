// Docs root. Nextra integration will mount under this path; until then
// this is a static placeholder so the route exists.

import Link from "next/link";

export default function DocsHome() {
  return (
    <main className="mx-auto max-w-3xl px-6 py-16 font-sans">
      <h1 className="text-3xl font-medium tracking-tight">architecture</h1>
      <p className="mt-3 max-w-prose text-zinc-600 dark:text-zinc-400">
        The architecture narrative lives in the repo at{" "}
        <Link
          href="https://github.com/syntaqx/brexit/blob/main/README.md"
          className="font-mono text-zinc-950 underline underline-offset-4 dark:text-zinc-50"
        >
          README.md
        </Link>
        . This site will render it inline shortly.
      </p>
      <p className="mt-6 font-mono text-xs text-zinc-400">
        capability-port architecture · in-house ledger · sub-100ms auth hot path
      </p>
    </main>
  );
}
