import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { clearOrganizationOwnerAction, setOrganizationOwnerAction } from "@/app/(app)/admin/actions";
import { searchDirectoryAction } from "@/app/(app)/actions";
import { ClearOwnerButton, OrganizationOwnerDialog } from "@/components/organization-owner-dialog";

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn(), push: vi.fn() }) }));
vi.mock("@/app/(app)/admin/actions", () => ({
  setOrganizationOwnerAction: vi.fn(),
  clearOrganizationOwnerAction: vi.fn(),
}));
vi.mock("@/app/(app)/actions", () => ({ searchDirectoryAction: vi.fn() }));
vi.mock("@/lib/ui/feedback", () => ({ notifyFailure: vi.fn(), notifySuccess: vi.fn() }));

const setOwner = vi.mocked(setOrganizationOwnerAction);
const clearOwner = vi.mocked(clearOrganizationOwnerAction);
const search = vi.mocked(searchDirectoryAction);

const ok = { ok: true as const, data: undefined };

beforeEach(() => {
  setOwner.mockReset().mockResolvedValue({ ok: true, data: {} as never });
  clearOwner.mockReset().mockResolvedValue(ok);
  search.mockReset().mockResolvedValue({
    ok: true,
    data: [
      { id: "user-9", username: "dana", display_name: "Dana Reyes", organization_id: "org-1", relationship: "INTERNAL", active: true },
      { id: "user-7", username: "dan2", display_name: "Dan Other", organization_id: "org-2", relationship: "INTERNAL", active: true },
    ],
  });
});
afterEach(cleanup);

describe("OrganizationOwnerDialog", () => {
  it("records the picked user with the reason", async () => {
    const user = userEvent.setup();
    render(<OrganizationOwnerDialog orgId="org-1" orgName="Acme" currentOwnerId={null} />);

    await user.click(screen.getByRole("button", { name: /Set owner/ }));
    const dialog = screen.getByRole("dialog");
    await user.type(within(dialog).getByRole("searchbox"), "dan{enter}");
    await user.click(await within(dialog).findByRole("button", { name: /Dana Reyes/ }));
    await user.type(within(dialog).getByLabelText(/Reason/), "takes over the organization");
    await user.click(within(dialog).getByRole("button", { name: "Save owner" }));

    expect(setOwner).toHaveBeenCalledWith("org-1", "user-9", "takes over the organization");
  });

  it("does not send without a reason", async () => {
    const user = userEvent.setup();
    render(<OrganizationOwnerDialog orgId="org-1" orgName="Acme" currentOwnerId={null} />);

    await user.click(screen.getByRole("button", { name: /Set owner/ }));
    const dialog = screen.getByRole("dialog");
    await user.type(within(dialog).getByRole("searchbox"), "dan{enter}");
    await user.click(await within(dialog).findByRole("button", { name: /Dana Reyes/ }));
    await user.click(within(dialog).getByRole("button", { name: "Save owner" }));

    expect(setOwner).not.toHaveBeenCalled();
    expect(within(dialog).getByText("A reason is required.")).toBeInTheDocument();
  });
});

describe("OrganizationOwnerDialog candidates", () => {
  it("offers only members of this organization", async () => {
    const user = userEvent.setup();
    render(<OrganizationOwnerDialog orgId="org-1" orgName="Acme" currentOwnerId={null} />);

    await user.click(screen.getByRole("button", { name: /Set owner/ }));
    const dialog = screen.getByRole("dialog");
    await user.type(within(dialog).getByRole("searchbox"), "dan{enter}");

    expect(await within(dialog).findByRole("button", { name: /Dana Reyes/ })).toBeInTheDocument();
    expect(within(dialog).queryByRole("button", { name: /Dan Other/ })).not.toBeInTheDocument();
  });

  it("sends the organization to the search so the API filters before its limit", async () => {
    const user = userEvent.setup();
    render(<OrganizationOwnerDialog orgId="org-1" orgName="Acme" currentOwnerId={null} />);

    await user.click(screen.getByRole("button", { name: /Set owner/ }));
    const dialog = screen.getByRole("dialog");
    await user.type(within(dialog).getByRole("searchbox"), "dan{enter}");
    await within(dialog).findByRole("button", { name: /Dana Reyes/ });

    expect(search).toHaveBeenCalledWith("dan", "org-1");
  });
});

describe("ClearOwnerButton", () => {
  it("requires a reason and sends it to the DELETE action", async () => {
    const user = userEvent.setup();
    render(<ClearOwnerButton orgId="org-1" orgName="Acme" />);

    await user.click(screen.getByRole("button", { name: "Clear owner" }));
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Clear owner" }));
    expect(clearOwner).not.toHaveBeenCalled();

    await user.type(within(dialog).getByLabelText(/Reason/), "left the organization");
    await user.click(within(dialog).getByRole("button", { name: "Clear owner" }));
    expect(clearOwner).toHaveBeenCalledWith("org-1", "left the organization");
  });
});
