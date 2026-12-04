import { Badge } from "@/components/ui/badge";
import { statusLabel } from "@/lib/format";
import type { ProjectStatus } from "@/lib/api/types";
import { cn } from "@/lib/utils";

const TONE: Record<ProjectStatus, string> = {
  DRAFT: "bg-secondary text-secondary-foreground",
  PROPOSED: "bg-warning text-warning-foreground",
  UNDER_REVIEW: "bg-warning text-warning-foreground",
  APPROVED: "bg-primary/10 text-primary",
  ACTIVE: "bg-success text-success-foreground",
  ON_HOLD: "bg-warning text-warning-foreground",
  SUSPENDED: "bg-destructive text-destructive-foreground",
  CLOSING: "bg-warning text-warning-foreground",
  CLOSED: "bg-secondary text-secondary-foreground",
  ARCHIVED: "bg-secondary text-secondary-foreground",
  REJECTED: "bg-destructive text-destructive-foreground",
  CANCELLED: "bg-destructive text-destructive-foreground",
  SPLIT: "bg-secondary text-secondary-foreground",
  MERGED: "bg-secondary text-secondary-foreground",
};

/** Status is shown as text, so colour is never the only indicator. */
export function StatusBadge({ status, className }: { status: ProjectStatus; className?: string }) {
  return (
    <Badge variant="outline" className={cn("border-transparent font-medium", TONE[status], className)}>
      <span className="sr-only">Status: </span>
      {statusLabel(status)}
    </Badge>
  );
}
