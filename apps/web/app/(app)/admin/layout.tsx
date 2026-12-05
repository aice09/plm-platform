import Link from "next/link";
import { AdminGate } from "@/components/admin-gate";

// Every page under /admin renders only after GET /v1/me shows plm-admin. The API still
// refuses each admin call on its own.
export default function AdminLayout({ children }: { children: React.ReactNode }) {
  return (
    <div className="grid gap-6">
      <nav aria-label="Administration breadcrumb" className="text-sm text-muted-foreground">
        <Link href="/admin" className="underline underline-offset-4">
          Administration
        </Link>
      </nav>
      <AdminGate>{children}</AdminGate>
    </div>
  );
}
