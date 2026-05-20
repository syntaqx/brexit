import type { Metadata } from "next";

// Marketing layout - the apex pitch surface. Intentionally minimal:
// near-monochrome, Geist mono accents, no auth, no product chrome.

export const metadata: Metadata = {
  title: "Brexit: a corporate financial platform prototype",
  description:
    "An architectural prototype of a corporate financial platform. " +
    "Real architecture, real vendor sandboxes, a public sign-in.",
};

export default function MarketingLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <div className="min-h-full bg-white text-zinc-950 dark:bg-zinc-950 dark:text-zinc-50">
      {children}
    </div>
  );
}
