import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getMe } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { isPlatformAdmin } from "@/lib/domain/platform-roles";

/**
 * Server-side check of GET /v1/me before any administration screen renders. The API still
 * refuses every admin call; this only keeps the screens from being shown to other roles.
 */
export async function AdminGate({ children }: { children: React.ReactNode }) {
  const me = await load(getMe);
  if (!me.ok) return <ErrorState error={me.error} />;
  if (!isPlatformAdmin(me.data.platform_roles)) return <NotAuthorized />;
  return children;
}

export function NotAuthorized() {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Not authorized</CardTitle>
        <CardDescription>Only platform administrators (plm-admin) can open the Administration area.</CardDescription>
      </CardHeader>
      <CardContent>
        <p className="text-sm text-muted-foreground">If you need access, ask a platform administrator.</p>
      </CardContent>
    </Card>
  );
}
