// Tiny formatting + class helpers shared across product pages. Kept
// here instead of pulled into a separate package because each Next app
// owns its own UI conventions; the customer surface and the operator
// surface intentionally diverge in density and tone.

export function cn(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(" ");
}

// fmtMinor renders a minor-unit integer + ISO 4217 currency code. Falls
// back to USD when the backend returns an empty currency string (e.g.
// an entity that has yet to post a ledger entry). Tabular-numerals are
// the caller's responsibility - apply `font-mono tabular-nums`.
export function fmtMinor(minor: number | undefined | null, currency?: string): string {
  const code = currency && currency.length === 3 ? currency : "USD";
  const value = typeof minor === "number" ? minor : 0;
  const sign = value < 0 ? "-" : "";
  const abs = Math.abs(value);
  try {
    return new Intl.NumberFormat("en-US", {
      style: "currency",
      currency: code,
      currencyDisplay: "code",
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }).format(Number(`${sign}${(abs / 100).toFixed(2)}`));
  } catch {
    return `${sign}${(abs / 100).toFixed(2)} ${code}`;
  }
}

export function fmtRelative(iso: string): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso;
  const diff = Date.now() - t;
  const s = Math.round(diff / 1000);
  if (s < 60) return `${s}s ago`;
  const m = Math.round(s / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60);
  if (h < 48) return `${h}h ago`;
  const d = Math.round(h / 24);
  if (d < 30) return `${d}d ago`;
  return new Date(t).toISOString().slice(0, 10);
}
