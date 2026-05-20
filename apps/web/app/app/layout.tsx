// Layout for every product route (/app/* locally, /* on app.brexit.dev).
// Intentionally minimal until the real authenticated chrome lands.
export default function ProductLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <div className="min-h-screen bg-white text-zinc-950 dark:bg-zinc-950 dark:text-zinc-50">
      {children}
    </div>
  );
}
