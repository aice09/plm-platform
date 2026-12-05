import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { setDirectorySourceAction } from "@/app/(app)/admin/actions";
import { DirectorySourceCard } from "@/components/directory-source";
import type { DirectorySource } from "@/lib/api/types";

const { refresh } = vi.hoisted(() => ({ refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh, push: vi.fn() }) }));
vi.mock("@/app/(app)/admin/actions", () => ({ setDirectorySourceAction: vi.fn() }));
vi.mock("@/lib/ui/feedback", () => ({ notifyFailure: vi.fn(), notifySuccess: vi.fn() }));

const save = vi.mocked(setDirectorySourceAction);

const stored: DirectorySource = {
  mode: "ldap",
  url: "ldaps://directory.example.test",
  bind_dn: "cn=sync,dc=example,dc=test",
  base_dn: "dc=example,dc=test",
  ca_pem: "",
  password_set: true,
  updated_at: "2026-12-06T10:00:00Z",
};

beforeEach(() => {
  save.mockReset().mockResolvedValue({ ok: true, data: stored });
  refresh.mockReset();
});

afterEach(() => {
  cleanup();
});

describe("DirectorySourceCard", () => {
  it("says so when no source is stored", () => {
    render(<DirectorySourceCard source={null} />);
    expect(screen.getByText(/No directory source is stored/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Set up source" })).toBeInTheDocument();
  });

  it("shows the stored fields, and only whether a password is stored", () => {
    render(<DirectorySourceCard source={stored} />);
    expect(screen.getByText("Stored (write-only)")).toBeInTheDocument();
    expect(screen.getByText(stored.bind_dn)).toBeInTheDocument();
    expect(document.body.textContent ?? "").not.toMatch(/password\s*[:=]/i);
  });

  it("never pre-fills the password and sends none when it is left empty", async () => {
    render(<DirectorySourceCard source={stored} />);
    await userEvent.click(screen.getByRole("button", { name: "Edit source" }));
    const dialog = screen.getByRole("dialog");
    const password = within(dialog).getByLabelText("Bind password") as HTMLInputElement;
    expect(password.value).toBe("");
    expect(password.type).toBe("password");

    await userEvent.type(within(dialog).getByLabelText("Reason (required)"), "rotate the bind account");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save source" }));

    expect(save).toHaveBeenCalledTimes(1);
    expect(save.mock.calls[0]?.[0]).toMatchObject({ mode: "ldap", bindPassword: undefined, reason: "rotate the bind account" });
    expect(refresh).toHaveBeenCalled();
  });

  it("re-initialises the form from the saved source, so a later edit does not revert it", async () => {
    const { rerender } = render(<DirectorySourceCard source={stored} />);
    rerender(<DirectorySourceCard source={{ ...stored, mode: "local", updated_at: "2026-12-06T11:00:00Z" }} />);
    await userEvent.click(screen.getByRole("button", { name: "Edit source" }));
    const mode = within(screen.getByRole("dialog")).getByLabelText("Mode") as HTMLSelectElement;
    expect(mode.value).toBe("local");
  });

  it("requires a reason before saving", async () => {
    render(<DirectorySourceCard source={null} />);
    await userEvent.click(screen.getByRole("button", { name: "Set up source" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Save source" }));
    expect(save).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("A reason is required.");
  });
});
