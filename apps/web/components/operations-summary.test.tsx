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

    const build = screen.getByRole("table", { name: "Build information" });
    expect(valueOf(build, "Version")).toBe("0.11.0");
    expect(valueOf(build, "Commit")).toBe("abc1234");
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
