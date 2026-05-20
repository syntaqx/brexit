import { cn } from "@/lib/ui";

// PrototypeNote is the sudo-flavored variant of the customer app's
// disclaimer: same intent (be honest about what's wired vs sketched)
// but denser and terminal-tinted to match the operator surface.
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
      ? "// sketch"
      : tone === "placeholder"
        ? "// placeholder"
        : "// partial UI";
  return (
    <div
      className={cn(
        "rounded-sm border border-dashed border-amber-500/30 bg-amber-500/5 px-2.5 py-1.5 font-mono text-[11px] leading-snug text-amber-200/90",
        className,
      )}
    >
      <span className="mr-2 opacity-60">{label}</span>
      {children}
    </div>
  );
}
