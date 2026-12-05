import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  createDirectoryOrganizationAction,
  createDirectoryUserAction,
  replaceDirectoryOrganizationAction,
} from "@/app/(app)/admin/actions";
import { DirectoryAdminTablesSection } from "@/components/directory-admin-tables";
import type { Department, DirectoryListing, DirectoryUser, Organization } from "@/lib/api/types";

const { refresh } = vi.hoisted(() => ({ refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh, push: vi.fn() }) }));
vi.mock("@/app/(app)/admin/actions", () => ({
  createDirectoryOrganizationAction: vi.fn(),
  replaceDirectoryOrganizationAction: vi.fn(),
  createDirectoryDepartmentAction: vi.fn(),
  replaceDirectoryDepartmentAction: vi.fn(),
  createDirectoryUserAction: vi.fn(),
  replaceDirectoryUserAction: vi.fn(),
}));
vi.mock("@/lib/ui/feedback", () => ({ notifyFailure: vi.fn(), notifySuccess: vi.fn() }));

const createOrg = vi.mocked(createDirectoryOrganizationAction);
const replaceOrg = vi.mocked(replaceDirectoryOrganizationAction);
const createUser = vi.mocked(createDirectoryUserAction);

const orgs: Organization[] = [
  { id: "org-1", name: "Alpha", active: true },
  { id: "org-2", name: "Beta", active: false },
];
const depts: Department[] = [{ id: "dept-1", organization_id: "org-1", name: "Labs", active: true }];
const users: DirectoryUser[] = [
  { id: "user-1", username: "gina", display_name: "Gina Ruiz", department_id: "dept-1", relationship: "INTERNAL", active: true },
];

const listing = <T,>(items: T[], truncated = false): DirectoryListing<T> => ({ items, truncated });

function renderTables(editable: boolean) {
  render(
    <DirectoryAdminTablesSection
      editable={editable}
      organizations={listing(orgs)}
      departments={listing(depts)}
      users={listing(users)}
    />,
  );
}

beforeEach(() => {
  createOrg.mockReset().mockResolvedValue({ ok: true, data: orgs[0] as Organization });
  replaceOrg.mockReset().mockResolvedValue({ ok: true, data: orgs[0] as Organization });
  createUser.mockReset().mockResolvedValue({ ok: true, data: users[0] as DirectoryUser });
  refresh.mockReset();
});

afterEach(() => {
  cleanup();
});

describe("DirectoryAdminTablesSection", () => {
  it("is read-only outside local mode: no create or edit controls, inactive rows still shown", () => {
    renderTables(false);
    expect(screen.getByText("Beta")).toBeInTheDocument();
    expect(screen.getByText("Inactive")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /new organization|edit/i })).not.toBeInTheDocument();
  });

  it("offers create and edit in local mode, and no delete anywhere", () => {
    renderTables(true);
    expect(screen.getByRole("button", { name: "New organization" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit Alpha" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit gina" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /delete|remove/i })).not.toBeInTheDocument();
  });
});

describe("organization dialog", () => {
  it("requires a reason before saving", async () => {
    renderTables(true);
    await userEvent.click(screen.getByRole("button", { name: "New organization" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Name"), "Gamma");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add organization" }));
    expect(createOrg).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("A reason is required.");
  });

  it("creates with the trimmed name and the reason, then refreshes the page", async () => {
    renderTables(true);
    await userEvent.click(screen.getByRole("button", { name: "New organization" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Name"), "  Gamma  ");
    await userEvent.type(within(dialog).getByLabelText("Reason (required)"), "new organization");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add organization" }));
    expect(createOrg).toHaveBeenCalledWith({ name: "Gamma", reason: "new organization" });
    expect(refresh).toHaveBeenCalled();
  });

  it("deactivates with the active box cleared, and keeps the row", async () => {
    renderTables(true);
    await userEvent.click(screen.getByRole("button", { name: "Edit Alpha" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(within(dialog).getByLabelText("Active"));
    await userEvent.type(within(dialog).getByLabelText("Reason (required)"), "closed");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save organization" }));
    expect(replaceOrg).toHaveBeenCalledWith("org-1", { name: "Alpha", active: false, reason: "closed" });
  });
});

describe("user dialog", () => {
  it("refuses a username outside the pattern before calling the API", async () => {
    renderTables(true);
    await userEvent.click(screen.getByRole("button", { name: "New user" }));
    const dialog = screen.getByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Username"), "Gina Ruiz");
    await userEvent.type(within(dialog).getByLabelText("Display name"), "Gina Ruiz");
    await userEvent.type(within(dialog).getByLabelText("Reason (required)"), "new hire");
    await userEvent.click(within(dialog).getByRole("button", { name: "Add user" }));
    expect(createUser).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("The username uses lowercase letters");
  });

  it("shows the username read-only when editing, since it is fixed", async () => {
    renderTables(true);
    await userEvent.click(screen.getByRole("button", { name: "Edit gina" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).queryByLabelText("Username")).not.toBeInTheDocument();
    expect(within(dialog).getByText("gina")).toBeInTheDocument();
  });
});
