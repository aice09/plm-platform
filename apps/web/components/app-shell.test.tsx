import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { AppShell } from "@/components/app-shell";
import { navSections } from "@/lib/domain/platform-roles";

vi.mock("next/navigation", () => ({ usePathname: () => "/" }));
vi.mock("@/app/signin/actions", () => ({ signOutAction: vi.fn() }));

// The sidebar reads the viewport width through matchMedia, which jsdom does not provide.
beforeAll(() => {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
    }),
  });
});
afterEach(cleanup);

function renderFor(roles: string[]) {
  render(
    <AppShell displayName="dana" roles={roles} sections={navSections(roles)}>
      <p>page</p>
    </AppShell>,
  );
  return within(screen.getByRole("navigation", { name: "Primary" }));
}

describe("AppShell navigation by platform_roles", () => {
  it("shows only the workspace links to a plain user", () => {
    const nav = renderFor([]);
    expect(nav.getByRole("link", { name: "Dashboard" })).toHaveAttribute("href", "/");
    expect(nav.getByRole("link", { name: "Projects" })).toHaveAttribute("href", "/projects");
    expect(nav.queryByRole("link", { name: "Approvals" })).not.toBeInTheDocument();
    expect(nav.queryByRole("link", { name: "Administration" })).not.toBeInTheDocument();
  });

  it("shows Administration only to plm-admin", () => {
    expect(renderFor(["plm-admin"]).getByRole("link", { name: "Administration" })).toHaveAttribute("href", "/admin");
    cleanup();
    expect(renderFor(["plm-auditor"]).queryByRole("link", { name: "Administration" })).not.toBeInTheDocument();
  });

  it("shows the signed-in user and their roles", () => {
    renderFor(["plm-approver", "plm-auditor"]);
    expect(screen.getByText("dana")).toBeInTheDocument();
    expect(screen.getByText("Roles: plm-approver, plm-auditor")).toBeInTheDocument();
  });
});
