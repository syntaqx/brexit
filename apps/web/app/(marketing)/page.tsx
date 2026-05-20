import Link from "next/link";

import { Wordmark } from "@/app/_components/wordmark";

// Brexit apex marketing page.
//
// Tone borrows the layout language of a modern corporate-fintech
// homepage - oversized display type, soft accent bands, vendor strip,
// numbers ribbon, dark "get started" footer - without claiming to be
// a real financial product. Every capability blurb is honest about
// the prototype's actual posture: local-first by default, with
// sandbox adapters wired for the latency-critical surfaces (cards,
// banking, KYC) and the rest scaffolded enough to demonstrate shape.
//
// If a sentence on this page would read as overpromising on a
// portfolio, rewrite it. The point of the page is to make the
// architecture credible, not to imply Brexit is a product.

const SUDO_SIGNIN_URL =
  process.env.NEXT_PUBLIC_SUDO_SIGNIN_URL ?? "https://sudo.brexit.dev/sign-in";

const VENDORS = [
  "lithic",
  "increase",
  "plaid",
  "persona",
  "mindee",
  "quickbooks",
  "workos",
  "cloudflare",
];

const CAPABILITIES = [
  {
    tag: "money movement",
    name: "corporate cards",
    blurb:
      "Virtual + physical cards, sub-100ms authorization budget, single-writer ledger holds. Local issuer by default; flip BREXIT_CARDS to lithic-sandbox to drive real Lithic auths.",
    accent: "bg-amber-50 dark:bg-amber-950/30",
  },
  {
    tag: "money movement",
    name: "banking",
    blurb:
      "ACH and wire shaped against the Increase API surface. Local rails settle instantly; the same code paths run unchanged against the Increase sandbox. RTP is on the roadmap, not yet wired.",
    accent: "bg-emerald-50 dark:bg-emerald-950/30",
  },
  {
    tag: "money movement",
    name: "bank linking",
    blurb:
      "Plaid-shaped Linker port. Local adapter seeds 60d of plausible transactions; the Plaid sandbox adapter drops in with one env var swap.",
    accent: "bg-sky-50 dark:bg-sky-950/30",
  },
  {
    tag: "spend platform",
    name: "bill pay",
    blurb:
      "Upload-or-API intake (OCR via Mindee adapter), approval chains via the generic approvals engine, vendor records, scheduled payment via the banking rails. Email-to-bill ingestion and check/virtual-card rails are scaffolded but not yet wired.",
    accent: "bg-violet-50 dark:bg-violet-950/30",
  },
  {
    tag: "spend platform",
    name: "expense management",
    blurb:
      "Receipt submission with manual transaction linking, in-house policy engine evaluated in the auth hot path, approval thresholds that fire real workflows. Receipt-to-transaction auto-match and reimbursement payout are on the roadmap.",
    accent: "bg-rose-50 dark:bg-rose-950/30",
  },
  {
    tag: "spend platform",
    name: "accounting sync",
    blurb:
      "QuickBooks-shaped Sync port with per-customer connection state. Local adapter persists journal entries to a fake QBO; the real adapter calls /v3 unchanged.",
    accent: "bg-teal-50 dark:bg-teal-950/30",
  },
  {
    tag: "in-house engines",
    name: "fraud decisioning",
    blurb:
      "Explainable feature-based scorer, runs inside the auth budget, every decision streams into an operator-reviewable queue with the signal breakdown.",
    accent: "bg-orange-50 dark:bg-orange-950/30",
  },
  {
    tag: "in-house engines",
    name: "merchant enrichment",
    blurb:
      "Exact -> prefix -> substring match against an in-house canonical merchant DB, operator endpoints for alias curation. A dedicated training UI in Sudo is on the roadmap; today operators curate via the API.",
    accent: "bg-lime-50 dark:bg-lime-950/30",
  },
  {
    tag: "in-house engines",
    name: "credit underwriting",
    blurb:
      "Reads linked bank data and produces a tiered decision with reasoning. A/B/C/D/decline based on the section 12.4 formula with industry + stage multipliers. Continuous re-evaluation against fresh bank data is on the roadmap.",
    accent: "bg-fuchsia-50 dark:bg-fuchsia-950/30",
  },
];

