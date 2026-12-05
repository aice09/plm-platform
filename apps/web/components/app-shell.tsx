"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { signOutAction } from "@/app/signin/actions";
import { Button } from "@/components/ui/button";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarTrigger,
} from "@/components/ui/sidebar";
import { TooltipProvider } from "@/components/ui/tooltip";
import type { NavSection } from "@/lib/domain/platform-roles";

export interface AppShellProps {
  displayName: string;
  /** Platform roles from GET /v1/me, shown to the signed-in user. */
  roles: string[];
  sections: NavSection[];
  children: React.ReactNode;
}

/**
 * Sidebar layout for every authenticated page. Links come from the caller's platform roles
 * (lib/domain/platform-roles.ts). On small screens the sidebar opens as a sheet from the trigger.
 */
export function AppShell({ displayName, roles, sections, children }: AppShellProps) {
  const pathname = usePathname();
  const isActive = (href: string) => {
    const path = href.split("?")[0];
    return path === "/" ? pathname === "/" : pathname === path || pathname.startsWith(`${path}/`);
  };

  return (
    <TooltipProvider>
      <SidebarProvider>
        <a
          href="#main"
          className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-50 focus:rounded-md focus:bg-background focus:px-3 focus:py-2 focus:shadow"
        >
          Skip to content
        </a>
        <Sidebar>
          <SidebarHeader>
            <Link href="/" className="px-2 text-base font-semibold tracking-tight">
              PLM
            </Link>
          </SidebarHeader>
          <SidebarContent>
            <nav aria-label="Primary">
              {sections.map((section) => (
                <SidebarGroup key={section.title}>
                  <SidebarGroupLabel>{section.title}</SidebarGroupLabel>
                  <SidebarGroupContent>
                    <SidebarMenu>
                      {section.links.map((link) => (
                        <SidebarMenuItem key={link.href}>
                          <SidebarMenuButton asChild isActive={isActive(link.href)}>
                            <Link href={link.href} aria-current={isActive(link.href) ? "page" : undefined}>
                              {link.label}
                            </Link>
                          </SidebarMenuButton>
                        </SidebarMenuItem>
                      ))}
                    </SidebarMenu>
                  </SidebarGroupContent>
                </SidebarGroup>
              ))}
            </nav>
          </SidebarContent>
          <SidebarFooter>
            <div className="grid gap-1 px-2 text-sm">
              <span className="truncate font-medium" title={displayName}>
                {displayName}
              </span>
              <span className="text-xs text-muted-foreground">
                {roles.length > 0 ? `Roles: ${roles.join(", ")}` : "No platform roles"}
              </span>
            </div>
            <form action={signOutAction} className="px-2">
              <Button type="submit" variant="outline" size="sm" className="w-full">
                Sign out
              </Button>
            </form>
          </SidebarFooter>
        </Sidebar>
        <SidebarInset>
          <header className="flex h-12 items-center gap-2 border-b px-4">
            <SidebarTrigger aria-label="Toggle navigation" />
          </header>
          {children}
        </SidebarInset>
      </SidebarProvider>
    </TooltipProvider>
  );
}
