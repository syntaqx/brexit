import Link from "next/link";

// Sudo's 404 lives inside (authed) so the sidebar + chrome still
// render. Without this, Next.js falls back to its top-level not-found
// page, which kills the in-app layout (the page renders chromeless on
// a black background and the browser back-stack can land you in a
// loop trying to leave it).
export default function SudoAuthedNotFound() {
  return (
    <div className="mx-auto max-w-xl py-16">
      <p className="font-mono text-[10px] uppercase tracking-wider text-zinc-600">
        404
      </p>
      <h1 className="mt-2 font-mono text-xl text-zinc-100">no such route.</h1>
      <p className="mt-2 font-mono text-xs text-zinc-500">
        the page you were looking for doesn&rsquo;t exist (or your role
        can&rsquo;t see it).
      </p>
      <div className="mt-6 flex gap-2 font-mono text-[11px]">
        <Link
          href="/"
          className="rounded border border-zinc-800 px-3 py-1.5 uppercase tracking-wider text-zinc-300 hover:bg-zinc-900"
        >
          $ ops home
        </Link>
        <Link
          href="/customers"
          className="rounded border border-zinc-900 px-3 py-1.5 uppercase tracking-wider text-zinc-500 hover:bg-zinc-900 hover:text-zinc-200"
        >
          $ customers
        </Link>
      </div>
    </div>
  );
}