const NUMBERS = [
  { value: "< 100ms", label: "p99 auth-path budget" },
  { value: "8", label: "vendor adapters ready" },
  { value: "8", label: "seeded demo personas" },
  { value: "100%", label: "in-house double-entry ledger" },
];

const ARCHITECTURE_PRINCIPLES = [
  {
    title: "Capability-port architecture",
    body: "Every external dependency lives behind a domain-shaped interface. Local, sandbox, and production adapters all implement the same port and are independently selectable per-customer per-capability.",
    sample: [
      "// internal/ports/cards/cards.go",
      "type Issuer interface {",
      "    CreateCard(ctx, req) (*Card, error)",
      "    Authorize(ctx, auth) (Decision, error)",
      "    ...",
      "}",
    ],
  },
  {
    title: "Three-tier adapter model",
    body: "local · sandbox · production. Most capabilities ship with all three already scaffolded; the sandbox + production tiers are the same code with different env vars.",
    sample: [
      "BREXIT_CARDS=local            # default",
      "BREXIT_CARDS=lithic-sandbox   # opt in",
      "BREXIT_CARDS=lithic-production # gated",
    ],
  },
  {
    title: "The authorization hot path",
    body: "Card resolve → status checks → fraud score → policy → velocity → ledger hold, serialized per-account via SELECT FOR UPDATE. Sub-100ms p99 target end-to-end.",
    sample: [
      "// internal/domain/auth_engine",
      "decision, err := engine.Authorize(ctx, AuthInput{",
      "    CardID:        cardID,",
      "    AmountMinor:   amount,",
      "    MerchantMCC:   mcc,",
      "})",
    ],
  },
  {
    title: "In-house engines for the differentiators",
    body: "Fraud, merchant enrichment, credit underwriting, policy, rewards. These are the systems where off-the-shelf vendors either don't exist at the required quality or don't fit the latency budget.",
    sample: [
      "// internal/domain/fraud",
      "score := scorer.Score(ctx, AuthInput{...})",
      "// → 0-100 + confidence + top-3 signals",
    ],
  },
];

export default function MarketingHome() {
  return (
    <main className="flex min-h-screen flex-col bg-white text-zinc-950 dark:bg-zinc-950 dark:text-zinc-50">
      <SiteHeader />
      <Hero />
      <VendorStrip />
      <PostureBand />
      <CapabilityGrid />
      <NumbersRibbon />
      <ArchitectureBand />
      <GapsBand />
      <GoLiveBand />
      <SignInBand />
      <DisclaimerBand />
      <SiteFooter />
    </main>
  );
}

function SiteHeader() {
  return (
    <header className="sticky top-0 z-40 border-b border-zinc-200 bg-white/80 backdrop-blur dark:border-zinc-900 dark:bg-zinc-950/80">
      <div className="mx-auto flex max-w-6xl items-center justify-between px-6 py-5">
        <Link
          href="/"
          aria-label="brexit home"
          className="flex items-baseline gap-2"
        >
          <Wordmark size="md" />
          <span className="hidden font-mono text-[10px] uppercase tracking-wider text-zinc-400 sm:inline">
            /breks ɪt/
          </span>
        </Link>
        <nav className="flex items-center gap-2 text-sm sm:gap-5">
          <a
            href="#capabilities"
            className="hidden text-zinc-600 hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-50 sm:block"
          >
            product
          </a>
          <a
            href="#architecture"
            className="hidden text-zinc-600 hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-50 sm:block"
          >
            architecture
          </a>
          <a
            href="#gaps"
            className="hidden text-zinc-600 hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-50 sm:block"
          >
            gaps
          </a>
          <a
            href="#go-live"
            className="hidden text-zinc-600 hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-50 sm:block"
          >
            go live
          </a>
          <a
            href={SUDO_SIGNIN_URL}
            className="hidden text-zinc-600 hover:text-zinc-950 dark:text-zinc-400 dark:hover:text-zinc-50 sm:block"
          >
            sudo
          </a>
          <a
            href="https://github.com/syntaqx/brexit"
            className="hidden font-mono text-xs text-zinc-500 hover:text-zinc-950 dark:hover:text-zinc-50 sm:block"
          >
            github
          </a>
          <Link
            href="/app/sign-in"
            className="rounded-md border border-zinc-200 px-3 py-1.5 text-sm text-zinc-950 hover:bg-zinc-50 dark:border-zinc-800 dark:text-zinc-50 dark:hover:bg-zinc-900"
          >
            sign in
          </Link>
        </nav>
      </div>
    </header>
  );
}

