import { cn } from "@/lib/cn";

// PrototypeNote is the honest little disclaimer we sprinkle on
// surfaces where the UI is intentionally a sketch rather than a fully
// built-out product screen. The backend usually has more data and
// more capability than the screen exposes; the note tells the reader
// what's missing without dressing it up.
//
// `tone` picks the visual weight:
//   - "sketch"      - full screen is illustrative only
//   - "partial"     - some controls/data are wired, others are not
//   - "placeholder" - surface exists so we can show navigation shape
//
// Keep the prose short. One sentence. Mono. Dashed border. No icons.
export function PrototypeNote({
  tone = "partial",
  children,
  className,
}: {
  tone?: "sketch" | "partial" | "placeholder";
  children: React.ReactNode;
  className?: string;
}) {
  const label =
    tone === "sketch"
      ? "prototype · sketch only"
      : tone === "placeholder"
        ? "prototype · placeholder"
        : "prototype · partial UI";
  return (
    <div
      className={cn(
        "rounded-md border border-dashed border-amber-300/70 bg-amber-50/40 px-3 py-2 text-[12px] leading-snug text-amber-900",
        "dark:border-amber-500/30 dark:bg-amber-500/5 dark:text-amber-200/90",
        className,
      )}
    >
      <span className="mr-2 font-mono text-[10px] uppercase tracking-wide opacity-70">
        {label}
      </span>
      <span className="font-mono">{children}</span>
    </div>
  );
}
