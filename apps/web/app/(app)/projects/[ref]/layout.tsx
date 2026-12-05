import Link from "next/link";
import { ErrorState } from "@/components/error-state";
import { StatusBadge } from "@/components/status-badge";
import { ProjectManageMenu } from "@/components/project-manage-menu";
import { TabNav, type TabItem } from "@/components/tab-nav";
import { Badge } from "@/components/ui/badge";
import { getProject } from "@/lib/api/endpoints";
import { load } from "@/lib/api/load";
import { orEmpty } from "@/lib/api/types";
import { canFreezeProject, projectManageLinks } from "@/lib/domain/manage-links";

export default async function ProjectLayout({
  children,
  params,
}: {
  children: React.ReactNode;
  params: Promise<{ ref: string }>;
}) {
  const { ref } = await params;
  const result = await load(() => getProject(ref));

  if (!result.ok) {
    return (
      <div className="grid gap-4">
        <Link href="/projects" className="text-sm underline underline-offset-4">
          Back to projects
        </Link>
        <ErrorState error={result.error} />
      </div>
    );
  }

  const p = result.data;
  const perms = new Set(orEmpty(p.permissions));
  const tabs: TabItem[] = [{ href: `/projects/${ref}`, label: "Overview" }];
  if (perms.has("members.read")) tabs.push({ href: `/projects/${ref}/members`, label: "Members" });
  if (perms.has("history.read")) tabs.push({ href: `/projects/${ref}/history`, label: "History" });
  tabs.push({ href: `/projects/${ref}/lineage`, label: "Lineage" });
  if (perms.has("governance.request") || perms.has("project.lifecycle") || canFreezeProject(p.allowed_actions)) {
    tabs.push({ href: `/projects/${ref}/governance`, label: "Governance" });
  }

  // Owner and manager controls, each only when the API's permissions or allowed_actions allow it.
  const manage = projectManageLinks(ref, p.permissions, p.allowed_actions);

  return (
    <div className="grid gap-6">
      <div className="grid gap-2">
        <Link href="/projects" className="text-sm text-muted-foreground underline underline-offset-4">
          All projects
        </Link>
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-2xl font-semibold tracking-tight">{p.name}</h1>
          <StatusBadge status={p.status} />
          {p.governance_frozen ? <Badge variant="destructive">Governance frozen</Badge> : null}
          <div className="ml-auto">
            <ProjectManageMenu links={manage} />
          </div>
        </div>
        <p className="font-mono text-sm text-muted-foreground">{p.code}</p>
      </div>
      <TabNav items={tabs} />
      <div>{children}</div>
    </div>
  );
}