function Hero() {
  return (
    <section className="relative overflow-hidden border-b border-zinc-200 dark:border-zinc-900">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_at_top_right,rgba(124,124,255,0.18),transparent_60%),radial-gradient(ellipse_at_bottom_left,rgba(16,185,129,0.12),transparent_60%)]"
      />
      <div className="relative mx-auto flex max-w-6xl flex-col gap-10 px-6 py-28 sm:py-36">
        <span className="w-fit rounded-full border border-zinc-200 bg-white/60 px-3 py-1 font-mono text-xs uppercase tracking-wider text-zinc-500 dark:border-zinc-800 dark:bg-zinc-950/60">
          architectural prototype · not a regulated product
        </span>
        <h1 className="max-w-5xl text-balance text-5xl font-medium leading-[1.02] tracking-tight sm:text-7xl lg:text-8xl">
          An enterprise spend platform,
          <br />
          <span className="text-zinc-400 dark:text-zinc-500">
            built far enough to be evaluated.
          </span>
        </h1>
        <p className="font-mono text-xs uppercase tracking-wider text-zinc-400">
          brexit ·{" "}
          <span className="text-zinc-600 dark:text-zinc-500">
            read it as &quot;brex, it&quot;
          </span>
        </p>
        <p className="max-w-2xl text-balance text-lg leading-relaxed text-zinc-600 dark:text-zinc-400 sm:text-xl">
          Brexit is a portfolio artifact: the architecture of a corporate spend
          platform: cards, banking, bill pay, expenses, accounting sync,
          in-house ledger, in-house fraud. The latency-critical pieces actually
          wired against vendor sandboxes and the rest honestly marked as
          sketches over the same real schema. It exists so the design can be
          read, run, and evaluated on its own merits; it is not a regulated
          product and no real money moves.
        </p>
        <div className="flex flex-wrap items-center gap-3">
          <Link
            href="/app/sign-in"
            className="inline-flex items-center rounded-md bg-zinc-950 px-5 py-2.5 text-sm font-medium text-white hover:bg-zinc-800 dark:bg-zinc-50 dark:text-zinc-950 dark:hover:bg-zinc-200"
          >
            sign in as a demo persona →
          </Link>
          <Link
            href="/app/docs"
            className="inline-flex items-center rounded-md border border-zinc-200 bg-white px-5 py-2.5 text-sm font-medium text-zinc-950 hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-50 dark:hover:bg-zinc-900"
          >
            read the architecture
          </Link>
          <a
            href="https://github.com/syntaqx/brexit"
            className="inline-flex items-center rounded-md border border-zinc-200 bg-white px-5 py-2.5 font-mono text-xs text-zinc-600 hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-400 dark:hover:bg-zinc-900"
          >
            github.com/syntaqx/brexit
          </a>
        </div>
      </div>
    </section>
  );
}

