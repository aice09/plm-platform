import type { Metadata } from "next";
import Link from "next/link";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";

export const metadata: Metadata = { title: "Administration" };

const SECTIONS = [
  {
    href: "/admin/approval-policies",
    title: "Approval policies",
    description: "Which roles decide each kind of approval, and how many must agree.",
  },
  {
    href: "/admin/roles",
    title: "Roles",
    description: "Configurable project roles and the permissions each one grants.",
  },
  {
    href: "/admin/catalogs",
    title: "Catalogs",
    description: "Read-only view of the approval policies and the role catalog.",
  },
  {
    href: "/admin/organizations",
    title: "Organizations and owners",
    description: "Organizations and the owner recorded for each one.",
  },
  {
    href: "/admin/directory",
    title: "Directory sync",
    description: "When the directory was last copied into PLM, the latest runs, and a sync now.",
  },
];

export default function AdminOverviewPage() {
  return (
    <div className="grid gap-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Administration</h1>
        <p className="text-sm text-muted-foreground">
          Changes here are audited and need a reason. The API checks plm-admin on every request.
        </p>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        {SECTIONS.map((s) => (
          <Link key={s.href} href={s.href} className="rounded-xl focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
            <Card className="h-full transition-colors hover:bg-accent/40">
              <CardHeader>
                <CardTitle className="underline underline-offset-4">{s.title}</CardTitle>
                <CardDescription>{s.description}</CardDescription>
              </CardHeader>
            </Card>
          </Link>
        ))}
      </div>
    </div>
  );
}
