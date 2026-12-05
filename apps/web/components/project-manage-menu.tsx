"use client";

import Link from "next/link";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

export interface ManageLink {
  href: string;
  label: string;
}

/**
 * Groups the owner and manager controls of one project in one place. The server passes only
 * the links the project's permissions and allowed_actions allow, so an empty list renders nothing.
 */
export function ProjectManageMenu({ links }: { links: ManageLink[] }) {
  if (links.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm">
          Manage
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" aria-label="Manage this project">
        {links.map((link) => (
          <DropdownMenuItem key={link.href} asChild>
            <Link href={link.href}>{link.label}</Link>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
