import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { requestDirectorySyncAction } from "@/app/(app)/admin/actions";
import { DirectorySyncRunsTable, SyncNowButton } from "@/components/directory-sync";
import type { DirectorySyncRun } from "@/lib/api/types";

const { refresh } = vi.hoisted(() => ({ refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh, push: vi.fn() }) }));
vi.mock("@/app/(app)/admin/actions", () => ({ requestDirectorySyncAction: vi.fn() }));
vi.mock("@/lib/ui/feedback", () => ({ notifyFailure: vi.fn(), notifySuccess: vi.fn() }));

const request = vi.mocked(requestDirectorySyncAction);

const runs: DirectorySyncRun[] = [
  {
    id: "run-2",
    started_at: "2026-12-06T10:00:00Z",
    finished_at: "2026-12-06T10:00:04Z",
    status: "FAILED",
    error_code: "timeout",
    added: 0,
    updated: 0,
    deactivated: 0,
  },
  {
    id: "run-1",
    started_at: "2026-12-06T09:50:00Z",
    finished_at: "2026-12-06T09:50:09Z",
    status: "SUCCEEDED",
    added: 3,
    updated: 2,
    deactivated: 1,
  },
];

beforeEach(() => {
  refresh.mockReset();
  request.mockReset().mockResolvedValue({ ok: true, data: { id: "run-3", status: "REQUESTED" } });
});
afterEach(cleanup);

describe("DirectorySyncRunsTable", () => {
  it("lists the runs with their counts and codes", () => {
    render(<DirectorySyncRunsTable runs={runs} />);
    const table = screen.getByRole("table", { name: "Latest directory sync runs, newest first" });
    const rows = within(table).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(2);
    expect(within(rows[0]!).getByText("timeout")).toBeInTheDocument();
    expect(within(rows[1]!).getByText("Succeeded")).toBeInTheDocument();
    expect(within(rows[1]!).getByText("3")).toBeInTheDocument();
    expect(within(rows[1]!).getByText("1")).toBeInTheDocument();
  });

  it("says so when no run exists", () => {
    render(<DirectorySyncRunsTable runs={[]} />);
    expect(screen.getByText("No directory sync has run yet.")).toBeInTheDocument();
  });
});

describe("SyncNowButton", () => {
  it("requests a sync, then refreshes the page", async () => {
    const user = userEvent.setup();
    render(<SyncNowButton />);
    await user.click(screen.getByRole("button", { name: "Sync now" }));
    expect(request).toHaveBeenCalledTimes(1);
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it("shows the failure and does not refresh", async () => {
    request.mockResolvedValue({
      ok: false,
      error: { message: "Administration requires the plm-admin role.", correlationId: "c-42" },
    } as never);
    const user = userEvent.setup();
    render(<SyncNowButton />);
    await user.click(screen.getByRole("button", { name: "Sync now" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Administration requires the plm-admin role. (correlation ID c-42)");
    expect(refresh).not.toHaveBeenCalled();
  });
});
