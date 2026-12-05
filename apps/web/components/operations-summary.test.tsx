import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { OperationsSummaryView } from "@/components/operations-summary";
import type { OperationsSummary } from "@/lib/api/types";

const summary: OperationsSummary = {
  version: "0.11.0",
  commit: "abc1234",
  outbox: { pending: 7, failed: 2, oldest_pending_age_seconds: 120 },
  rms_dispatch: { pending: 3, failed: 1 },
  directory_drift: { open: 4 },
  directory_sync: { last_succeeded_at: "2026-12-05T09:50:00Z", last_status: "FAILED", last_error_code: "timeout", age_seconds: 600 },
  sharing_notices_owed: 5,
  generated_at: "2026-12-05T10:00:00Z",
};

function valueOf(table: HTMLElement, label: string): string | null {
  const row = within(table).getByText(label).closest("tr");
  return row?.querySelector("td:last-child")?.textContent ?? null;
}

afterEach(cleanup);

describe("OperationsSummaryView", () => {
  it("renders every count and the build information", () => {
    render(<OperationsSummaryView summary={summary} />);

    const backlog = screen.getByRole("table", { name: "Operations counts" });
    expect(valueOf(backlog, "Outbox pending")).toBe("7");
    expect(valueOf(backlog, "Outbox failed")).toBe("2");
    expect(valueOf(backlog, "Oldest pending outbox row")).toBe("120 s");
    expect(valueOf(backlog, "RMS dispatch pending")).toBe("3");
    expect(valueOf(backlog, "RMS dispatch failed")).toBe("1");
    expect(valueOf(backlog, "Open directory drift findings")).toBe("4");
    expect(valueOf(backlog, "Sharing notices owed")).toBe("5");

    expect(valueOf(backlog, "Last directory sync")).toBe("2026-12-05 09:50 UTC");
    expect(valueOf(backlog, "Last directory sync status")).toBe("FAILED");
    expect(valueOf(backlog, "Last directory sync error code")).toBe("timeout");
    expect(valueOf(backlog, "Directory sync age")).toBe("600 s");

    const build = screen.getByRole("table", { name: "Build information" });
    expect(valueOf(build, "Version")).toBe("0.11.0");
    expect(valueOf(build, "Commit")).toBe("abc1234");
  });

  it("shows a directory that has never synced as not yet synced", () => {
    render(
      <OperationsSummaryView
        summary={{
          ...summary,
          directory_sync: { last_succeeded_at: null, last_status: "", last_error_code: "", age_seconds: null },
        }}
      />,
    );
    const backlog = screen.getByRole("table", { name: "Operations counts" });
    expect(valueOf(backlog, "Last directory sync")).toBe("-");
    expect(valueOf(backlog, "Directory sync age")).toBe("-");
    expect(valueOf(backlog, "Last directory sync error code")).toBe("-");
  });

  it("shows zero counts as zero, not as missing", () => {
    render(
      <OperationsSummaryView
        summary={{ ...summary, outbox: { pending: 0, failed: 0, oldest_pending_age_seconds: 0 }, sharing_notices_owed: 0 }}
      />,
    );
    const backlog = screen.getByRole("table", { name: "Operations counts" });
    expect(valueOf(backlog, "Outbox pending")).toBe("0");
    expect(valueOf(backlog, "Sharing notices owed")).toBe("0");
  });
});
