"use client";

import { useId, useState } from "react";
import { freezeAction, requestChangeAction } from "@/app/(app)/actions";
import { ActionDialog } from "@/components/action-dialog";
import { Label } from "@/components/ui/label";
import type { Classification, Department } from "@/lib/api/types";

const CLASSIFICATIONS: Classification[] = ["PUBLIC", "INTERNAL", "CONFIDENTIAL", "RESTRICTED"];
const selectClass =
  "h-9 w-full rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50";

export interface GovernancePanelProps {
  projectRef: string;
  /** The project version the panel was rendered from (sent as If-Match on freeze). */
  version: number;
  classification: Classification;
  primaryDepartmentId: string;
  departments: Department[];
  governanceFrozen: boolean;
  /** governance.request: classification and department changes, and unfreeze, open approvals (the API requires it). */
  canRequest: boolean;
  /** project.lifecycle: with canRequest, lifts a freeze. */
  canLifecycle: boolean;
  /** "freeze" in allowed_actions: the caller may place a freeze (active approver or platform admin). */
  canFreeze: boolean;
}

/**
 * Governed changes: each request opens an approval. Nothing changes until an approver
 * decides, so the UI only collects the payload and the reason. Each control is shown only
 * when the permission the API checks for it is present.
 */
export function GovernancePanel(props: GovernancePanelProps) {
  const { projectRef, version, departments, canRequest, canLifecycle, canFreeze } = props;
  const id = useId();
  const [classification, setClassification] = useState<Classification>(props.classification);
  const [departmentId, setDepartmentId] = useState(props.primaryDepartmentId);

  return (
    <div className="grid gap-6">
      {canRequest ? (
        <section aria-labelledby={`${id}-cls`} className="grid gap-3">
          <h3 id={`${id}-cls`} className="font-medium">Classification</h3>
          <div className="flex flex-wrap items-end gap-3">
            <div className="grid gap-2">
              <Label htmlFor={`${id}-classification`}>New classification</Label>
              <select id={`${id}-classification`} value={classification} className={selectClass} onChange={(e) => setClassification(e.target.value as Classification)}>
                {CLASSIFICATIONS.map((c) => (
                  <option key={c} value={c}>{c.charAt(0) + c.slice(1).toLowerCase()}</option>
                ))}
              </select>
            </div>
            <ActionDialog
              triggerLabel="Request classification change"
              title="Request classification change"
              description={`Change the classification from ${props.classification} to ${classification}. An approver decides.`}
              confirmLabel="Submit request"
              successMessage="Classification change requested."
              reasonRequired={false}
              disabled={classification === props.classification}
              disabledReason="Choose a different classification first."
              onConfirm={(reason) => requestChangeAction(projectRef, "project.classification", { classification }, reason)}
            />
          </div>
        </section>
      ) : null}

      {canRequest ? (
        <section aria-labelledby={`${id}-dept`} className="grid gap-3">
          <h3 id={`${id}-dept`} className="font-medium">Primary department</h3>
          {departments.length === 0 ? (
            <p className="text-sm text-muted-foreground">No departments are available for the owner organization.</p>
          ) : (
            <div className="flex flex-wrap items-end gap-3">
              <div className="grid gap-2">
                <Label htmlFor={`${id}-dept-select`}>New primary department</Label>
                <select id={`${id}-dept-select`} value={departmentId} className={selectClass} onChange={(e) => setDepartmentId(e.target.value)}>
                  {departments.map((d) => (
                    <option key={d.id} value={d.id}>{d.name}{d.active ? "" : " (inactive)"}</option>
                  ))}
                </select>
              </div>
              <ActionDialog
                triggerLabel="Request department change"
                title="Request primary department change"
                description="Moves the primary department after an approver decides. Participation history is kept."
                confirmLabel="Submit request"
                successMessage="Department change requested."
                reasonRequired={false}
                disabled={departmentId === props.primaryDepartmentId}
                disabledReason="Choose a different department first."
                onConfirm={(reason) => requestChangeAction(projectRef, "project.primary_department", { department_id: departmentId }, reason)}
              />
            </div>
          )}
        </section>
      ) : null}

      {canLifecycle || canFreeze ? (
        <section aria-labelledby={`${id}-freeze`} className="grid gap-3">
          <h3 id={`${id}-freeze`} className="font-medium">Governance freeze</h3>
          {props.governanceFrozen ? (
            canLifecycle && canRequest ? (
              <div className="flex flex-wrap gap-3">
                <ActionDialog
                  triggerLabel="Request unfreeze"
                  title="Request unfreeze"
                  description="Lifts the governance freeze after an approver decides."
                  confirmLabel="Submit request"
                  successMessage="Unfreeze requested."
                  reasonRequired={false}
                  onConfirm={(reason) => requestChangeAction(projectRef, "project.unfreeze", {}, reason)}
                />
              </div>
            ) : null
          ) : canFreeze ? (
            <ActionDialog
              triggerLabel="Freeze governance"
              title="Freeze governance"
              description="Freezes governed changes on this project until it is unfrozen. A reason is required."
              confirmLabel="Freeze"
              successMessage="Governance frozen."
              reasonRequired
              variant="destructive"
              onConfirm={(reason) => freezeAction(projectRef, version, reason ?? "")}
            />
          ) : null}
        </section>
      ) : null}
    </div>
  );
}
