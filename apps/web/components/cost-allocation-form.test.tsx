import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CostAllocationForm } from "@/components/cost-allocation-form";
import { requestCostAllocationAction } from "@/app/(app)/actions";

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn(), push: vi.fn() }) }));
vi.mock("@/app/(app)/actions", () => ({ requestCostAllocationAction: vi.fn() }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const mocked = vi.mocked(requestCostAllocationAction);
const departments = [{ id: "d1", organization_id: "o1", name: "Finance", active: true }];

beforeEach(() => mocked.mockReset());
afterEach(cleanup);

describe("CostAllocationForm", () => {
  it("keeps submit disabled until the lines total exactly 100.00%, then sends basis points", async () => {
    mocked.mockResolvedValue({ ok: true, data: { id: "a1" } as never });
    const user = userEvent.setup();
    render(<CostAllocationForm projectRef="p1" departments={departments} blockedReason={null} />);

    const submit = screen.getByRole("button", { name: "Request allocation change" });
    expect(submit).toBeDisabled();

    await user.type(screen.getByLabelText("Cost center 1"), "CC-1");
    await user.selectOptions(screen.getByLabelText("Department 1"), "d1");
    await user.type(screen.getByLabelText("Share (%)"), "60");
    expect(screen.getByText(/Total: 60\.00% of 100\.00%/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Add line" }));
    await user.type(screen.getByLabelText("Cost center 2"), "CC-2");
    await user.selectOptions(screen.getByLabelText("Department 2"), "d1");
    const second = screen.getAllByLabelText("Share (%)")[1]!;
    await user.type(second, "39.99");
    expect(screen.getByText(/Total: 99\.99%/)).toBeInTheDocument();
    expect(submit).toBeDisabled();

    await user.clear(second);
    await user.type(second, "40");
    expect(screen.getByText(/Total: 100\.00% of 100\.00%/)).toBeInTheDocument();

    await user.type(screen.getByLabelText("Reason (required)"), "Re-split after reorg");
    expect(submit).toBeEnabled();
    await user.click(submit);

    expect(mocked).toHaveBeenCalledTimes(1);
    const [ref, lines, reason, key] = mocked.mock.calls[0]!;
    expect(ref).toBe("p1");
    expect(lines).toEqual([
      { costCenter: "CC-1", departmentId: "d1", basisPoints: 6000 },
      { costCenter: "CC-2", departmentId: "d1", basisPoints: 4000 },
    ]);
    expect(reason).toBe("Re-split after reorg");
    expect(key).toMatch(/^[0-9a-f]{32}$/);
    expect(await screen.findByRole("status")).toHaveTextContent("Waiting for approval");
  });

  it("shows the API refusal with its correlation ID", async () => {
    mocked.mockResolvedValue({
      ok: false,
      error: { code: "conflict", message: "a cost allocation change is already pending", correlationId: "corr-7" },
    });
    const user = userEvent.setup();
    render(<CostAllocationForm projectRef="p1" departments={departments} blockedReason={null} />);
    await user.type(screen.getByLabelText("Cost center 1"), "CC-1");
    await user.selectOptions(screen.getByLabelText("Department 1"), "d1");
    await user.type(screen.getByLabelText("Share (%)"), "100");
    await user.type(screen.getByLabelText("Reason (required)"), "Move");
    await user.click(screen.getByRole("button", { name: "Request allocation change" }));

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText(/already pending/)).toBeInTheDocument();
    expect(alert).toHaveTextContent("corr-7");
  });
});
