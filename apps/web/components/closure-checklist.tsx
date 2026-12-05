import { Badge } from "@/components/ui/badge";
import type { ClosureChecklist } from "@/lib/api/types";
import { orEmpty } from "@/lib/api/types";
import { checklistKeyLabel, checklistStatusLabel, checklistStatusVariant } from "@/lib/domain/closure";

/** Read-only closure checklist. Each status is written out, so colour is never the only cue. */
export function ClosureChecklistView({ checklist }: { checklist: ClosureChecklist }) {
  return (
    <div className="grid gap-4">
      <p className="text-sm font-medium">
        {checklist.closable
          ? "Closable: no blocking item fails."
          : "Not closable: at least one blocking item fails, so a close request is refused."}
      </p>
      <p className="text-xs text-muted-foreground">
        Not checked and manual items never block a close. A closable result does not confirm them; confirm them outside
        PLM.
      </p>
      <ul className="grid gap-3">
        {orEmpty(checklist.items).map((i) => (
          <li key={i.key} className="grid gap-1 rounded-md border p-3 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium">{checklistKeyLabel(i.key)}</span>
              <Badge variant={checklistStatusVariant(i.status)}>{checklistStatusLabel(i.status)}</Badge>
              <span className="text-xs text-muted-foreground">{i.blocking ? "Blocking" : "Not blocking"}</span>
            </div>
            <p className="text-muted-foreground">{i.reason || "No reason given."}</p>
          </li>
        ))}
      </ul>
    </div>
  );
}
