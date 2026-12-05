import Link from "next/link";

// Shared frame for the Administration area and the Operations page. Only the administration pages
// are gated by plm-admin (see the administration group layout).
export default function AdminLayout({ children }: { children: React.ReactNode }) {
  return (
    <div className="grid gap-6">
      <nav aria-label="Administration breadcrumb" className="text-sm text-muted-foreground">
        <Link href="/admin" className="underline underline-offset-4">
          Administration
        </Link>
      </nav>
      {children}
    </div>
  );
}