function VendorStrip() {
  return (
    <section className="border-b border-zinc-200 bg-zinc-50 dark:border-zinc-900 dark:bg-zinc-900/30">
      <div className="mx-auto flex max-w-6xl flex-col gap-4 px-6 py-8 sm:flex-row sm:items-center sm:justify-between">
        <p className="font-mono text-xs uppercase tracking-wider text-zinc-500">
          vendor adapters scaffolded
        </p>
        <ul className="flex flex-wrap items-center gap-x-6 gap-y-2 font-mono text-sm text-zinc-700 dark:text-zinc-300">
          {VENDORS.map((v) => (
            <li key={v} className="lowercase">
              {v}
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}

function PostureBand() {
  const tiers = [
    {
      tag: "local",
      title: "the default",
      body: "Postgres-backed simulations of every vendor. Clone, make dev, make seed. No credentials, no signups, full webhook code paths exercised.",
    },
    {
      tag: "sandbox",
      title: "the demo upgrade",
      body: "Real Lithic, Increase, Plaid, Persona, Mindee, QuickBooks sandboxes. Flip the per-capability env var, drop in your sandbox key, the rest of the platform doesn't notice.",
    },
    {
      tag: "production",
      title: "the documented path",
      body: "Same adapter code as sandbox, different credentials. Going live needs a sponsor bank, BSA/AML program, and SOC 2. See the architecture docs for the realistic path.",
    },
  ];
  return (
    <section className="border-b border-zinc-200 dark:border-zinc-900">
      <div className="mx-auto max-w-6xl px-6 py-20">
        <div className="grid grid-cols-1 gap-12 lg:grid-cols-3">
          <div className="lg:col-span-1">
            <p className="font-mono text-xs uppercase tracking-wider text-zinc-500">
              the posture
            </p>
            <h2 className="mt-3 text-balance text-3xl font-medium tracking-tight sm:text-4xl">
              Local-first.
              <br />
              Sandbox-ready.
              <br />
              <span className="text-zinc-400 dark:text-zinc-500">
                Production-shaped.
              </span>
            </h2>
            <p className="mt-6 max-w-md text-sm leading-relaxed text-zinc-600 dark:text-zinc-400">
              Every capability has three tiers behind the same port. Selection
              is per-capability, per-customer, resolved at request time. There
              is no environment-tier default and no implicit fallback.
            </p>
          </div>
          <ul className="lg:col-span-2 grid grid-cols-1 gap-4 sm:grid-cols-3">
            {tiers.map((t) => (
              <li
                key={t.tag}
                className="flex flex-col gap-3 rounded-lg border border-zinc-200 p-5 dark:border-zinc-800"
              >
                <span className="w-fit rounded-full bg-zinc-100 px-2 py-0.5 font-mono text-[10px] uppercase tracking-wider text-zinc-700 dark:bg-zinc-900 dark:text-zinc-300">
                  {t.tag}
                </span>
                <span className="font-medium tracking-tight">{t.title}</span>
                <p className="text-sm text-zinc-600 dark:text-zinc-400">
                  {t.body}
                </p>
              </li>
            ))}
          </ul>
        </div>
      </div>
    </section>
  );
}

function CapabilityGrid() {
  return (
    <section
      id="capabilities"
      className="border-b border-zinc-200 dark:border-zinc-900"
    >
      <div className="mx-auto max-w-6xl px-6 py-24">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div className="flex flex-col gap-3">
            <p className="font-mono text-xs uppercase tracking-wider text-zinc-500">
              what's in the box
            </p>
            <h2 className="max-w-2xl text-balance text-3xl font-medium tracking-tight sm:text-4xl">
              The surface of an enterprise spend platform, end-to-end.
            </h2>
          </div>
          <Link
            href="/app/docs"
            className="font-mono text-xs text-zinc-500 hover:text-zinc-950 dark:hover:text-zinc-50"
          >
            full capability matrix →
          </Link>
        </div>
        <ul className="mt-12 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {CAPABILITIES.map((c) => (
            <li
              key={c.name}
              className={`flex flex-col gap-3 rounded-2xl border border-zinc-200 p-6 transition-colors dark:border-zinc-800 ${c.accent}`}
            >
              <span className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                {c.tag}
              </span>
              <span className="text-xl font-medium tracking-tight">
                {c.name}
              </span>
              <p className="text-sm leading-relaxed text-zinc-700 dark:text-zinc-300">
                {c.blurb}
              </p>
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}

function NumbersRibbon() {
  return (
    <section className="border-b border-zinc-200 bg-zinc-950 text-zinc-50 dark:border-zinc-900">
      <div className="mx-auto grid max-w-6xl grid-cols-2 gap-px overflow-hidden bg-zinc-900 sm:grid-cols-4">
        {NUMBERS.map((n) => (
          <div key={n.label} className="flex flex-col gap-2 bg-zinc-950 p-10">
            <span className="font-mono text-4xl tabular-nums tracking-tight text-zinc-50 sm:text-5xl">
              {n.value}
            </span>
            <span className="font-mono text-xs uppercase tracking-wider text-zinc-500">
              {n.label}
            </span>
          </div>
        ))}
      </div>
    </section>
  );
}

function ArchitectureBand() {
  return (
    <section
      id="architecture"
      className="border-b border-zinc-200 dark:border-zinc-900"
    >
      <div className="mx-auto max-w-6xl px-6 py-24">
        <p className="font-mono text-xs uppercase tracking-wider text-zinc-500">
          what's worth looking at
        </p>
        <h2 className="mt-3 max-w-2xl text-balance text-3xl font-medium tracking-tight sm:text-4xl">
          The architecture is the product.
        </h2>
        <ul className="mt-16 flex flex-col gap-16">
          {ARCHITECTURE_PRINCIPLES.map((p, i) => (
            <li
              key={p.title}
              className="grid grid-cols-1 gap-8 lg:grid-cols-12"
            >
              <div className="lg:col-span-5 flex flex-col gap-3">
                <span className="font-mono text-xs text-zinc-500">
                  {String(i + 1).padStart(2, "0")}
                </span>
                <h3 className="text-2xl font-medium tracking-tight">
                  {p.title}
                </h3>
                <p className="text-sm leading-relaxed text-zinc-600 dark:text-zinc-400">
                  {p.body}
                </p>
              </div>
              <div className="lg:col-span-7">
                <pre className="overflow-x-auto rounded-xl border border-zinc-200 bg-zinc-50 p-5 font-mono text-xs leading-relaxed text-zinc-700 dark:border-zinc-800 dark:bg-zinc-900/50 dark:text-zinc-300">
                  {p.sample.join("\n")}
                </pre>
              </div>
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}

function GapsBand() {
  // Anti-marketing. The honest answer to "what's missing" lives on the
  // marketing page itself so nobody has to dig through the repo to find
  // out. If a capability ever ships, move the row out of here and into
  // the relevant capability blurb.
  const groups = [
    {
      heading: "claimed elsewhere, not built yet",
      items: [
        "Email-to-bill ingestion via Cloudflare Email Routing. Bills today come from upload or API.",
        "Receipt-to-transaction auto-matching. OCR runs; the join back into expenses is manual.",
        "Card controls beyond velocity caps. No MCC blocks, merchant allow/deny, time-of-day, or geo-fencing.",
        "Budget enforcement in the auth hot path. Budgets are tracked and queryable; the policy engine doesn't consult them yet.",
        "Disputes. No port, no UI, no workflow yet.",
        "Continuous re-underwriting. A decision is produced once at onboarding; nothing re-evaluates against fresh bank data.",
        "Outbound webhooks to customers. Inbound vendor webhooks verify and process; outbound delivery isn't wired.",
        "Customer-facing audit export. The operator audit query is live; the customer-side surface isn't.",
      ],
    },
    {
      heading: "designed for, but currently single-implementation",
      items: [
        "Multi-currency. The schema carries currency fields; the ledger and FX path are USD-only today.",
        "Workflows engine. River on Postgres is the only implementation; the Temporal adapter is a documented stub.",
        "Identity (business + watchlist). Local deterministic adapters only; Middesk and ComplyAdvantage are planned, not contracted.",
        "HRIS. Local roster generator only; Merge.dev and Finch slot in behind the same port.",
        "Notifications. Email via Resend works; SMS is local-only, push isn't started, in-product inbox isn't built.",
      ],
    },
    {
      heading: "performance + measurement caveats",
      items: [
        "Sub-100ms p99 on the auth path is a design target, not a measured number. There are no benchmarks in the repo.",
        "Vendor sandbox adapters compile and follow each vendor's API shape, but only the local tier is exercised end-to-end in CI.",
      ],
    },
  ];
  return (
    <section
      id="gaps"
      className="border-b border-zinc-200 dark:border-zinc-900"
    >
      <div className="mx-auto max-w-6xl px-6 py-24">
        <p className="font-mono text-xs uppercase tracking-wider text-zinc-500">
          what isn&apos;t built
        </p>
        <h2 className="mt-3 max-w-3xl text-balance text-3xl font-medium tracking-tight sm:text-4xl">
          The honest gap list.
        </h2>
        <p className="mt-4 max-w-2xl text-sm leading-relaxed text-zinc-600 dark:text-zinc-400">
          The capability blurbs above describe the shape of the platform; this
          band describes where the shape stops. If you&apos;re evaluating
          architecture, this is the more useful section. Anything not listed
          here is either built or honestly labeled in{" "}
          <Link
            href="/app/docs"
            className="underline decoration-zinc-300 underline-offset-2 hover:decoration-zinc-950 dark:decoration-zinc-700 dark:hover:decoration-zinc-50"
          >
            the capability matrix
          </Link>
          .
        </p>
        <div className="mt-12 grid grid-cols-1 gap-6 lg:grid-cols-3">
          {groups.map((g) => (
            <div
              key={g.heading}
              className="flex flex-col gap-4 rounded-lg border border-zinc-200 bg-white p-6 dark:border-zinc-800 dark:bg-zinc-950"
            >
              <span className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                {g.heading}
              </span>
              <ul className="flex flex-col gap-2 text-sm leading-relaxed text-zinc-700 dark:text-zinc-300">
                {g.items.map((i) => (
                  <li key={i} className="flex items-start gap-2">
                    <span className="mt-1.5 inline-block h-1 w-1 flex-none rounded-full bg-zinc-400 dark:bg-zinc-600" />
                    <span>{i}</span>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}

function GoLiveBand() {
  const requirements = [
    {
      bucket: "regulatory",
      items: [
        "Sponsor bank relationship (Emigrant / Lead Bank / Column / Cross River)",
        "BSA/AML program with a designated BSA officer",
        "Customer Identification Program (largely built on top of the existing KYC/KYB ports)",
        "State Money Transmitter Licenses where required",
        "GLBA + GDPR + CCPA data-handling posture",
      ],
    },
    {
      bucket: "compliance",
      items: [
        "SOC 2 Type I followed by SOC 2 Type II (12-month observation window)",
        "PCI DSS scope analysis (Brexit stays out of scope by tokenizing through the card issuer)",
        "Annual independent AML program test",
        "Pen-test cadence + documented incident response plan",
      ],
    },
    {
      bucket: "capital + ops",
      items: [
        "Working-capital facility from a debt lender, with an underwriting model defensible to that lender",
        "Loss reserves for fraud + chargebacks",
        "24/7 on-call rotation across cards + banking + fraud",
        "Sponsor-bank-approved production access to Lithic, Increase, Persona, and friends",
      ],
    },
  ];
  return (
    <section
      id="go-live"
      className="border-b border-zinc-200 bg-zinc-50 dark:border-zinc-900 dark:bg-zinc-900/30"
    >
      <div className="mx-auto max-w-6xl px-6 py-24">
        <p className="font-mono text-xs uppercase tracking-wider text-zinc-500">
          what going live would require
        </p>
        <h2 className="mt-3 max-w-3xl text-balance text-3xl font-medium tracking-tight sm:text-4xl">
          The prototype intentionally stops at the technology line.
        </h2>
        <p className="mt-4 max-w-2xl text-sm leading-relaxed text-zinc-600 dark:text-zinc-400">
          Architecture is months of work. A regulated fintech is years. Brexit
          is built so the platform side stays close to what production wants -
          but the rest of the list below has to be true before a single real
          dollar moves. None of it is true today, and the project is not
          pursuing it.
        </p>
        <div className="mt-12 grid grid-cols-1 gap-6 lg:grid-cols-3">
          {requirements.map((r) => (
            <div
              key={r.bucket}
              className="flex flex-col gap-4 rounded-lg border border-zinc-200 bg-white p-6 dark:border-zinc-800 dark:bg-zinc-950"
            >
              <span className="font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                {r.bucket}
              </span>
              <ul className="flex flex-col gap-2 text-sm leading-relaxed text-zinc-700 dark:text-zinc-300">
                {r.items.map((i) => (
                  <li key={i} className="flex items-start gap-2">
                    <span className="mt-1.5 inline-block h-1 w-1 flex-none rounded-full bg-zinc-400 dark:bg-zinc-600" />
                    <span>{i}</span>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
        <p className="mt-10 max-w-3xl text-sm text-zinc-500">
          Realistic timeline from &ldquo;the prototype is excellent&rdquo; to
          &ldquo;first production customer&rdquo; for a well-capitalized team:{" "}
          <span className="font-medium text-zinc-700 dark:text-zinc-300">
            12&ndash;18 months.
          </span>{" "}
          Brexit as it stands today has none of the above and is not pursuing
          them.
        </p>
      </div>
    </section>
  );
}

function SignInBand() {
  return (
    <section className="border-b border-zinc-200 bg-zinc-950 text-zinc-50 dark:border-zinc-900">
      <div className="mx-auto flex max-w-6xl flex-col gap-8 px-6 py-24">
        <div className="flex flex-col gap-3">
          <span className="font-mono text-xs uppercase tracking-wider text-zinc-500">
            try it
          </span>
          <h2 className="max-w-2xl text-balance text-3xl font-medium tracking-tight sm:text-4xl">
            Two surfaces. Two sign-ins. Same backend.
          </h2>
          <p className="max-w-2xl text-sm text-zinc-400">
            Pick the customer experience or the operator console. Each sign-in
            page lists the seeded personas; one click in, full seeded state on
            the other side. Local SSO is enabled: type any email to spin up a
            fresh user, or pick one of the prebuilt scenarios.
          </p>
        </div>
        <div className="grid grid-cols-1 gap-px overflow-hidden rounded-xl border border-zinc-800 bg-zinc-800 sm:grid-cols-2">
          <DetourCard
            host="app.brexit.dev"
            title="Customer product"
            body="Cards, transactions, balances, approvals, bills, expenses. Five seeded customers across owner / manager / employee / bookkeeper roles."
            href="/app/sign-in"
            cta="customer sign-in →"
          />
          <DetourCard
            host="sudo.brexit.dev"
            title="Operator console"
            body="Ops queues and CRM bridge. Fraud, enrichment, KYC, impersonation, adapter switcher. Four seeded operator roles (admin / ops / crm / viewer)."
            href={SUDO_SIGNIN_URL}
            cta="operator sign-in →"
          />
        </div>
      </div>
    </section>
  );
}

function DetourCard({
  host,
  title,
  body,
  href,
  cta,
}: {
  host: string;
  title: string;
  body: string;
  href: string;
  cta: string;
}) {
  return (
    <a
      href={href}
      className="group flex flex-col gap-3 bg-zinc-950 p-8 transition-colors hover:bg-zinc-900"
    >
      <span className="font-mono text-xs uppercase tracking-wider text-zinc-500">
        {host}
      </span>
      <span className="text-2xl font-medium tracking-tight text-zinc-50">
        {title}
      </span>
      <p className="text-sm text-zinc-400">{body}</p>
      <span className="mt-2 font-mono text-xs text-zinc-300 transition-transform group-hover:translate-x-1">
        {cta}
      </span>
    </a>
  );
}

function DisclaimerBand() {
  return (
    <section className="border-b border-zinc-200 dark:border-zinc-900">
      <div className="mx-auto max-w-6xl px-6 py-20">
        <p className="font-mono text-xs uppercase tracking-wider text-zinc-500">
          what this isn't
        </p>
        <div className="mt-6 grid grid-cols-1 gap-8 sm:grid-cols-2">
          <p className="text-sm leading-relaxed text-zinc-700 dark:text-zinc-300">
            Brexit is not a real fintech company. It has no sponsor bank, no
            money transmitter licenses, no BSA/AML compliance program, no SOC 2,
            no PCI DSS, and is not pursuing any of those. It is not soliciting
            customers and does not handle real customer money.
          </p>
          <p className="text-sm leading-relaxed text-zinc-700 dark:text-zinc-300">
            No real money moves. No real cards are issued. No real KYC results
            are produced. No real bank accounts are linked. Brexit is not
            affiliated with, endorsed by, or pretending to be any real
            financial-services brand. The name is a play on{" "}
            <span className="font-mono">brex + exit</span>.
          </p>
        </div>
      </div>
    </section>
  );
}

function SiteFooter() {
  return (
    <footer className="mt-auto">
      <div className="mx-auto flex max-w-6xl flex-col gap-6 px-6 py-12 text-sm sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-3">
          <Wordmark size="sm" />
          <span className="font-mono text-xs text-zinc-500">
            · a prototype, not a product
          </span>
        </div>
        <nav className="flex flex-wrap items-center gap-6 text-zinc-500">
          <Link
            href="/app/sign-in"
            className="hover:text-zinc-950 dark:hover:text-zinc-50"
          >
            customer sign-in
          </Link>
          <a
            href={SUDO_SIGNIN_URL}
            className="hover:text-zinc-950 dark:hover:text-zinc-50"
          >
            operator sign-in
          </a>
          <Link
            href="/app/docs"
            className="hover:text-zinc-950 dark:hover:text-zinc-50"
          >
            docs
          </Link>
          <a
            href="https://github.com/syntaqx/brexit"
            className="font-mono text-xs hover:text-zinc-950 dark:hover:text-zinc-50"
          >
            github
          </a>
        </nav>
      </div>
    </footer>
  );
}
