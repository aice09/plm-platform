import { redirect } from "next/navigation";
import { auth } from "@/auth";
import { AppShell } from "@/components/app-shell";
import { ErrorState } from "@/components/error-state";
import { getMe } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { orEmpty } from "@/lib/api/types";
import { navSections } from "@/lib/domain/platform-roles";

export default async function AppLayout({ children }: { children: React.ReactNode }) {
  const session = await auth();
  if (!session || session.error) redirect("/signin");

  const me = await load(getMe);
  const roles = me.ok ? orEmpty(me.data.platform_roles) : [];
  const displayName = me.ok ? me.data.username : session.user?.name ?? session.user?.email ?? "Signed in";

  return (
    <AppShell displayName={displayName} roles={roles} sections={navSections(roles)}>
      <main id="main" tabIndex={-1} className="mx-auto w-full max-w-7xl flex-1 px-4 py-6 focus:outline-none sm:py-8">
        {me.ok ? children : <ErrorState error={me.error} />}
      </main>
    </AppShell>
  );
}
