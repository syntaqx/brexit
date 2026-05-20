// Brexit wordmark - riffs on the Brex wordmark by treating the "it"
// suffix as a faded "exit hatch" annotation. It's a wink, not a
// trademark concern: we never claim affiliation and the disclaimer
// band on the home page is loud about that.

import { cn } from "@/lib/cn";

export function Wordmark({
  className,
  size = "md",
}: {
  className?: string;
  size?: "sm" | "md" | "lg";
}) {
  const sizes = {
    sm: "text-lg",
    md: "text-2xl",
    lg: "text-5xl sm:text-6xl",
  };
  return (
    <span
      className={cn(
        "inline-flex items-baseline font-medium tracking-tight",
        sizes[size],
        className,
      )}
    >
      <span className="text-zinc-950 dark:text-zinc-50">brex</span>
      <span className="text-zinc-400 dark:text-zinc-500">it</span>
    </span>
  );
}
