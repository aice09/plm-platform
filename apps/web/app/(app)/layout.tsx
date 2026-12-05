import { redirect } from "next/navigation";
import { auth } from "@/auth";
import { AppShell, type NavItem } from "@/components/app-shell";
import { ErrorState } from "@/components/error-state";
import { getMe } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { PLATFORM_ROLE_ADMIN, PLATFORM_ROLE_APPROVER } from "@/lib/api/types";

export default async function AppLayout({ children }: { children: React.ReactNode }) {
  const session = await auth();
  if (!session || session.error) redirect("/signin");

  const me = await load(getMe);
  const items: NavItem[] = [
    { href: "/", label: "Dashboard" },
    { href: "/projects", label: "Projects" },
  ];
  const isApprover = me.ok && (me.data.platform_roles ?? []).includes(PLATFORM_ROLE_APPROVER);
  if (isApprover) items.push({ href: "/approvals", label: "Approvals" });
  const isAdmin = me.ok && (me.data.platform_roles ?? []).includes(PLATFORM_ROLE_ADMIN);
  if (isAdmin) items.push({ href: "/admin/catalogs", label: "Catalogs" });

  const displayName = me.ok ? me.data.username : session.user?.name ?? session.user?.email ?? "Signed in";

  return (
    <AppShell displayName={displayName} items={items}>
      <main id="main" tabIndex={-1} className="mx-auto w-full max-w-7xl flex-1 px-4 py-6 focus:outline-none sm:py-8">
        {me.ok ? children : <ErrorState error={me.error} />}
      </main>
    </AppShell>
  );
}
